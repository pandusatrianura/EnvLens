package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

const maxSourceFileBytes = 10 << 20 // 10 MiB safety cap for local config files

var (
	// ErrUnknownProvider indicates no adapter is registered for the requested scheme.
	ErrUnknownProvider = errors.New("unknown provider")
	// ErrInvalidSourceRef indicates a malformed or empty source reference.
	ErrInvalidSourceRef = errors.New("invalid source reference")
	// ErrDuplicateProvider indicates an adapter with the same scheme is already registered.
	ErrDuplicateProvider = errors.New("duplicate provider")
)

// SourceRef identifies a configuration source, query parameters, and optional selector.
type SourceRef struct {
	Raw      string
	Scheme   string
	Location string
	Selector string
	Params   map[string]string
}

// Adapter fetches configuration keys and redacted values from a specific source type.
type Adapter interface {
	Name() string
	Fetch(ctx context.Context, ref SourceRef) (contract.SourceSnapshot, error)
}

// FileReader abstracts filesystem reads so file-based adapters can be tested in memory.
type FileReader interface {
	ReadFile(ctx context.Context, path string) ([]byte, error)
}

// OSFileReader reads local configuration files from the operating system.
type OSFileReader struct{}

// ReadFile reads up to 10 MiB from path while respecting context cancellation.
func (OSFileReader) ReadFile(ctx context.Context, path string) (data []byte, retErr error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context cancelled before reading %s: %w", path, err)
	}

	cleaned := filepath.Clean(path)
	f, err := os.Open(cleaned)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", cleaned, err)
	}

	defer func() {
		if cErr := f.Close(); cErr != nil && retErr == nil {
			retErr = fmt.Errorf("closing %s: %w", cleaned, cErr)
		}
	}()

	data, err = io.ReadAll(io.LimitReader(f, maxSourceFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", cleaned, err)
	}
	if len(data) > maxSourceFileBytes {
		return nil, fmt.Errorf("file %s exceeds %d bytes limit", cleaned, maxSourceFileBytes)
	}
	return data, nil
}

// ParseSourceRef parses a source string (`scheme://location#selector` or local filename).
func ParseSourceRef(raw string) (SourceRef, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return SourceRef{}, fmt.Errorf("%w: source cannot be empty", ErrInvalidSourceRef)
	}

	ref := SourceRef{Raw: trimmed}
	body := trimmed

	if idx := strings.Index(trimmed, "://"); idx >= 0 {
		scheme := strings.ToLower(strings.TrimSpace(trimmed[:idx]))
		if scheme == "" {
			return SourceRef{}, fmt.Errorf("%w: empty scheme in %q", ErrInvalidSourceRef, raw)
		}
		ref.Scheme = scheme
		body = trimmed[idx+3:]
	}

	var locationAndQuery string
	if hashIdx := strings.Index(body, "#"); hashIdx >= 0 {
		locationAndQuery = strings.TrimSpace(body[:hashIdx])
		ref.Selector = strings.TrimSpace(body[hashIdx+1:])
	} else {
		locationAndQuery = strings.TrimSpace(body)
	}

	if qIdx := strings.Index(locationAndQuery, "?"); qIdx >= 0 {
		ref.Location = strings.TrimSpace(locationAndQuery[:qIdx])
		params, err := parseQueryParams(locationAndQuery[qIdx+1:], raw)
		if err != nil {
			return SourceRef{}, err
		}
		ref.Params = params
	} else {
		ref.Location = locationAndQuery
	}

	if ref.Location == "" && ref.Scheme != "env" {
		return SourceRef{}, fmt.Errorf("%w: missing location in %q", ErrInvalidSourceRef, raw)
	}

	if ref.Scheme == "" {
		inferred, err := inferSchemeFromPath(ref.Location)
		if err != nil {
			return SourceRef{}, err
		}
		ref.Scheme = inferred
	}

	return ref, nil
}

func parseQueryParams(rawQuery, fullRef string) (map[string]string, error) {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid query parameters in %q: %w", ErrInvalidSourceRef, fullRef, err)
	}
	params := make(map[string]string, len(values))
	for k, vals := range values {
		key := strings.TrimSpace(k)
		if key == "" {
			return nil, fmt.Errorf("%w: empty query parameter key in %q", ErrInvalidSourceRef, fullRef)
		}
		if len(vals) > 0 {
			params[key] = vals[0]
		}
	}
	return params, nil
}

func inferSchemeFromPath(path string) (string, error) {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".env"):
		return "dotenv", nil
	case strings.Contains(base, "compose") && (strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml")):
		return "compose", nil
	case (strings.Contains(base, "values") || strings.Contains(base, "configmap") || strings.Contains(base, "secret")) &&
		(strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml")):
		return "helm", nil
	case strings.HasSuffix(base, ".toml"):
		return "toml", nil
	case strings.HasSuffix(base, ".tfvars"):
		return "tfvars", nil
	default:
		return "", fmt.Errorf(
			"%w: cannot infer provider scheme for %q (use dotenv://, compose://, helm://, env://, toml://, tfvars://, or gh://)",
			ErrInvalidSourceRef, path,
		)
	}
}
