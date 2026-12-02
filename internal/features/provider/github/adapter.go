package github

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
	"strconv"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

const (
	defaultBaseURL     = "https://api.github.com"
	defaultHTTPTimeout = 10 * time.Second
	maxResponseBytes   = 4 << 20 // 4 MiB safety cap for API responses
	defaultMaxPages    = 20
)

// HTTPDoer abstracts http.Client.Do for isolated testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Option configures the GitHub Actions Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the GitHub API base URL (used for GHE or httptest).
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

// WithTokenProvider configures how the Bearer token is retrieved.
func WithTokenProvider(fn func() string) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.tokenProvider = fn
		}
	}
}

// WithMaxPages sets the maximum number of API pages fetched per resource before failing.
func WithMaxPages(maxPages int) Option {
	return func(a *Adapter) {
		if maxPages > 0 {
			a.maxPages = maxPages
		}
	}
}

// Adapter reads repository or environment variables and secrets from GitHub Actions API.
type Adapter struct {
	baseURL       string
	client        HTTPDoer
	tokenProvider func() string
	maxPages      int
}

// NewAdapter constructs a GitHub Actions Adapter with safe defaults.
func NewAdapter(opts ...Option) *Adapter {
	a := &Adapter{
		baseURL: defaultBaseURL,
		client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		tokenProvider: func() string {
			return os.Getenv("GITHUB_TOKEN")
		},
		maxPages: defaultMaxPages,
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "gh"
}

// Fetch retrieves GitHub Actions Variables and Secrets for `owner/repo`
// (and optional `#environment` selector).
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	owner, repo, err := parseRepoSlug(ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	token := strings.TrimSpace(a.tokenProvider())
	if token == "" {
		return contract.SourceSnapshot{}, errors.New("github adapter requires GITHUB_TOKEN to be set")
	}

	prefix := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
	if strings.TrimSpace(ref.Selector) != "" {
		prefix += "/environments/" + url.PathEscape(strings.TrimSpace(ref.Selector))
	} else {
		prefix += "/actions"
	}

	variablesOnly := false
	if rawVal, hasParam := ref.Params["variables_only"]; hasParam {
		parsed, parseErr := strconv.ParseBool(strings.TrimSpace(rawVal))
		if parseErr != nil {
			return contract.SourceSnapshot{}, fmt.Errorf(
				"%w: invalid variables_only value %q (expected true or false)",
				provider.ErrInvalidSourceRef, rawVal,
			)
		}
		variablesOnly = parsed
	}

	vars := make(map[string]contract.VarEntry)
	if err := a.fetchVariables(ctx, token, prefix+"/variables", ref.Location, vars); err != nil {
		return contract.SourceSnapshot{}, err
	}
	if !variablesOnly {
		if err := a.fetchSecrets(ctx, token, prefix+"/secrets", ref.Location, vars); err != nil {
			return contract.SourceSnapshot{}, err
		}
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func parseRepoSlug(location string) (string, string, error) {
	parts := strings.Split(strings.TrimSpace(location), "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("%w: expected owner/repo in %q", provider.ErrInvalidSourceRef, location)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

type variablesResponse struct {
	TotalCount int `json:"total_count"`
	Variables  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"variables"`
}

type secretsResponse struct {
	TotalCount int `json:"total_count"`
	Secrets    []struct {
		Name string `json:"name"`
	} `json:"secrets"`
}

func (a *Adapter) fetchVariables(
	ctx context.Context,
	token, path, sourcePath string,
	dst map[string]contract.VarEntry,
) error {
	fetched := 0
	for page := 1; ; page++ {
		if page > a.maxPages {
			return fmt.Errorf("fetching github variables: exceeded pagination limit (%d pages)", a.maxPages)
		}
		var payload variablesResponse
		if err := a.getJSON(ctx, token, fmt.Sprintf("%s%s?per_page=100&page=%d", a.baseURL, path, page), &payload); err != nil {
			return fmt.Errorf("fetching github variables: %w", err)
		}
		for _, item := range payload.Variables {
			dst[item.Name] = contract.VarEntry{
				Key:        item.Name,
				Value:      contract.NewSecretValue(item.Value),
				HasValue:   true,
				SourcePath: sourcePath,
				Metadata:   map[string]string{"kind": "variable"},
			}
		}
		fetched += len(payload.Variables)
		if len(payload.Variables) < 100 || (payload.TotalCount > 0 && fetched >= payload.TotalCount) {
			break
		}
	}
	return nil
}

func (a *Adapter) fetchSecrets(
	ctx context.Context,
	token, path, sourcePath string,
	dst map[string]contract.VarEntry,
) error {
	fetched := 0
	for page := 1; ; page++ {
		if page > a.maxPages {
			return fmt.Errorf("fetching github secrets: exceeded pagination limit (%d pages)", a.maxPages)
		}
		var payload secretsResponse
		if err := a.getJSON(ctx, token, fmt.Sprintf("%s%s?per_page=100&page=%d", a.baseURL, path, page), &payload); err != nil {
			return fmt.Errorf("fetching github secrets: %w", err)
		}
		for _, item := range payload.Secrets {
			dst[item.Name] = contract.VarEntry{
				Key:        item.Name,
				HasValue:   false,
				SourcePath: sourcePath,
				Metadata:   map[string]string{"kind": "secret"},
			}
		}
		fetched += len(payload.Secrets)
		if len(payload.Secrets) < 100 || (payload.TotalCount > 0 && fetched >= payload.TotalCount) {
			break
		}
	}
	return nil
}

func (a *Adapter) getJSON(ctx context.Context, token, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); drainErr != nil {
			slog.Warn("failed to drain github response body", "error", drainErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close github response body", "error", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("github API returned HTTP %d for %s", resp.StatusCode, req.URL.Path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("reading response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return fmt.Errorf("github API response exceeds %d bytes", maxResponseBytes)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decoding github JSON: %w", err)
	}
	return nil
}
