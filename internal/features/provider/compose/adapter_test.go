package compose_test

import (
	"context"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/compose"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdapter_ShouldExtractListAndMapEnvironmentVarsWithLineNumbers(t *testing.T) {
	// Arrange
	composeYAML := `
services:
  api:
    image: envlens/api:latest
    environment:
      PORT: 8080
      APP_ENV: production
      API_TOKEN: ${API_TOKEN}
  worker:
    image: envlens/worker:latest
    environment:
      - QUEUE_URL=redis://redis:6379
      - CONCURRENCY=4
      - PASSTHROUGH_VAR
`
	reader := provider.MemoryFileReader{
		Files: map[string][]byte{"docker-compose.yml": []byte(composeYAML)},
	}
	adapter := compose.NewAdapter(reader)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "docker-compose.yml",
		Scheme:   "compose",
		Location: "docker-compose.yml",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "compose", snap.Adapter)
	require.Len(t, snap.Vars, 6)

	assert.Equal(t, 6, snap.Vars["PORT"].Line)
	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.Equal(t, "api", snap.Vars["PORT"].Metadata["service"])

	// Interpolated ${API_TOKEN} has key present without literal value
	assert.False(t, snap.Vars["API_TOKEN"].HasValue)
	assert.Equal(t, "true", snap.Vars["API_TOKEN"].Metadata["interpolated"])

	assert.True(t, snap.Vars["QUEUE_URL"].HasValue)
	assert.Equal(t, "worker", snap.Vars["QUEUE_URL"].Metadata["service"])
	assert.False(t, snap.Vars["PASSTHROUGH_VAR"].HasValue)
}

func TestAdapter_ShouldFilterByServiceSelectorAndErrorWhenMissing(t *testing.T) {
	// Arrange
	composeYAML := `
services:
  api:
    environment:
      PORT: 3000
  worker:
    environment:
      WORKER_ID: w1
`
	adapter := compose.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{"docker-compose.yml": []byte(composeYAML)},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "compose://docker-compose.yml#api",
		Scheme:   "compose",
		Location: "docker-compose.yml",
		Selector: "api",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 1)
	assert.Contains(t, snap.Vars, "PORT")
	assert.NotContains(t, snap.Vars, "WORKER_ID")

	// Missing service selector
	_, missingErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "compose://docker-compose.yml#nonexistent",
		Scheme:   "compose",
		Location: "docker-compose.yml",
		Selector: "nonexistent",
	})
	require.Error(t, missingErr)
}

func TestAdapter_ShouldErrorOnConflictingKeysAcrossServicesAndMergeIdenticalOnes(t *testing.T) {
	// Arrange - identical values merge cleanly
	sharedYAML := `
services:
  api:
    environment:
      LOG_LEVEL: info
  worker:
    environment:
      - LOG_LEVEL=info
`
	adapter := compose.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{"shared.yml": []byte(sharedYAML)},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "compose://shared.yml",
		Scheme:   "compose",
		Location: "shared.yml",
	})

	// Assert
	require.NoError(t, err)
	assert.Contains(t, snap.Vars, "LOG_LEVEL")

	// Arrange - conflicting values fail loudly
	conflictYAML := `
services:
  api:
    environment:
      PORT: 8080
  worker:
    environment:
      PORT: 9090
`
	conflictAdapter := compose.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{"conflict.yml": []byte(conflictYAML)},
	})

	// Act
	_, conflictErr := conflictAdapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "compose://conflict.yml",
		Scheme:   "compose",
		Location: "conflict.yml",
	})

	// Assert
	require.Error(t, conflictErr)
	assert.Contains(t, conflictErr.Error(), "conflicting definitions")
	assert.Contains(t, conflictErr.Error(), "PORT")
}

func TestAdapter_ShouldResolveEnvFileWithPrecedenceAndOptionalFiles(t *testing.T) {
	// Arrange
	composeYAML := `
services:
  api:
    env_file:
      - .env.base
      - path: .env.local
        required: false
    environment:
      PORT: 9000
`
	adapter := compose.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{
			"deploy/docker-compose.yml": []byte(composeYAML),
			"deploy/.env.base":          []byte("PORT=8080\nDATABASE_URL=postgres://localhost/app\n"),
		},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "compose://deploy/docker-compose.yml#api",
		Scheme:   "compose",
		Location: "deploy/docker-compose.yml",
		Selector: "api",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 2)
	assert.Contains(t, snap.Vars, "DATABASE_URL")
	assert.Equal(t, "deploy/.env.base", snap.Vars["DATABASE_URL"].SourcePath)

	var gotPort string
	snap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "9000", gotPort)
}

func TestAdapter_ShouldRejectUnsafeOrMissingRequiredEnvFiles(t *testing.T) {
	tests := []struct {
		name        string
		composePath string
		composeYAML string
		wantErr     string
	}{
		{
			name:        "should fail on missing required env_file",
			composePath: "docker-compose.yml",
			composeYAML: "services:\n  api:\n    env_file: .env.missing\n",
			wantErr:     "env_file",
		},
		{
			name:        "should reject path traversal escaping project root",
			composePath: "docker-compose.yml",
			composeYAML: "services:\n  api:\n    env_file: ../../etc/passwd\n",
			wantErr:     "escapes project directory",
		},
		{
			name:        "should reject absolute env_file path",
			composePath: "docker-compose.yml",
			composeYAML: "services:\n  api:\n    env_file: /etc/secrets.env\n",
			wantErr:     "absolute env_file path",
		},
		{
			name:        "should reject Windows drive-relative env_file path",
			composePath: "docker-compose.yml",
			composeYAML: "services:\n  api:\n    env_file: C:secrets.env\n",
			wantErr:     "absolute env_file path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			adapter := compose.NewAdapter(provider.MemoryFileReader{
				Files: map[string][]byte{tt.composePath: []byte(tt.composeYAML)},
			})

			// Act
			_, err := adapter.Fetch(context.Background(), provider.SourceRef{
				Raw:      tt.composePath,
				Scheme:   "compose",
				Location: tt.composePath,
			})

			// Assert
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestAdapter_ShouldResolveYAMLAliasesInsideEnvFileAndEnvSequences(t *testing.T) {
	// Arrange
	composeYAML := `
x-base-env-file: &shared_env_file
  path: .env.shared
  required: true
x-port-entry: &port_entry "PORT=8080"

services:
  api:
    env_file:
      - *shared_env_file
    environment:
      - *port_entry
`
	adapter := compose.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{
			"docker-compose.yml": []byte(composeYAML),
			".env.shared":        []byte("APP_NAME=envlens\n"),
		},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "docker-compose.yml",
		Scheme:   "compose",
		Location: "docker-compose.yml",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 2)
	assert.Contains(t, snap.Vars, "APP_NAME")
	assert.Contains(t, snap.Vars, "PORT")
}
