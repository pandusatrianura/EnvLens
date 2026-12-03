package doppler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

const (
	defaultBaseURL     = "https://api.doppler.com"
	defaultHTTPTimeout = 10 * time.Second
	maxResponseBytes   = 4 << 20 // 4 MiB safety cap for API responses
)

// HTTPDoer abstracts http.Client.Do for isolated testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Option configures the Doppler Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the Doppler API base URL (used for httptest or proxies).
func WithBaseURL(baseURL string) Option {
	return func(a *Adapter) {
		trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if trimmed != "" {
			a.baseURL = trimmed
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

// WithTokenProvider configures how the Doppler service token is retrieved.
func WithTokenProvider(fn func() string) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.tokenProvider = fn
		}
	}
}

// Adapter reads configuration variables and secrets from the Doppler REST API.
type Adapter struct {
	baseURL       string
	client        HTTPDoer
	tokenProvider func() string
}

// NewAdapter constructs a Doppler Adapter with safe defaults.
func NewAdapter(opts ...Option) *Adapter {
	a := &Adapter{
		baseURL: defaultBaseURL,
		client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		tokenProvider: func() string {
			return os.Getenv("DOPPLER_TOKEN")
		},
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "doppler"
}

// Fetch retrieves config entries for `doppler://<project>/<config>` using DOPPLER_TOKEN.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	project, config, err := parseProjectConfig(ref)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	token := strings.TrimSpace(a.tokenProvider())
	if token == "" {
		return contract.SourceSnapshot{}, errors.New("doppler adapter requires DOPPLER_TOKEN to be set")
	}

	query := url.Values{}
	query.Set("project", project)
	query.Set("config", config)
	query.Set("format", "json")
	endpoint := a.baseURL + "/v3/configs/config/secrets/download?" + query.Encode()

	rawSecrets, err := a.fetchJSON(ctx, token, endpoint)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	vars := make(map[string]contract.VarEntry, len(rawSecrets))
	for key, val := range rawSecrets {
		if strings.TrimSpace(key) == "" {
			continue
		}
		vars[key] = contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(val),
			HasValue:   true,
			SourcePath: ref.Location,
			Metadata: map[string]string{
				"project": project,
				"config":  config,
			},
		}
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func parseProjectConfig(ref provider.SourceRef) (string, string, error) {
	loc := strings.Trim(strings.TrimSpace(ref.Location), "/")
	parts := strings.Split(loc, "/")
	if len(parts) == 1 && strings.TrimSpace(ref.Selector) != "" && parts[0] != "" {
		return parts[0], strings.TrimSpace(ref.Selector), nil
	}
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("%w: expected project/config in %q", provider.ErrInvalidSourceRef, ref.Location)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

func (a *Adapter) fetchJSON(ctx context.Context, token, endpoint string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("building doppler request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); drainErr != nil {
			slog.Warn("failed to drain doppler response body", "error", drainErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close doppler response body", "error", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("doppler API returned HTTP %d for %s", resp.StatusCode, req.URL.Path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading doppler response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("doppler API response exceeds %d bytes", maxResponseBytes)
	}

	var decoded map[string]string
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("decoding doppler JSON: %w", err)
	}
	return decoded, nil
}
