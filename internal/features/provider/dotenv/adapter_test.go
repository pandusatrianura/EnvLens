package dotenv_test

import (
	"context"
	"os"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/dotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdapter_ShouldParseDotenvEntriesWithLineNumbersAndQuotes(t *testing.T) {
	// Arrange
	content := "# Database config\r\n" +
		"export PORT=8080 # inline comment\r\n" +
		"APP_NAME=\"Env Lens #1\"\r\n" +
		"SINGLE='literal\\nvalue'\r\n" +
		"EMPTY=\r\n" +
		"DATABASE_URL=postgres://user:secret@localhost:5432/app\r\n"

	reader := provider.MemoryFileReader{
		Files: map[string][]byte{
			".env": []byte(content),
		},
	}
	adapter := dotenv.NewAdapter(reader)

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      ".env",
		Scheme:   "dotenv",
		Location: ".env",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "dotenv", snap.Adapter)
	require.Len(t, snap.Vars, 5)

	port := snap.Vars["PORT"]
	assert.Equal(t, 2, port.Line)
	assert.Equal(t, ".env", port.SourcePath)
	assert.True(t, port.HasValue)
	require.NoError(t, port.Value.ValidateWith(func(raw string) error {
		assert.Equal(t, "8080", raw)
		return nil
	}))

	appName := snap.Vars["APP_NAME"]
	assert.Equal(t, 3, appName.Line)
	require.NoError(t, appName.Value.ValidateWith(func(raw string) error {
		assert.Equal(t, "Env Lens #1", raw)
		return nil
	}))

	single := snap.Vars["SINGLE"]
	require.NoError(t, single.Value.ValidateWith(func(raw string) error {
		assert.Equal(t, `literal\nvalue`, raw)
		return nil
	}))

	empty := snap.Vars["EMPTY"]
	assert.True(t, empty.HasValue)
	assert.True(t, empty.Value.IsEmpty())
}

func TestAdapter_ShouldReturnErrorWhenFileMissingOrMalformed(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string][]byte
		path    string
		wantErr error
	}{
		{
			name:    "should fail when file does not exist",
			files:   map[string][]byte{},
			path:    ".env.missing",
			wantErr: os.ErrNotExist,
		},
		{
			name: "should fail on line missing equals sign",
			files: map[string][]byte{
				".env": []byte("BROKEN_LINE_WITHOUT_EQUALS\n"),
			},
			path: ".env",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			adapter := dotenv.NewAdapter(provider.MemoryFileReader{Files: tt.files})

			// Act
			_, err := adapter.Fetch(context.Background(), provider.SourceRef{
				Raw:      tt.path,
				Scheme:   "dotenv",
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
