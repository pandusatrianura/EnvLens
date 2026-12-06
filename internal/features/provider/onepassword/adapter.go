package onepassword

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

const (
	opBinaryName      = "op"
	defaultCLITimeout = 15 * time.Second
	maxOutputBytes    = 4 << 20 // 4 MiB safety cap for CLI output
)

// CommandRunner abstracts subprocess execution so 1Password CLI calls run offline in tests.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type execCommandRunner struct{}

func (execCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name != opBinaryName {
		return nil, fmt.Errorf("unsupported command %q", name)
	}

	var stdout, stderr limitedBuffer
	stdout.limit = maxOutputBytes
	stderr.limit = 64 << 10

	cmd := exec.CommandContext(ctx, opBinaryName, args...) //nolint:gosec // Fixed "op" binary with validated non-flag vault/item args.
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if stdout.overflow {
		return nil, fmt.Errorf("1Password CLI output exceeded %d bytes", maxOutputBytes)
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("1Password CLI (op) binary not found in PATH")
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("1Password CLI exited with code %d", exitErr.ExitCode())
		}
		return nil, fmt.Errorf("executing 1Password CLI: %w", err)
	}
	return stdout.buf.Bytes(), nil
}

type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	remaining := l.limit - l.buf.Len()
	if len(p) > remaining {
		l.overflow = true
		if remaining > 0 {
			if _, err := l.buf.Write(p[:remaining]); err != nil {
				return 0, err
			}
		}
		return len(p), nil
	}
	return l.buf.Write(p)
}

// Option configures the 1Password CLI Adapter.
type Option func(*Adapter)

// WithCommandRunner sets a custom CommandRunner for testing or custom execution.
func WithCommandRunner(runner CommandRunner) Option {
	return func(a *Adapter) {
		if runner != nil {
			a.runner = runner
		}
	}
}

// WithTimeout configures the per-command execution timeout.
func WithTimeout(timeout time.Duration) Option {
	return func(a *Adapter) {
		if timeout > 0 {
			a.timeout = timeout
		}
	}
}

// Adapter reads item fields from the 1Password CLI (`op`).
type Adapter struct {
	runner  CommandRunner
	timeout time.Duration
}

// NewAdapter constructs a 1Password CLI Adapter with safe defaults.
func NewAdapter(opts ...Option) *Adapter {
	a := &Adapter{
		runner:  execCommandRunner{},
		timeout: defaultCLITimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "op"
}

// Fetch retrieves fields for `op://<vault>/<item>` using `op item get`.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	vaultName, itemName, err := parseVaultAndItem(ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && a.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}

	rawJSON, err := a.runner.Run(runCtx, opBinaryName, "item", "get", itemName, "--vault", vaultName, "--format", "json")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return contract.SourceSnapshot{}, errors.New("1Password CLI (op) binary not found in PATH")
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return contract.SourceSnapshot{}, fmt.Errorf("1Password CLI exited with code %d", exitErr.ExitCode())
		}
		return contract.SourceSnapshot{}, err
	}

	if len(rawJSON) > maxOutputBytes {
		return contract.SourceSnapshot{}, fmt.Errorf("1Password CLI output exceeded %d bytes", maxOutputBytes)
	}

	var decoded opItemResponse
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("decoding 1Password JSON: %w", err)
	}

	vars := make(map[string]contract.VarEntry, len(decoded.Fields))
	for _, field := range decoded.Fields {
		if strings.EqualFold(strings.TrimSpace(field.Purpose), "NOTES") {
			continue
		}
		key := strings.TrimSpace(field.Label)
		if key == "" {
			continue
		}
		vars[key] = contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(field.Value),
			HasValue:   true,
			SourcePath: ref.Location,
			Metadata: map[string]string{
				"vault": vaultName,
				"item":  itemName,
			},
		}
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

type opItemResponse struct {
	Fields []struct {
		Label   string `json:"label"`
		Value   string `json:"value"`
		Purpose string `json:"purpose"`
	} `json:"fields"`
}

func parseVaultAndItem(location string) (string, string, error) {
	loc := strings.Trim(strings.TrimSpace(location), "/")
	parts := strings.SplitN(loc, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("%w: expected vault/item in %q", provider.ErrInvalidSourceRef, location)
	}

	vaultName := strings.TrimSpace(parts[0])
	itemName := strings.Trim(strings.TrimSpace(parts[1]), "/")
	if vaultName == "" || itemName == "" {
		return "", "", fmt.Errorf("%w: expected vault/item in %q", provider.ErrInvalidSourceRef, location)
	}
	if err := validateCLIArg("vault", vaultName); err != nil {
		return "", "", err
	}
	if err := validateCLIArg("item", itemName); err != nil {
		return "", "", err
	}
	return vaultName, itemName, nil
}

func validateCLIArg(kind, value string) error {
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("%w: %s name %q cannot start with '-'", provider.ErrInvalidSourceRef, kind, value)
	}
	if strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%w: %s name contains invalid control characters", provider.ErrInvalidSourceRef, kind)
	}
	return nil
}
