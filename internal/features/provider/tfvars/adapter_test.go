package tfvars_test

import (
	"context"
	"os"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/tfvars"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdapter_ShouldParseScalarsCommentsAndLineNumbers(t *testing.T) {
	// Arrange
	content := "# Hash comment\n" +
		"// Slash comment\n" +
		"/* Multi-line\n" +
		"   block comment */\n" +
		"PORT = 8080 # inline hash comment\n" +
		"ENABLE_CACHE = true // inline slash comment\n" +
		"RATIO = 0.75 /* inline block */\n" +
		"DATABASE_URL = \"postgres://user:pass@localhost:5432/app?sslmode=disable\"\n" +
		"ESCAPED = \"line1\\n\\\"quoted\\\"\"\n" +
		"EMPTY_VAL = null\n" +
		"TAGS = {\n" +
		"  env = \"prod\"\n" +
		"}\n" +
		"AFTER_BLOCK = \"ok\"\n"

	adapter := tfvars.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{
			"prod.tfvars": []byte(content),
		},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "tfvars://prod.tfvars",
		Scheme:   "tfvars",
		Location: "prod.tfvars",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "tfvars", snap.Adapter)
	require.Len(t, snap.Vars, 8)

	assert.Equal(t, 5, snap.Vars["PORT"].Line)
	assert.True(t, snap.Vars["PORT"].HasValue)
	var gotPort string
	snap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "8080", gotPort)

	assert.Equal(t, 6, snap.Vars["ENABLE_CACHE"].Line)
	assert.Equal(t, 7, snap.Vars["RATIO"].Line)
	assert.Equal(t, 8, snap.Vars["DATABASE_URL"].Line)
	assert.NotContains(t, snap.Vars["DATABASE_URL"].Value.String(), "pass@localhost")

	var gotEscaped string
	snap.Vars["ESCAPED"].Value.Inspect(func(raw string) { gotEscaped = raw })
	assert.Equal(t, "line1\n\"quoted\"", gotEscaped)

	assert.Equal(t, 10, snap.Vars["EMPTY_VAL"].Line)
	assert.False(t, snap.Vars["EMPTY_VAL"].HasValue)

	assert.Equal(t, 11, snap.Vars["TAGS"].Line)
	assert.False(t, snap.Vars["TAGS"].HasValue)

	assert.Equal(t, 14, snap.Vars["AFTER_BLOCK"].Line)
	assert.True(t, snap.Vars["AFTER_BLOCK"].HasValue)
}

func TestAdapter_ShouldReturnErrorsOnMissingFileOrInvalidSyntax(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string][]byte
		path    string
		wantErr error
	}{
		{
			name:    "should fail when file is missing",
			files:   map[string][]byte{},
			path:    "missing.tfvars",
			wantErr: os.ErrNotExist,
		},
		{
			name: "should fail on unclosed block comment",
			files: map[string][]byte{
				"bad.tfvars": []byte("/* unclosed comment\nPORT = 8080\n"),
			},
			path: "bad.tfvars",
		},
		{
			name: "should fail on missing equals sign",
			files: map[string][]byte{
				"bad.tfvars": []byte("PORT 8080\n"),
			},
			path: "bad.tfvars",
		},
		{
			name: "should fail on unterminated string",
			files: map[string][]byte{
				"bad.tfvars": []byte("APP_NAME = \"unterminated\n"),
			},
			path: "bad.tfvars",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			adapter := tfvars.NewAdapter(provider.MemoryFileReader{Files: tt.files})

			// Act
			_, err := adapter.Fetch(context.Background(), provider.SourceRef{
				Raw:      tt.path,
				Scheme:   "tfvars",
				Location: tt.path,
			})

			// Assert
			require.Error(t, err)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}
