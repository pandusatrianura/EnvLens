package azurekv_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/azurekv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respondJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestAdapter_ShouldListSecretsViaNextLinkAndNormalizeEnvKeys(t *testing.T) {
	// Arrange
	authVal := "fixture-azurekv-bearer-999"
	var srvURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+authVal, r.Header.Get("Authorization"))
		assert.Equal(t, "/secrets", r.URL.Path)

		switch r.URL.Query().Get("$skiptoken") {
		case "":
			assert.Equal(t, "7.4", r.URL.Query().Get("api-version"))
			respondJSON(w, map[string]any{
				"value": []map[string]string{
					{"id": "https://prod-vault.vault.azure.net/secrets/database-url"},
					{"id": "https://prod-vault.vault.azure.net/secrets/ignored-key"},
				},
				"nextLink": srvURL + "/secrets?api-version=7.4&$skiptoken=page2",
			})
		case "page2":
			respondJSON(w, map[string]any{
				"value": []map[string]string{
					{"id": "https://prod-vault.vault.azure.net/secrets/app-port"},
				},
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	t.Setenv("AZURE_KEYVAULT_TOKEN", authVal)

	adapter := azurekv.NewAdapter(azurekv.WithBaseURL(srv.URL))

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "azure-kv://prod-vault?normalize=env",
		Scheme:   "azure-kv",
		Location: "prod-vault",
		Params:   map[string]string{"normalize": "env"},
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "azure-kv", snap.Adapter)
	require.Len(t, snap.Vars, 3)
	assert.Contains(t, snap.Vars, "DATABASE_URL")
	assert.Contains(t, snap.Vars, "APP_PORT")
	assert.Contains(t, snap.Vars, "IGNORED_KEY")
	assert.False(t, snap.Vars["DATABASE_URL"].HasValue)
	assert.Equal(t, "prod-vault", snap.Vars["DATABASE_URL"].Metadata["vault"])
}

func TestAdapter_ShouldPreserveOriginalSecretNamesAndFilterPrefix(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, map[string]any{
			"value": []map[string]string{
				{"id": "https://kv.vault.azure.net/secrets/API-KEY"},
				{"id": "https://kv.vault.azure.net/secrets/OTHER-KEY"},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("AZURE_KEYVAULT_TOKEN", "")
	t.Setenv("AZURE_ACCESS_TOKEN", "unit-test-azure-ref")

	adapter := azurekv.NewAdapter(azurekv.WithBaseURL(srv.URL))

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "azure-kv://myvault?prefix=API-",
		Scheme:   "azure-kv",
		Location: "myvault",
		Params:   map[string]string{"prefix": "API-"},
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 1)
	assert.Contains(t, snap.Vars, "API-KEY")
}

func TestAdapter_ShouldFailClosedOnInvalidVaultUntrustedNextLinkAndHTTPErrors(t *testing.T) {
	cases := []struct {
		name       string
		ref        provider.SourceRef
		token      string
		statusCode int
		rawBody    string
		maxPages   int
		wantSubstr string
	}{
		{
			name:       "should reject invalid vault name to prevent host injection",
			ref:        provider.SourceRef{Raw: "azure-kv://bad.host/evil", Scheme: "azure-kv", Location: "bad.host/evil"},
			token:      "unit-test-azure-ref",
			wantSubstr: "invalid Azure Key Vault name",
		},
		{
			name:       "should reject short vault name under 3 chars",
			ref:        provider.SourceRef{Raw: "azure-kv://ab", Scheme: "azure-kv", Location: "ab"},
			token:      "unit-test-azure-ref",
			wantSubstr: "invalid Azure Key Vault name",
		},
		{
			name:       "should fail when bearer token is missing",
			ref:        provider.SourceRef{Raw: "azure-kv://myvault", Scheme: "azure-kv", Location: "myvault"},
			token:      "",
			wantSubstr: "AZURE_KEYVAULT_TOKEN",
		},
		{
			name:       "should reject untrusted nextLink origin",
			ref:        provider.SourceRef{Raw: "azure-kv://myvault", Scheme: "azure-kv", Location: "myvault"},
			token:      "unit-test-azure-secret-check",
			statusCode: http.StatusOK,
			rawBody:    `{"value":[{"id":"https://myvault.vault.azure.net/secrets/A"}],"nextLink":"https://attacker.example.com/secrets"}`,
			wantSubstr: "untrusted nextLink origin",
		},
		{
			name:       "should fail on 403 forbidden without leaking token",
			ref:        provider.SourceRef{Raw: "azure-kv://myvault", Scheme: "azure-kv", Location: "myvault"},
			token:      "unit-test-azure-secret-check",
			statusCode: http.StatusForbidden,
			wantSubstr: "403",
		},
		{
			name:       "should fail when pagination exceeds max pages",
			ref:        provider.SourceRef{Raw: "azure-kv://myvault", Scheme: "azure-kv", Location: "myvault"},
			token:      "unit-test-azure-ref",
			statusCode: http.StatusOK,
			maxPages:   1,
			wantSubstr: "exceeded max pages",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			baseURL := "https://myvault.vault.azure.net"
			if tc.statusCode != 0 {
				var srvURL string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.statusCode)
					body := tc.rawBody
					if tc.maxPages == 1 && body == "" {
						body = `{"value":[{"id":"https://myvault.vault.azure.net/secrets/A"}],"nextLink":"` + srvURL + `/secrets?api-version=7.4&page=2"}`
					}
					if body != "" {
						if _, wErr := w.Write([]byte(body)); wErr != nil {
							t.Errorf("writing test response: %v", wErr)
						}
					}
				}))
				defer srv.Close()
				srvURL = srv.URL
				baseURL = srv.URL
			}

			opts := []azurekv.Option{
				azurekv.WithBaseURL(baseURL),
				azurekv.WithTokenProvider(func() string { return tc.token }),
			}
			if tc.maxPages > 0 {
				opts = append(opts, azurekv.WithMaxPages(tc.maxPages))
			}
			adapter := azurekv.NewAdapter(opts...)

			// Act
			_, err := adapter.Fetch(context.Background(), tc.ref)

			// Assert
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantSubstr)
			if tc.token != "" {
				assert.NotContains(t, err.Error(), tc.token)
			}
		})
	}
}

func TestAdapter_ShouldEnforceHTTPTimeout(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(200 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	adapter := azurekv.NewAdapter(
		azurekv.WithBaseURL(srv.URL),
		azurekv.WithTokenProvider(func() string { return "unit-test-azure-ref" }),
		azurekv.WithHTTPClient(&http.Client{Timeout: 30 * time.Millisecond}),
	)

	// Act
	_, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "azure-kv://myvault",
		Scheme:   "azure-kv",
		Location: "myvault",
	})

	// Assert
	require.Error(t, err)
}
