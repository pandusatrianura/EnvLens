package gcpsm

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
	"regexp"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

const (
	defaultBaseURL     = "https://secretmanager.googleapis.com"
	defaultHTTPTimeout = 10 * time.Second
	maxResponseBytes   = 4 << 20 // 4 MiB safety cap for API responses
	defaultMaxPages    = 20
)

var validProjectID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// HTTPDoer abstracts http.Client.Do for isolated testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Option configures the GCP Secret Manager Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the Secret Manager API base URL (used for httptest or proxies).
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

// WithTokenProvider configures how the GCP OAuth access token is retrieved.
func WithTokenProvider(fn func() string) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.tokenProvider = fn
		}
	}
}

// WithMaxPages sets the maximum number of API pages fetched before failing.
func WithMaxPages(maxPages int) Option {
	return func(a *Adapter) {
		if maxPages > 0 {
			a.maxPages = maxPages
		}
	}
}

// Adapter lists secret keys from Google Cloud Secret Manager without fetching payloads.
type Adapter struct {
	baseURL       string
	client        HTTPDoer
	tokenProvider func() string
	maxPages      int
}

// NewAdapter constructs a GCP Secret Manager Adapter with safe defaults.
func NewAdapter(opts ...Option) *Adapter {
	a := &Adapter{
		baseURL: defaultBaseURL,
		client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		tokenProvider: func() string {
			if tok := strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_ACCESS_TOKEN")); tok != "" {
				return tok
			}
			return os.Getenv("GCP_ACCESS_TOKEN")
		},
		maxPages: defaultMaxPages,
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
	return "gcp-sm"
}

// Fetch lists secret keys for `gcp-sm://<projectID>` with HasValue: false.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	projectID := strings.Trim(strings.TrimSpace(ref.Location), "/")
	if !validProjectID.MatchString(projectID) || strings.Contains(projectID, "..") {
		return contract.SourceSnapshot{}, fmt.Errorf("%w: invalid GCP project ID %q", provider.ErrInvalidSourceRef, ref.Location)
	}

	token := strings.TrimSpace(a.tokenProvider())
	if token == "" {
		return contract.SourceSnapshot{}, errors.New("gcp-sm adapter requires GOOGLE_OAUTH_ACCESS_TOKEN or GCP_ACCESS_TOKEN to be set")
	}

	prefix := strings.TrimSpace(ref.Params["prefix"])
	normalizeEnv := strings.EqualFold(strings.TrimSpace(ref.Params["normalize"]), "env")

	items, err := a.listAllSecrets(ctx, token, projectID)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	vars := make(map[string]contract.VarEntry, len(items))
	for _, item := range items {
		key := extractSecretName(item.Name)
		if key == "" {
			continue
		}
		if normalizeEnv {
			key = strings.ToUpper(strings.ReplaceAll(key, "-", "_"))
		}
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		vars[key] = contract.VarEntry{
			Key:        key,
			HasValue:   false,
			SourcePath: ref.Location,
			Metadata: map[string]string{
				"project":  projectID,
				"resource": item.Name,
			},
		}
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

type secretItem struct {
	Name string `json:"name"`
}

type listSecretsResponse struct {
	Secrets       []secretItem `json:"secrets"`
	NextPageToken string       `json:"nextPageToken"`
}

func (a *Adapter) listAllSecrets(ctx context.Context, token, projectID string) ([]secretItem, error) {
	var all []secretItem
	pageToken := ""

	for page := 1; page <= a.maxPages; page++ {
		query := url.Values{}
		query.Set("pageSize", "100")
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		endpoint := a.baseURL + "/v1/projects/" + url.PathEscape(projectID) + "/secrets?" + query.Encode()

		respPage, err := a.fetchPage(ctx, token, endpoint)
		if err != nil {
			return nil, err
		}
		all = append(all, respPage.Secrets...)

		if strings.TrimSpace(respPage.NextPageToken) == "" {
			return all, nil
		}
		pageToken = respPage.NextPageToken
	}

	return nil, fmt.Errorf("gcp-sm pagination exceeded max pages (%d)", a.maxPages)
}

func (a *Adapter) fetchPage(ctx context.Context, token, endpoint string) (listSecretsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return listSecretsResponse{}, fmt.Errorf("building gcp-sm request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return listSecretsResponse{}, err
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); drainErr != nil {
			slog.Warn("failed to drain gcp-sm response body", "error", drainErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close gcp-sm response body", "error", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return listSecretsResponse{}, fmt.Errorf("gcp-sm API returned HTTP %d for %s", resp.StatusCode, req.URL.Path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return listSecretsResponse{}, fmt.Errorf("reading gcp-sm response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return listSecretsResponse{}, fmt.Errorf("gcp-sm API response exceeds %d bytes", maxResponseBytes)
	}

	var decoded listSecretsResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return listSecretsResponse{}, fmt.Errorf("decoding gcp-sm JSON: %w", err)
	}
	return decoded, nil
}

func extractSecretName(resourceName string) string {
	trimmed := strings.TrimSpace(resourceName)
	if trimmed == "" {
		return ""
	}
	idx := strings.LastIndex(trimmed, "/")
	if idx < 0 {
		return trimmed
	}
	return strings.TrimSpace(trimmed[idx+1:])
}
