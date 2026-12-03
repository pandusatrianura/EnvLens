package provider_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSourceRef_ShouldParseExplicitSchemesAndAutoDetectFiles(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantScheme   string
		wantLocation string
		wantSelector string
		wantParams   map[string]string
		wantErr      bool
	}{
		{
			name:         "should parse explicit dotenv scheme",
			raw:          "dotenv://.env.production",
			wantScheme:   "dotenv",
			wantLocation: ".env.production",
		},
		{
			name:         "should parse explicit compose scheme with service selector",
			raw:          "compose://deploy/docker-compose.yml#api",
			wantScheme:   "compose",
			wantLocation: "deploy/docker-compose.yml",
			wantSelector: "api",
		},
		{
			name:         "should parse explicit helm scheme with path selector",
			raw:          "helm://charts/app/values.yaml#env",
			wantScheme:   "helm",
			wantLocation: "charts/app/values.yaml",
			wantSelector: "env",
		},
		{
			name:         "should parse explicit github scheme",
			raw:          "gh://pandusatrianura/EnvLens#production",
			wantScheme:   "gh",
			wantLocation: "pandusatrianura/EnvLens",
			wantSelector: "production",
		},
		{
			name:         "should auto-detect .env filename",
			raw:          ".env.example",
			wantScheme:   "dotenv",
			wantLocation: ".env.example",
		},
		{
			name:         "should auto-detect docker-compose filename",
			raw:          "docker-compose.yml",
			wantScheme:   "compose",
			wantLocation: "docker-compose.yml",
		},
		{
			name:         "should auto-detect helm values filename",
			raw:          "charts/values.yaml",
			wantScheme:   "helm",
			wantLocation: "charts/values.yaml",
		},
		{
			name:    "should reject empty source",
			raw:     "   ",
			wantErr: true,
		},
		{
			name:    "should reject scheme with empty location",
			raw:     "dotenv://",
			wantErr: true,
		},
		{
			name:         "should auto-detect toml filename",
			raw:          "wrangler.toml",
			wantScheme:   "toml",
			wantLocation: "wrangler.toml",
		},
		{
			name:         "should auto-detect tfvars filename",
			raw:          "terraform.tfvars",
			wantScheme:   "tfvars",
			wantLocation: "terraform.tfvars",
		},
		{
			name:    "should reject unrecognized filename without explicit scheme",
			raw:     "config.ini",
			wantErr: true,
		},
		{
			name:         "should parse env scheme without location",
			raw:          "env://",
			wantScheme:   "env",
			wantLocation: "",
		},
		{
			name:         "should parse env scheme with prefix query and selector",
			raw:          "env://process?prefix=APP_#APP_",
			wantScheme:   "env",
			wantLocation: "process",
			wantSelector: "APP_",
			wantParams:   map[string]string{"prefix": "APP_"},
		},
		{
			name:         "should parse github scheme with variables_only query and environment selector",
			raw:          "gh://org/app?variables_only=true#production",
			wantScheme:   "gh",
			wantLocation: "org/app",
			wantSelector: "production",
			wantParams:   map[string]string{"variables_only": "true"},
		},
		{
			name:    "should reject invalid URL query encoding",
			raw:     "env://?prefix=%ZZ",
			wantErr: true,
		},
		{
			name:    "should reject empty query parameter key",
			raw:     "env://?=val",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange & Act
			got, err := provider.ParseSourceRef(tt.raw)

			// Assert
			if tt.wantErr {
				require.Error(t, err)
				assert.True(t, errors.Is(err, provider.ErrInvalidSourceRef))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantScheme, got.Scheme)
			assert.Equal(t, tt.wantLocation, got.Location)
			assert.Equal(t, tt.wantSelector, got.Selector)
			if tt.wantParams != nil {
				assert.Equal(t, tt.wantParams, got.Params)
			}
		})
	}
}

func TestRegistry_ShouldRegisterResolveAndFetchFromAdapters(t *testing.T) {
	// Arrange
	reg := provider.NewRegistry()
	mockDotenv := &provider.MockAdapter{
		AdapterName: "dotenv",
		Snapshot: contract.SourceSnapshot{
			Source:  "dotenv://.env",
			Adapter: "dotenv",
			Vars: map[string]contract.VarEntry{
				"PORT": {Key: "PORT", Value: contract.NewSecretValue("8080"), HasValue: true},
			},
		},
	}
	require.NoError(t, reg.Register(mockDotenv))

	// Act
	snap, err := reg.Fetch(context.Background(), ".env")

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "dotenv", snap.Adapter)
	assert.Contains(t, snap.Vars, "PORT")
	assert.Equal(t, []string{"dotenv"}, reg.List())
}

func TestRegistry_ShouldReturnErrUnknownProviderWhenNotRegistered(t *testing.T) {
	// Arrange
	reg := provider.NewRegistry()

	// Act
	_, err := reg.Fetch(context.Background(), "ssm:///prod/app")

	// Assert
	require.Error(t, err)
	assert.True(t, errors.Is(err, provider.ErrUnknownProvider))
}

func TestOSFileReader_ShouldReadFileAndRespectCancellationAndErrors(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(path, []byte("PORT=8080\n"), 0o600))
	reader := provider.OSFileReader{}

	// Act
	data, err := reader.ReadFile(context.Background(), path)

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "PORT=8080\n", string(data))

	// Act - cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, cancelErr := reader.ReadFile(ctx, path)
	require.Error(t, cancelErr)
	assert.ErrorIs(t, cancelErr, context.Canceled)

	// Act - missing file
	_, missingErr := reader.ReadFile(context.Background(), filepath.Join(dir, "missing.env"))
	require.Error(t, missingErr)
	assert.ErrorIs(t, missingErr, os.ErrNotExist)
}
