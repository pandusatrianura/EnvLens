package vault_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/vault"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respondJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestAdapter_ShouldFetchKVv2SecretsAndNamespaceHeader(t *testing.T) {
	// Arrange
	authVal := "fixture-vault-ref-999"
	sampleDSN := "postgres://db.example.internal:5432/app"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, authVal, r.Header.Get("X-Vault-Token"))
		assert.Equal(t, "team-platform", r.Header.Get("X-Vault-Namespace"))
		assert.Equal(t, "/v1/secret/data/prod/myapp", r.URL.Path)

		respondJSON(w, map[string]any{
			"data": map[string]any{
				"data": map[string]any{
					"PORT":         8080,
					"ENABLE_CACHE": true,
					"DATABASE_URL": sampleDSN,
					"EMPTY_PLACE":  nil,
				},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("VAULT_ADDR", srv.URL)
	t.Setenv("VAULT_TOKEN", authVal)
	t.Setenv("VAULT_NAMESPACE", "team-platform")

	adapter := vault.NewAdapter()

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "vault://secret/prod/myapp",
		Scheme:   "vault",
		Location: "secret/prod/myapp",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "vault", snap.Adapter)
	require.Len(t, snap.Vars, 4)

	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.Equal(t, "secret", snap.Vars["PORT"].Metadata["mount"])
	assert.Equal(t, "prod/myapp", snap.Vars["PORT"].Metadata["path"])
	assert.False(t, snap.Vars["EMPTY_PLACE"].HasValue)
	assert.NotContains(t, snap.Vars["DATABASE_URL"].Value.String(), "db.example.internal")

	var gotPort, gotCache string
	snap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	snap.Vars["ENABLE_CACHE"].Value.Inspect(func(raw string) { gotCache = raw })
	assert.Equal(t, "8080", gotPort)
	assert.Equal(t, "true", gotCache)
}

func TestAdapter_ShouldOmitNamespaceHeaderWhenUnset(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Vault-Namespace"))
		assert.Equal(t, "/v1/kv/data/api", r.URL.Path)

		respondJSON(w, map[string]any{
			"data": map[string]any{
				"data": map[string]any{
					"APP_ENV": "staging",
				},
			},
		})
	}))
	defer srv.Close()

	adapter := vault.NewAdapter(
		vault.WithBaseURL(srv.URL),
		vault.WithTokenProvider(func() string { return "unit-test-vault-ref" }),
		vault.WithNamespaceProvider(func() string { return "" }),
	)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "vault://kv/api",
		Scheme:   "vault",
		Location: "kv/api",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 1)
	assert.True(t, snap.Vars["APP_ENV"].HasValue)
}

func TestAdapter_ShouldFailClosedOnAuthConfigAndHTTPErrorsWithoutLeakingToken(t *testing.T) {
	cases := []struct {
		name       string
		ref        provider.SourceRef
		addr       string
		token      string
		statusCode int
		rawBody    string
		wantSubstr string
	}{
		{
			name:       "should reject malformed source ref without mount/path",
			ref:        provider.SourceRef{Raw: "vault://secret", Scheme: "vault", Location: "secret"},
			addr:       "https://vault.example.internal",
			token:      "unit-test-vault-ref",
			wantSubstr: "mount/path",
		},
		{
			name:       "should fail when VAULT_ADDR is missing",
			ref:        provider.SourceRef{Raw: "vault://secret/app", Scheme: "vault", Location: "secret/app"},
			addr:       "",
			token:      "unit-test-vault-ref",
			wantSubstr: "VAULT_ADDR",
		},
		{
			name:       "should fail when VAULT_TOKEN is missing",
			ref:        provider.SourceRef{Raw: "vault://secret/app", Scheme: "vault", Location: "secret/app"},
			addr:       "https://vault.example.internal",
			token:      "",
			wantSubstr: "VAULT_TOKEN",
		},
		{
			name:       "should fail on 403 forbidden without leaking token",
			ref:        provider.SourceRef{Raw: "vault://secret/app", Scheme: "vault", Location: "secret/app"},
			token:      "unit-test-vault-secret-check",
			statusCode: http.StatusForbidden,
			wantSubstr: "403",
		},
		{
			name:       "should fail on 404 not found",
			ref:        provider.SourceRef{Raw: "vault://secret/missing", Scheme: "vault", Location: "secret/missing"},
			token:      "unit-test-vault-ref",
			statusCode: http.StatusNotFound,
			wantSubstr: "404",
		},
		{
			name:       "should fail on malformed JSON payload",
			ref:        provider.SourceRef{Raw: "vault://secret/app", Scheme: "vault", Location: "secret/app"},
			token:      "unit-test-vault-ref",
			statusCode: http.StatusOK,
			rawBody:    "{invalid",
			wantSubstr: "decoding vault JSON",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			addr := tc.addr
			if tc.statusCode != 0 {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.statusCode)
					if tc.rawBody != "" {
						if _, wErr := w.Write([]byte(tc.rawBody)); wErr != nil {
							t.Errorf("writing test response: %v", wErr)
						}
					}
				}))
				defer srv.Close()
				addr = srv.URL
			}

			adapter := vault.NewAdapter(
				vault.WithBaseURL(addr),
				vault.WithTokenProvider(func() string { return tc.token }),
				vault.WithNamespaceProvider(func() string { return "" }),
			)
			if tc.addr == "" && tc.statusCode == 0 {
				t.Setenv("VAULT_ADDR", "")
				adapter = vault.NewAdapter(
					vault.WithTokenProvider(func() string { return tc.token }),
				)
			}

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

	adapter := vault.NewAdapter(
		vault.WithBaseURL(srv.URL),
		vault.WithTokenProvider(func() string { return "unit-test-vault-ref" }),
		vault.WithHTTPClient(&http.Client{Timeout: 30 * time.Millisecond}),
	)

	// Act
	_, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "vault://secret/app",
		Scheme:   "vault",
		Location: "secret/app",
	})

	// Assert
	require.Error(t, err)
}
