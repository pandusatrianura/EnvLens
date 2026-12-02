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
