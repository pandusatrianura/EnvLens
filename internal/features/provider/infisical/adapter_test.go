package infisical_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/infisical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respondJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestAdapter_ShouldFetchSecretsAndSupportSelfHostedBaseURLAndSecretPath(t *testing.T) {
	// Arrange
	authVal := "fixture-infisical-auth-999"
	sampleDSN := "postgres://db.example.internal:5432/app"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+authVal, r.Header.Get("Authorization"))
		assert.Equal(t, "/api/v3/secrets/raw", r.URL.Path)
		assert.Equal(t, "proj-123", r.URL.Query().Get("workspaceId"))
		assert.Equal(t, "prod", r.URL.Query().Get("environment"))
		assert.Equal(t, "/backend", r.URL.Query().Get("secretPath"))

		respondJSON(w, map[string]any{
			"secrets": []map[string]string{
				{"secretKey": "PORT", "secretValue": "8080"},
				{"secretKey": "DATABASE_URL", "secretValue": sampleDSN},
			},
		})
	}))
	defer srv.Close()

	// Verify INFISICAL_API_URL configures self-hosted base URL automatically
	t.Setenv("INFISICAL_API_URL", srv.URL)
	t.Setenv("INFISICAL_TOKEN", authVal)

	adapter := infisical.NewAdapter()

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "infisical://proj-123/prod#backend",
		Scheme:   "infisical",
		Location: "proj-123/prod",
		Selector: "backend",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "infisical", snap.Adapter)
	require.Len(t, snap.Vars, 2)
	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.Equal(t, "/backend", snap.Vars["PORT"].Metadata["secretPath"])
	assert.NotContains(t, snap.Vars["DATABASE_URL"].Value.String(), "db.example.internal")

	var gotPort string
	snap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "8080", gotPort)
}

func TestAdapter_ShouldDefaultSecretPathToRootWhenSelectorOmitted(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/", r.URL.Query().Get("secretPath"))
		respondJSON(w, map[string]any{
			"secrets": []map[string]string{
				{"secretKey": "APP_ENV", "secretValue": "staging"},
			},
		})
	}))
	defer srv.Close()

	adapter := infisical.NewAdapter(
		infisical.WithBaseURL(srv.URL),
		infisical.WithTokenProvider(func() string { return "tok" }),
	)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "infisical://proj-123/staging",
		Scheme:   "infisical",
		Location: "proj-123/staging",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 1)
	assert.Equal(t, "/", snap.Vars["APP_ENV"].Metadata["secretPath"])
}

func TestAdapter_ShouldFailClosedOnAuthErrorsTimeoutsAndBadRefs(t *testing.T) {
	tests := []struct {
		name       string
		ref        provider.SourceRef
		bearer     string
		statusCode int
		delay      time.Duration
		wantSubstr string
	}{
		{
			name:       "should fail on missing INFISICAL_TOKEN",
			ref:        provider.SourceRef{Raw: "infisical://proj/prod", Scheme: "infisical", Location: "proj/prod"},
			bearer:     "",
			wantSubstr: "INFISICAL_TOKEN",
		},
		{
			name:       "should fail on malformed project/env ref",
			ref:        provider.SourceRef{Raw: "infisical://onlyproj", Scheme: "infisical", Location: "onlyproj"},
			bearer:     "tok",
			wantSubstr: "projectID/envSlug",
		},
		{
			name:       "should fail on 401 unauthorized without leaking header",
			ref:        provider.SourceRef{Raw: "infisical://proj/prod", Scheme: "infisical", Location: "proj/prod"},
			bearer:     "fixture-bearer-check",
			statusCode: http.StatusUnauthorized,
			wantSubstr: "401",
		},
		{
			name:       "should fail on 403 forbidden",
			ref:        provider.SourceRef{Raw: "infisical://proj/prod", Scheme: "infisical", Location: "proj/prod"},
			bearer:     "tok",
			statusCode: http.StatusForbidden,
			wantSubstr: "403",
		},
		{
			name:       "should fail on 404 not found",
			ref:        provider.SourceRef{Raw: "infisical://proj/prod", Scheme: "infisical", Location: "proj/prod"},
			bearer:     "tok",
			statusCode: http.StatusNotFound,
			wantSubstr: "404",
		},
		{
			name:       "should fail on request timeout",
			ref:        provider.SourceRef{Raw: "infisical://proj/prod", Scheme: "infisical", Location: "proj/prod"},
			bearer:     "tok",
			statusCode: http.StatusOK,
			delay:      150 * time.Millisecond,
			wantSubstr: "context deadline exceeded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.delay > 0 {
					time.Sleep(tt.delay)
				}
				w.WriteHeader(tt.statusCode)
			}))
			defer srv.Close()

			adapter := infisical.NewAdapter(
				infisical.WithBaseURL(srv.URL),
				infisical.WithTokenProvider(func() string { return tt.bearer }),
				infisical.WithHTTPClient(&http.Client{Timeout: 50 * time.Millisecond}),
			)

			// Act
			_, err := adapter.Fetch(context.Background(), tt.ref)

			// Assert
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantSubstr)
			if tt.bearer != "" {
				assert.NotContains(t, err.Error(), tt.bearer)
			}
		})
	}
}
