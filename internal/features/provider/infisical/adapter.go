package infisical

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
	defaultBaseURL     = "https://app.infisical.com"
	defaultHTTPTimeout = 10 * time.Second
	maxResponseBytes   = 4 << 20 // 4 MiB safety cap for API responses
)

// HTTPDoer abstracts http.Client.Do for isolated testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Option configures the Infisical Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the Infisical API base URL (for self-hosted instances or httptest).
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

// WithTokenProvider configures how the Infisical service/machine identity token is retrieved.
func WithTokenProvider(fn func() string) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.tokenProvider = fn
		}
	}
}

// Adapter reads secrets from the Infisical REST API.
type Adapter struct {
	baseURL       string
	client        HTTPDoer
	tokenProvider func() string
}

// NewAdapter constructs an Infisical Adapter, honoring INFISICAL_API_URL when set.
func NewAdapter(opts ...Option) *Adapter {
	base := defaultBaseURL
	if envURL := strings.TrimRight(strings.TrimSpace(os.Getenv("INFISICAL_API_URL")), "/"); envURL != "" {
		base = envURL
	}

	a := &Adapter{
		baseURL: base,
		client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		tokenProvider: func() string {
			return os.Getenv("INFISICAL_TOKEN")
		},
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "infisical"
}

// Fetch retrieves secrets for `infisical://<projectID>/<envSlug>#<secretPath>`.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	projectID, envSlug, err := parseProjectEnv(ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	token := strings.TrimSpace(a.tokenProvider())
	if token == "" {
		return contract.SourceSnapshot{}, errors.New("infisical adapter requires INFISICAL_TOKEN to be set")
	}

	secretPath := normalizeSecretPath(ref.Selector)
	query := url.Values{}
	query.Set("workspaceId", projectID)
	query.Set("environment", envSlug)
	query.Set("secretPath", secretPath)
	endpoint := a.baseURL + "/api/v3/secrets/raw?" + query.Encode()

	payload, err := a.fetchSecrets(ctx, token, endpoint)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	vars := make(map[string]contract.VarEntry, len(payload.Secrets))
	for _, item := range payload.Secrets {
		key := strings.TrimSpace(item.SecretKey)
		if key == "" {
			continue
		}
		vars[key] = contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(item.SecretValue),
			HasValue:   true,
			SourcePath: ref.Location,
			Metadata: map[string]string{
				"project":     projectID,
				"environment": envSlug,
				"secretPath":  secretPath,
			},
		}
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func parseProjectEnv(location string) (string, string, error) {
	loc := strings.Trim(strings.TrimSpace(location), "/")
	parts := strings.Split(loc, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("%w: expected projectID/envSlug in %q", provider.ErrInvalidSourceRef, location)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

func normalizeSecretPath(selector string) string {
	trimmed := strings.TrimSpace(selector)
	if trimmed == "" || trimmed == "/" {
		return "/"
	}
	return "/" + strings.TrimLeft(trimmed, "/")
}

type secretsResponse struct {
	Secrets []struct {
		SecretKey   string `json:"secretKey"`
		SecretValue string `json:"secretValue"`
	} `json:"secrets"`
}

func (a *Adapter) fetchSecrets(ctx context.Context, token, endpoint string) (secretsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return secretsResponse{}, fmt.Errorf("building infisical request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return secretsResponse{}, err
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); drainErr != nil {
			slog.Warn("failed to drain infisical response body", "error", drainErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close infisical response body", "error", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return secretsResponse{}, fmt.Errorf("infisical API returned HTTP %d for %s", resp.StatusCode, req.URL.Path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return secretsResponse{}, fmt.Errorf("reading infisical response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return secretsResponse{}, fmt.Errorf("infisical API response exceeds %d bytes", maxResponseBytes)
	}

	var decoded secretsResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return secretsResponse{}, fmt.Errorf("decoding infisical JSON: %w", err)
	}
	return decoded, nil
}
