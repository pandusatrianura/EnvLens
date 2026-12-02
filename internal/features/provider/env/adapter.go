package env

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

// EnvironFunc supplies raw KEY=VALUE environment entries (defaults to os.Environ).
type EnvironFunc func() []string

// Adapter reads runtime OS environment variables into a redacted SourceSnapshot.
type Adapter struct {
	environ EnvironFunc
}

// NewAdapter constructs an env Adapter. If environ is nil, os.Environ is used.
func NewAdapter(environ EnvironFunc) *Adapter {
	if environ == nil {
		environ = os.Environ
	}
	return &Adapter{environ: environ}
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "env"
}

// Fetch reads OS environment variables, optionally filtered by ?prefix= or #selector.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("fetching env: %w", err)
	}

	loc := strings.ToLower(strings.TrimSpace(ref.Location))
	if loc != "" && loc != "process" {
		return contract.SourceSnapshot{}, fmt.Errorf(
			"%w: unsupported env location %q (use env:// or env://process)",
			provider.ErrInvalidSourceRef, ref.Location,
		)
	}

	prefix := ref.Params["prefix"]
	if prefix == "" {
		prefix = ref.Selector
	}

	vars := make(map[string]contract.VarEntry)
	for _, rawEntry := range a.environ() {
		key, val, ok := strings.Cut(rawEntry, "=")
		if !ok || strings.TrimSpace(key) == "" {
			continue
		}
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		vars[key] = contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(val),
			HasValue:   true,
			SourcePath: "process-env",
		}
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}
