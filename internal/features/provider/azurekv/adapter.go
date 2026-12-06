package azurekv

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
	apiVersion         = "7.4"
	defaultHTTPTimeout = 10 * time.Second
	maxResponseBytes   = 4 << 20 // 4 MiB safety cap for API responses
	defaultMaxPages    = 20
)

var validVaultName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{1,22}[a-zA-Z0-9]$`)

// HTTPDoer abstracts http.Client.Do for isolated testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Option configures the Azure Key Vault Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the Key Vault endpoint URL (used for sovereign clouds or httptest).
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

// WithTokenProvider configures how the Azure Key Vault Bearer token is retrieved.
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

// Adapter lists secret keys from Azure Key Vault without fetching secret values.
type Adapter struct {
	baseURL       string
	client        HTTPDoer
	tokenProvider func() string
	maxPages      int
}

// NewAdapter constructs an Azure Key Vault Adapter with safe defaults.
func NewAdapter(opts ...Option) *Adapter {
	a := &Adapter{
		client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		tokenProvider: func() string {
			if tok := strings.TrimSpace(os.Getenv("AZURE_KEYVAULT_TOKEN")); tok != "" {
				return tok
			}
			return os.Getenv("AZURE_ACCESS_TOKEN")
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
	return "azure-kv"
}

// Fetch lists secret keys for `azure-kv://<vaultName>` with HasValue: false.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	vaultName := strings.Trim(strings.TrimSpace(ref.Location), "/")
	if !validVaultName.MatchString(vaultName) {
		return contract.SourceSnapshot{}, fmt.Errorf("%w: invalid Azure Key Vault name %q", provider.ErrInvalidSourceRef, ref.Location)
	}

	token := strings.TrimSpace(a.tokenProvider())
	if token == "" {
		return contract.SourceSnapshot{}, errors.New("azure-kv adapter requires AZURE_KEYVAULT_TOKEN or AZURE_ACCESS_TOKEN to be set")
	}

	baseURL := a.baseURL
	if baseURL == "" {
		baseURL = fmt.Sprintf("https://%s.vault.azure.net", vaultName)
	}
	baseParsed, err := validateBaseOrigin(baseURL)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	prefix := strings.TrimSpace(ref.Params["prefix"])
	normalizeEnv := strings.EqualFold(strings.TrimSpace(ref.Params["normalize"]), "env")

	items, err := a.listAllSecrets(ctx, token, baseURL, baseParsed)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	vars := make(map[string]contract.VarEntry, len(items))
	for _, item := range items {
		key := extractSecretKey(item.ID)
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
				"vault": vaultName,
				"id":    item.ID,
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
	ID string `json:"id"`
}

type listSecretsResponse struct {
	Value    []secretItem `json:"value"`
	NextLink string       `json:"nextLink"`
}

func validateBaseOrigin(rawBase string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(rawBase), "/"))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("azure-kv adapter received invalid base URL %q", rawBase)
	}
	return parsed, nil
}

func validateNextLinkOrigin(baseOrigin *url.URL, nextLink string) error {
	nextParsed, err := url.Parse(strings.TrimSpace(nextLink))
	if err != nil {
		return fmt.Errorf("azure-kv received invalid nextLink URL: %w", err)
	}
	if nextParsed.Scheme != baseOrigin.Scheme || !strings.EqualFold(nextParsed.Host, baseOrigin.Host) {
		return fmt.Errorf("azure-kv rejected untrusted nextLink origin %q", nextParsed.Host)
	}
	return nil
}

func (a *Adapter) listAllSecrets(ctx context.Context, token, baseURL string, baseOrigin *url.URL) ([]secretItem, error) {
	var all []secretItem
	endpoint := baseURL + "/secrets?api-version=" + apiVersion

	for page := 1; page <= a.maxPages; page++ {
		respPage, err := a.fetchPage(ctx, token, endpoint)
		if err != nil {
			return nil, err
		}
		all = append(all, respPage.Value...)

		next := strings.TrimSpace(respPage.NextLink)
		if next == "" {
			return all, nil
		}
		if err := validateNextLinkOrigin(baseOrigin, next); err != nil {
			return nil, err
		}
		endpoint = next
	}

	return nil, fmt.Errorf("azure-kv pagination exceeded max pages (%d)", a.maxPages)
}

func (a *Adapter) fetchPage(ctx context.Context, token, endpoint string) (listSecretsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return listSecretsResponse{}, fmt.Errorf("building azure-kv request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return listSecretsResponse{}, err
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); drainErr != nil {
			slog.Warn("failed to drain azure-kv response body", "error", drainErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close azure-kv response body", "error", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return listSecretsResponse{}, fmt.Errorf("azure-kv API returned HTTP %d for %s", resp.StatusCode, req.URL.Path)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return listSecretsResponse{}, fmt.Errorf("reading azure-kv response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return listSecretsResponse{}, fmt.Errorf("azure-kv API response exceeds %d bytes", maxResponseBytes)
	}

	var decoded listSecretsResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return listSecretsResponse{}, fmt.Errorf("decoding azure-kv JSON: %w", err)
	}
	return decoded, nil
}

func extractSecretKey(secretID string) string {
	trimmed := strings.TrimSpace(secretID)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	path := trimmed
	if err == nil && parsed.Path != "" {
		path = parsed.Path
	}
	const marker = "/secrets/"
	idx := strings.LastIndex(path, marker)
	if idx < 0 {
		return ""
	}
	rest := strings.Trim(path[idx+len(marker):], "/")
	if slashIdx := strings.Index(rest, "/"); slashIdx >= 0 {
		rest = rest[:slashIdx]
	}
	return strings.TrimSpace(rest)
}
