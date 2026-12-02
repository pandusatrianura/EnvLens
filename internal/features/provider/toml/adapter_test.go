package toml_test

import (
	"context"
	"os"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/toml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdapter_ShouldExtractDefaultSectionsAndFlatScalars(t *testing.T) {
	// Arrange - wrangler/fly style [vars] & [env] sections
	wranglerTOML := `
name = "my-worker"
compatibility_date = "2026-01-01"

[vars]
PORT = 8787
APP_ENV = "production"
ENABLE_METRICS = true

[secrets]
API_TOKEN = "fixture-toml-redacted-value"
`
	flatTOML := `
PORT = 8080
DEBUG = false
DATABASE_URL = "postgres://localhost:5432/app"
`
	adapter := toml.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{
			"wrangler.toml": []byte(wranglerTOML),
			"flat.toml":     []byte(flatTOML),
		},
	})

	// Act
	wranglerSnap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "wrangler.toml",
		Scheme:   "toml",
		Location: "wrangler.toml",
	})
	flatSnap, flatErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "toml://flat.toml",
		Scheme:   "toml",
		Location: "flat.toml",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "toml", wranglerSnap.Adapter)
	require.Len(t, wranglerSnap.Vars, 4)
	assert.True(t, wranglerSnap.Vars["PORT"].HasValue)
	assert.True(t, wranglerSnap.Vars["ENABLE_METRICS"].HasValue)
	assert.NotContains(t, wranglerSnap.Vars["API_TOKEN"].Value.String(), "fixture-toml-redacted-value")

	var gotPort string
	wranglerSnap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "8787", gotPort)

	require.NoError(t, flatErr)
	require.Len(t, flatSnap.Vars, 3)
	assert.Contains(t, flatSnap.Vars, "DATABASE_URL")
}

func TestAdapter_ShouldSupportDotPathSelectorAndHandleErrors(t *testing.T) {
	// Arrange
	pyprojectTOML := `
[project]
name = "envlens-demo"

[tool.envlens.vars]
PORT = 8000
LOG_LEVEL = "debug"
`
	adapter := toml.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{
			"pyproject.toml": []byte(pyprojectTOML),
			"broken.toml":    []byte("PORT = [unclosed\n"),
		},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "toml://pyproject.toml#tool.envlens.vars",
		Scheme:   "toml",
		Location: "pyproject.toml",
		Selector: "tool.envlens.vars",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, snap.Vars, 2)
	assert.Contains(t, snap.Vars, "PORT")
	assert.Contains(t, snap.Vars, "LOG_LEVEL")
	assert.Equal(t, "tool.envlens.vars", snap.Vars["PORT"].Metadata["section"])

	// Missing selector
	_, selErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "toml://pyproject.toml#tool.missing",
		Scheme:   "toml",
		Location: "pyproject.toml",
		Selector: "tool.missing",
	})
	require.Error(t, selErr)
	assert.Contains(t, selErr.Error(), "not found")

	// Missing file
	_, fileErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "toml://missing.toml",
		Scheme:   "toml",
		Location: "missing.toml",
	})
	require.ErrorIs(t, fileErr, os.ErrNotExist)

	// Malformed TOML
	_, parseErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "toml://broken.toml",
		Scheme:   "toml",
		Location: "broken.toml",
	})
	require.Error(t, parseErr)
}
