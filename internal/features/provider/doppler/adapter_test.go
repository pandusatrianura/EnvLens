package doppler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/doppler"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respondJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestAdapter_ShouldFetchDopplerConfigSecretsAndRedactValues(t *testing.T) {
	// Arrange
	fixtureCred := "dp_fixture_auth_999"
	fixtureDB := "postgres://user:fixturepass@db:5432/app"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+fixtureCred, r.Header.Get("Authorization"))
		assert.Equal(t, "/v3/configs/config/secrets/download", r.URL.Path)
		assert.Equal(t, "envlens", r.URL.Query().Get("project"))
		assert.Equal(t, "prd", r.URL.Query().Get("config"))
		assert.Equal(t, "json", r.URL.Query().Get("format"))

		respondJSON(w, map[string]string{
			"PORT":         "8080",
			"DATABASE_URL": fixtureDB,
		})
	}))
	defer srv.Close()

	adapter := doppler.NewAdapter(
		doppler.WithBaseURL(srv.URL),
		doppler.WithTokenProvider(func() string { return fixtureCred }),
	)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "doppler://envlens/prd",
		Scheme:   "doppler",
		Location: "envlens/prd",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "doppler", snap.Adapter)
	require.Len(t, snap.Vars, 2)
	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.True(t, snap.Vars["DATABASE_URL"].HasValue)
	assert.NotContains(t, snap.Vars["DATABASE_URL"].Value.String(), "fixturepass")

	var gotPort string
	snap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "8080", gotPort)
}

func TestAdapter_ShouldFailClosedOnAuthErrorsTimeoutsAndBadRefs(t *testing.T) {
	tests := []struct {
		name       string
		ref        provider.SourceRef
		token      string
		statusCode int
		delay      time.Duration
		wantSubstr string
	}{
		{
			name:       "should fail on missing DOPPLER_TOKEN",
			ref:        provider.SourceRef{Raw: "doppler://app/prd", Scheme: "doppler", Location: "app/prd"},
			token:      "",
			wantSubstr: "DOPPLER_TOKEN",
		},
		{
			name:       "should fail on malformed project/config ref",
			ref:        provider.SourceRef{Raw: "doppler://onlyproject", Scheme: "doppler", Location: "onlyproject"},
			token:      "tok",
			wantSubstr: "project/config",
		},
		{
			name:       "should fail on 401 unauthorized without leaking token",
			ref:        provider.SourceRef{Raw: "doppler://app/prd", Scheme: "doppler", Location: "app/prd"},
			token:      "dp_fixture_leaked_check",
			statusCode: http.StatusUnauthorized,
			wantSubstr: "401",
		},
		{
			name:       "should fail on 403 forbidden",
			ref:        provider.SourceRef{Raw: "doppler://app/prd", Scheme: "doppler", Location: "app/prd"},
			token:      "tok",
			statusCode: http.StatusForbidden,
			wantSubstr: "403",
		},
		{
			name:       "should fail on 404 not found",
			ref:        provider.SourceRef{Raw: "doppler://app/prd", Scheme: "doppler", Location: "app/prd"},
			token:      "tok",
			statusCode: http.StatusNotFound,
			wantSubstr: "404",
		},
		{
			name:       "should fail on request timeout",
			ref:        provider.SourceRef{Raw: "doppler://app/prd", Scheme: "doppler", Location: "app/prd"},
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

			adapter := doppler.NewAdapter(
				doppler.WithBaseURL(srv.URL),
				doppler.WithTokenProvider(func() string { return tt.token }),
				doppler.WithHTTPClient(&http.Client{Timeout: 50 * time.Millisecond}),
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
