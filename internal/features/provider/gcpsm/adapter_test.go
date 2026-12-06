package gcpsm_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/gcpsm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respondJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestAdapter_ShouldListPaginatedSecretsAndSupportNormalizeAndPrefix(t *testing.T) {
	// Arrange
	authVal := "fixture-gcpsm-bearer-999"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+authVal, r.Header.Get("Authorization"))
		assert.Equal(t, "/v1/projects/my-prod-project/secrets", r.URL.Path)

		switch r.URL.Query().Get("pageToken") {
		case "":
			respondJSON(w, map[string]any{
				"secrets": []map[string]string{
					{"name": "projects/123/secrets/app-port"},
					{"name": "projects/123/secrets/other-key"},
				},
				"nextPageToken": "page-2-token",
			})
		case "page-2-token":
			respondJSON(w, map[string]any{
				"secrets": []map[string]string{
					{"name": "projects/123/secrets/app-database-url"},
				},
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	t.Setenv("GOOGLE_OAUTH_ACCESS_TOKEN", authVal)

	adapter := gcpsm.NewAdapter(gcpsm.WithBaseURL(srv.URL))

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gcp-sm://my-prod-project?prefix=APP_&normalize=env",
		Scheme:   "gcp-sm",
		Location: "my-prod-project",
		Params: map[string]string{
			"prefix":    "APP_",
			"normalize": "env",
		},
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "gcp-sm", snap.Adapter)
	require.Len(t, snap.Vars, 2)
	assert.Contains(t, snap.Vars, "APP_PORT")
	assert.Contains(t, snap.Vars, "APP_DATABASE_URL")
	assert.NotContains(t, snap.Vars, "OTHER_KEY")
	assert.False(t, snap.Vars["APP_PORT"].HasValue)
	assert.Equal(t, "my-prod-project", snap.Vars["APP_PORT"].Metadata["project"])
}

func TestAdapter_ShouldPreserveExactSecretNamesByDefault(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, map[string]any{
			"secrets": []map[string]string{
				{"name": "projects/123/secrets/DATABASE_URL"},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("GOOGLE_OAUTH_ACCESS_TOKEN", "")
	t.Setenv("GCP_ACCESS_TOKEN", "unit-test-gcp-ref")

	adapter := gcpsm.NewAdapter(gcpsm.WithBaseURL(srv.URL))

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gcp-sm://proj-1",
		Scheme:   "gcp-sm",
		Location: "proj-1",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 1)
	assert.Contains(t, snap.Vars, "DATABASE_URL")
	assert.False(t, snap.Vars["DATABASE_URL"].HasValue)
}

func TestAdapter_ShouldFailClosedOnInvalidRefsAuthErrorsAndMaxPages(t *testing.T) {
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
			name:       "should reject invalid project ID with path slash",
			ref:        provider.SourceRef{Raw: "gcp-sm://bad/project", Scheme: "gcp-sm", Location: "bad/project"},
			token:      "unit-test-gcp-ref",
			wantSubstr: "invalid GCP project ID",
		},
		{
			name:       "should fail when access token is missing",
			ref:        provider.SourceRef{Raw: "gcp-sm://proj-1", Scheme: "gcp-sm", Location: "proj-1"},
			token:      "",
			wantSubstr: "GOOGLE_OAUTH_ACCESS_TOKEN",
		},
		{
			name:       "should fail on 401 unauthorized without leaking token",
			ref:        provider.SourceRef{Raw: "gcp-sm://proj-1", Scheme: "gcp-sm", Location: "proj-1"},
			token:      "unit-test-gcp-secret-check",
			statusCode: http.StatusUnauthorized,
			wantSubstr: "401",
		},
		{
			name:       "should fail on 404 project not found",
			ref:        provider.SourceRef{Raw: "gcp-sm://proj-missing", Scheme: "gcp-sm", Location: "proj-missing"},
			token:      "unit-test-gcp-ref",
			statusCode: http.StatusNotFound,
			wantSubstr: "404",
		},
		{
			name:       "should fail when pagination exceeds max pages",
			ref:        provider.SourceRef{Raw: "gcp-sm://proj-1", Scheme: "gcp-sm", Location: "proj-1"},
			token:      "unit-test-gcp-ref",
			statusCode: http.StatusOK,
			rawBody:    `{"secrets":[{"name":"projects/1/secrets/KEY"}],"nextPageToken":"forever"}`,
			maxPages:   2,
			wantSubstr: "exceeded max pages",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			baseURL := "https://secretmanager.example.internal"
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
				baseURL = srv.URL
			}

			opts := []gcpsm.Option{
				gcpsm.WithBaseURL(baseURL),
				gcpsm.WithTokenProvider(func() string { return tc.token }),
			}
			if tc.maxPages > 0 {
				opts = append(opts, gcpsm.WithMaxPages(tc.maxPages))
			}
			adapter := gcpsm.NewAdapter(opts...)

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

	adapter := gcpsm.NewAdapter(
		gcpsm.WithBaseURL(srv.URL),
		gcpsm.WithTokenProvider(func() string { return "unit-test-gcp-ref" }),
		gcpsm.WithHTTPClient(&http.Client{Timeout: 30 * time.Millisecond}),
	)

	// Act
	_, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gcp-sm://proj-1",
		Scheme:   "gcp-sm",
		Location: "proj-1",
	})

	// Assert
	require.Error(t, err)
}
