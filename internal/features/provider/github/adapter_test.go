package github_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respondJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestAdapter_ShouldFetchRepositoryVariablesAndSecrets(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer ghp_test_token", r.Header.Get("Authorization"))

		switch r.URL.Path {
		case "/repos/pandusatrianura/EnvLens/actions/variables":
			respondJSON(w, map[string]any{
				"total_count": 2,
				"variables": []map[string]string{
					{"name": "PORT", "value": "8080"},
					{"name": "APP_ENV", "value": "production"},
				},
			})
		case "/repos/pandusatrianura/EnvLens/actions/secrets":
			respondJSON(w, map[string]any{
				"total_count": 1,
				"secrets": []map[string]string{
					{"name": "DATABASE_URL"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := github.NewAdapter(
		github.WithBaseURL(srv.URL),
		github.WithTokenProvider(func() string { return "ghp_test_token" }),
	)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gh://pandusatrianura/EnvLens",
		Scheme:   "gh",
		Location: "pandusatrianura/EnvLens",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "gh", snap.Adapter)
	require.Len(t, snap.Vars, 3)

	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.Equal(t, "variable", snap.Vars["PORT"].Metadata["kind"])
	assert.False(t, snap.Vars["DATABASE_URL"].HasValue)
	assert.Equal(t, "secret", snap.Vars["DATABASE_URL"].Metadata["kind"])
}

func TestAdapter_ShouldFetchEnvironmentScopedVariablesAndSecrets(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/app/environments/staging/variables":
			respondJSON(w, map[string]any{
				"variables": []map[string]string{{"name": "LOG_LEVEL", "value": "debug"}},
			})
		case "/repos/org/app/environments/staging/secrets":
			respondJSON(w, map[string]any{
				"secrets": []map[string]string{{"name": "JWT_SECRET"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := github.NewAdapter(
		github.WithBaseURL(srv.URL),
		github.WithTokenProvider(func() string { return "token" }),
	)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gh://org/app#staging",
		Scheme:   "gh",
		Location: "org/app",
		Selector: "staging",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 2)
	assert.Contains(t, snap.Vars, "LOG_LEVEL")
	assert.Contains(t, snap.Vars, "JWT_SECRET")
}

func TestAdapter_ShouldFailClosedOnAuthErrorsRateLimitsTimeoutsAndBadRefs(t *testing.T) {
	tests := []struct {
		name       string
		ref        provider.SourceRef
		token      string
		statusCode int
		delay      time.Duration
		wantSubstr string
	}{
		{
			name:       "should fail on missing token",
			ref:        provider.SourceRef{Raw: "gh://org/app", Scheme: "gh", Location: "org/app"},
			token:      "",
			wantSubstr: "GITHUB_TOKEN",
		},
		{
			name:       "should fail on malformed repo slug",
			ref:        provider.SourceRef{Raw: "gh://invalid", Scheme: "gh", Location: "invalid"},
			token:      "tok",
			wantSubstr: "owner/repo",
		},
		{
			name:       "should fail on 401 unauthorized without leaking token",
			ref:        provider.SourceRef{Raw: "gh://org/app", Scheme: "gh", Location: "org/app"},
			token:      "secret_tok_123",
			statusCode: http.StatusUnauthorized,
			wantSubstr: "401",
		},
		{
			name:       "should fail on 403 rate limit",
			ref:        provider.SourceRef{Raw: "gh://org/app", Scheme: "gh", Location: "org/app"},
			token:      "tok",
			statusCode: http.StatusForbidden,
			wantSubstr: "403",
		},
		{
			name:       "should fail on 404 not found",
			ref:        provider.SourceRef{Raw: "gh://org/app", Scheme: "gh", Location: "org/app"},
			token:      "tok",
			statusCode: http.StatusNotFound,
			wantSubstr: "404",
		},
		{
			name:       "should fail on request timeout",
			ref:        provider.SourceRef{Raw: "gh://org/app", Scheme: "gh", Location: "org/app"},
			token:      "tok",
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

			adapter := github.NewAdapter(
				github.WithBaseURL(srv.URL),
				github.WithTokenProvider(func() string { return tt.token }),
				github.WithHTTPClient(&http.Client{Timeout: 50 * time.Millisecond}),
			)

			// Act
			_, err := adapter.Fetch(context.Background(), tt.ref)

			// Assert
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantSubstr)
			if tt.token != "" {
				assert.NotContains(t, err.Error(), tt.token)
			}
		})
	}
}

func TestAdapter_ShouldPaginateAndFailClosedWhenExceedingMaxPages(t *testing.T) {
	// Arrange
	makeVars := func(start, count int) []map[string]string {
		out := make([]map[string]string, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, map[string]string{
				"name":  fmt.Sprintf("VAR_%03d", start+i),
				"value": "val",
			})
		}
		return out
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/app/actions/variables":
			page := r.URL.Query().Get("page")
			if page == "1" {
				respondJSON(w, map[string]any{
					"total_count": 120,
					"variables":   makeVars(0, 100),
				})
				return
			}
			respondJSON(w, map[string]any{
				"total_count": 120,
				"variables":   makeVars(100, 20),
			})
		case "/repos/org/app/actions/secrets":
			respondJSON(w, map[string]any{
				"total_count": 0,
				"secrets":     []map[string]string{},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Act - within maxPages (2) succeeds with all 120 items
	okAdapter := github.NewAdapter(
		github.WithBaseURL(srv.URL),
		github.WithTokenProvider(func() string { return "tok" }),
		github.WithMaxPages(2),
	)
	snap, err := okAdapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gh://org/app",
		Scheme:   "gh",
		Location: "org/app",
	})

	// Assert
	require.NoError(t, err)
	assert.Len(t, snap.Vars, 120)

	// Act - exceeding maxPages (1) fails closed instead of silently truncating
	cappedAdapter := github.NewAdapter(
		github.WithBaseURL(srv.URL),
		github.WithTokenProvider(func() string { return "tok" }),
		github.WithMaxPages(1),
	)
	_, capErr := cappedAdapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gh://org/app",
		Scheme:   "gh",
		Location: "org/app",
	})

	// Assert
	require.Error(t, capErr)
	assert.Contains(t, capErr.Error(), "exceeded pagination limit")
}

func TestAdapter_ShouldSkipSecretsEndpointWhenVariablesOnlyTrue(t *testing.T) {
	// Arrange
	secretsCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/app/actions/variables":
			respondJSON(w, map[string]any{
				"total_count": 1,
				"variables":   []map[string]string{{"name": "APP_ENV", "value": "staging"}},
			})
		case "/repos/org/app/actions/secrets":
			secretsCalled = true
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := github.NewAdapter(
		github.WithBaseURL(srv.URL),
		github.WithTokenProvider(func() string { return "tok" }),
	)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gh://org/app?variables_only=true",
		Scheme:   "gh",
		Location: "org/app",
		Params:   map[string]string{"variables_only": "true"},
	})

	// Assert
	require.NoError(t, err)
	assert.False(t, secretsCalled)
	require.Len(t, snap.Vars, 1)
	assert.Contains(t, snap.Vars, "APP_ENV")

	// Invalid variables_only param fails closed
	_, badErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "gh://org/app?variables_only=invalid",
		Scheme:   "gh",
		Location: "org/app",
		Params:   map[string]string{"variables_only": "invalid"},
	})
	require.Error(t, badErr)
	assert.ErrorIs(t, badErr, provider.ErrInvalidSourceRef)
}
