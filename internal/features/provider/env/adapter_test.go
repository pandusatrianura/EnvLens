package env_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/env"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdapter_ShouldReadAndFilterProcessEnvironmentWithoutLeakingSecrets(t *testing.T) {
	// Arrange
	sampleSecret := "fixture-env-secret-value-123"
	adapter := env.NewAdapter(func() []string {
		return []string{
			"PATH=/usr/bin",
			"APP_PORT=8080",
			"APP_TOKEN=" + sampleSecret,
			"OTHER_VAR=ignored",
		}
	})

	// Act - unfiltered
	fullSnap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:    "env://",
		Scheme: "env",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "env", fullSnap.Adapter)
	require.Len(t, fullSnap.Vars, 4)
	assert.NotContains(t, fullSnap.Vars["APP_TOKEN"].Value.String(), sampleSecret)

	// Act - prefix filter via query parameter
	prefixedSnap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "env://?prefix=APP_",
		Scheme:   "env",
		Location: "process",
		Params:   map[string]string{"prefix": "APP_"},
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, prefixedSnap.Vars, 2)
	assert.Contains(t, prefixedSnap.Vars, "APP_PORT")
	assert.Contains(t, prefixedSnap.Vars, "APP_TOKEN")
	assert.NotContains(t, prefixedSnap.Vars, "PATH")

	// Act - prefix filter via #selector shorthand
	selSnap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "env://#OTHER_",
		Scheme:   "env",
		Selector: "OTHER_",
	})
	require.NoError(t, err)
	require.Len(t, selSnap.Vars, 1)
	assert.Contains(t, selSnap.Vars, "OTHER_VAR")
}

func TestAdapter_ShouldRespectContextCancellationAndRejectInvalidLocation(t *testing.T) {
	// Arrange
	adapter := env.NewAdapter(func() []string { return nil })

	// Act - invalid location
	_, locErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "env://remote",
		Scheme:   "env",
		Location: "remote",
	})
	require.Error(t, locErr)
	assert.True(t, errors.Is(locErr, provider.ErrInvalidSourceRef))

	// Act - cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, ctxErr := adapter.Fetch(ctx, provider.SourceRef{Raw: "env://", Scheme: "env"})
	require.ErrorIs(t, ctxErr, context.Canceled)
}
