package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

const (
	defaultHTTPTimeout = 10 * time.Second
	maxResponseBytes   = 4 << 20 // 4 MiB safety cap for API responses
)

// HTTPDoer abstracts http.Client.Do for isolated testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Option configures the HashiCorp Vault Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the Vault address (defaults to VAULT_ADDR).
func WithBaseURL(baseURL string) Option {
	return func(a *Adapter) {
		trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if trimmed != "" {
			a.addrProvider = func() string { return trimmed }
		}
	}
}

// WithHTTPClient sets a custom HTTPDoer with caller-controlled timeouts/transport.
func WithHTTPClient(client HTTPDoer) Option {
	return func(a *Adapter) {
		if client != nil {
			a.client = client
		}
	}
}

// WithTokenProvider configures how VAULT_TOKEN is retrieved.
func WithTokenProvider(fn func() string) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.tokenProvider = fn
		}
	}
}

// WithNamespaceProvider configures how VAULT_NAMESPACE is retrieved.
func WithNamespaceProvider(fn func() string) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.namespaceProvider = fn
		}
	}
}

// Adapter reads KV v2 secret entries from the HashiCorp Vault HTTP API.
type Adapter struct {
	addrProvider      func() string
	client            HTTPDoer
	tokenProvider     func() string
	namespaceProvider func() string
}

// NewAdapter constructs a Vault Adapter reading VAULT_ADDR, VAULT_TOKEN, and VAULT_NAMESPACE by default.
func NewAdapter(opts ...Option) *Adapter {
	a := &Adapter{
		addrProvider: func() string {
			return os.Getenv("VAULT_ADDR")
		},
		client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		tokenProvider: func() string {
			return os.Getenv("VAULT_TOKEN")
		},
		namespaceProvider: func() string {
			return os.Getenv("VAULT_NAMESPACE")
		},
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
	return "vault"
}

// Fetch retrieves KV v2 secrets for `vault://<mount>/<path>`.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	mount, secretPath, err := parseMountAndPath(ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	baseURL, err := validateVaultAddr(a.addrProvider())
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	token := strings.TrimSpace(a.tokenProvider())
	if token == "" {
		return contract.SourceSnapshot{}, errors.New("vault adapter requires VAULT_TOKEN to be set")
	}

	endpoint := buildKVv2Endpoint(baseURL, mount, secretPath)
	namespace := strings.TrimSpace(a.namespaceProvider())

	rawData, err := a.fetchKVv2(ctx, token, namespace, endpoint)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	vars := make(map[string]contract.VarEntry, len(rawData))
	for key, val := range rawData {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey == "" {
			continue
		}

		strVal, hasVal := formatSecretScalar(val)
		entry := contract.VarEntry{
			Key:        trimmedKey,
			HasValue:   hasVal,
			SourcePath: ref.Location,
			Metadata: map[string]string{
				"mount": mount,
				"path":  secretPath,
			},
		}
		if hasVal {
			entry.Value = contract.NewSecretValue(strVal)
		}
		vars[trimmedKey] = entry
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func parseMountAndPath(location string) (string, string, error) {
	loc := strings.Trim(strings.TrimSpace(location), "/")
	parts := strings.SplitN(loc, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("%w: expected mount/path in %q", provider.ErrInvalidSourceRef, location)
	}
	mount := strings.TrimSpace(parts[0])
	secretPath := strings.Trim(strings.TrimSpace(parts[1]), "/")
	if mount == "" || secretPath == "" {
		return "", "", fmt.Errorf("%w: expected mount/path in %q", provider.ErrInvalidSourceRef, location)
	}
	return mount, secretPath, nil
}

func validateVaultAddr(rawAddr string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(rawAddr), "/")
	if trimmed == "" {
		return "", errors.New("vault adapter requires VAULT_ADDR to be set")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("vault adapter received invalid VAULT_ADDR %q", trimmed)
	}
	return trimmed, nil
}

func buildKVv2Endpoint(baseURL, mount, secretPath string) string {
	segments := strings.Split(secretPath, "/")
	escaped := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg != "" {
			escaped = append(escaped, url.PathEscape(seg))
		}
	}
	return baseURL + "/v1/" + url.PathEscape(mount) + "/data/" + strings.Join(escaped, "/")
}

type kvV2Response struct {
	Data struct {
		Data map[string]any `json:"data"`
	} `json:"data"`
}

func (a *Adapter) fetchKVv2(ctx context.Context, token, namespace, endpoint string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("building vault request: %w", err)
	}
	req.Header.Set("X-Vault-Token", token)
	req.Header.Set("Accept", "application/json")
	if namespace != "" {
		req.Header.Set("X-Vault-Namespace", namespace)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); drainErr != nil {
			slog.Warn("failed to drain vault response body", "error", drainErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close vault response body", "error", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("vault API returned HTTP %d for %s", resp.StatusCode, req.URL.Path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading vault response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("vault API response exceeds %d bytes", maxResponseBytes)
	}

	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()

	var decoded kvV2Response
	if err := dec.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("decoding vault JSON: %w", err)
	}
	return decoded.Data.Data, nil
}

func formatSecretScalar(val any) (string, bool) {
	if val == nil {
		return "", false
	}
	switch v := val.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case bool:
		return strconv.FormatBool(v), true
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v), true
		}
		return string(encoded), true
	}
}
