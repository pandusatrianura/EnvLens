package onepassword_test

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/onepassword"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockRunner struct {
	runFn func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (m mockRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return m.runFn(ctx, name, args...)
}

func TestAdapter_ShouldFetchItemFieldsAndSkipNotesAndEmptyLabels(t *testing.T) {
	// Arrange
	sampleDSN := "postgres://db.example.internal:5432/app"
	payload := fmt.Sprintf(`{
		"fields": [
			{"label": "PORT", "value": "8080", "purpose": "STRING"},
			{"label": "DATABASE_URL", "value": %q, "purpose": "CONCEALED"},
			{"label": "notesPlain", "value": "do not include notes", "purpose": "NOTES"},
			{"label": "   ", "value": "ignored", "purpose": "STRING"}
		]
	}`, sampleDSN)

	var gotName string
	var gotArgs []string
	adapter := onepassword.NewAdapter(onepassword.WithCommandRunner(mockRunner{
		runFn: func(_ context.Context, name string, args ...string) ([]byte, error) {
			gotName = name
			gotArgs = args
			return []byte(payload), nil
		},
	}))

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "op://Production/Backend-Env",
		Scheme:   "op",
		Location: "Production/Backend-Env",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "op", snap.Adapter)
	assert.Equal(t, "op", gotName)
	assert.Equal(t, []string{"item", "get", "Backend-Env", "--vault", "Production", "--format", "json"}, gotArgs)
	require.Len(t, snap.Vars, 2)
	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.Equal(t, "Production", snap.Vars["PORT"].Metadata["vault"])
	assert.Equal(t, "Backend-Env", snap.Vars["PORT"].Metadata["item"])
	assert.NotContains(t, snap.Vars["DATABASE_URL"].Value.String(), "db.example.internal")
	assert.NotContains(t, snap.Vars, "notesPlain")

	var gotPort string
	snap.Vars["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "8080", gotPort)
}

func TestAdapter_ShouldFailClosedOnInvalidRefsCLIErrorsAndMalformedOutput(t *testing.T) {
	cases := []struct {
		name       string
		ref        provider.SourceRef
		runFn      func(ctx context.Context, name string, args ...string) ([]byte, error)
		wantSubstr string
	}{
		{
			name:       "should reject malformed ref without vault/item",
			ref:        provider.SourceRef{Raw: "op://Production", Scheme: "op", Location: "Production"},
			wantSubstr: "vault/item",
		},
		{
			name:       "should reject vault starting with dash to block flag injection",
			ref:        provider.SourceRef{Raw: "op://--vault-evil/item", Scheme: "op", Location: "--vault-evil/item"},
			wantSubstr: "cannot start with '-'",
		},
		{
			name:       "should reject item starting with dash to block flag injection",
			ref:        provider.SourceRef{Raw: "op://Production/--all", Scheme: "op", Location: "Production/--all"},
			wantSubstr: "cannot start with '-'",
		},
		{
			name: "should report clear error when op binary is missing",
			ref:  provider.SourceRef{Raw: "op://Production/Backend", Scheme: "op", Location: "Production/Backend"},
			runFn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, exec.ErrNotFound
			},
			wantSubstr: "not found in PATH",
		},
		{
			name: "should propagate runner error without leaking secrets",
			ref:  provider.SourceRef{Raw: "op://Production/Backend", Scheme: "op", Location: "Production/Backend"},
			runFn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, errors.New("1Password CLI exited with code 1")
			},
			wantSubstr: "exited with code 1",
		},
		{
			name: "should fail on malformed JSON payload",
			ref:  provider.SourceRef{Raw: "op://Production/Backend", Scheme: "op", Location: "Production/Backend"},
			runFn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return []byte("{bad-json"), nil
			},
			wantSubstr: "decoding 1Password JSON",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			runner := mockRunner{
				runFn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
					t.Fatal("command runner should not be called on invalid ref")
					return nil, nil
				},
			}
			if tc.runFn != nil {
				runner.runFn = tc.runFn
			}
			adapter := onepassword.NewAdapter(onepassword.WithCommandRunner(runner))

			// Act
			_, err := adapter.Fetch(context.Background(), tc.ref)

			// Assert
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantSubstr)
		})
	}
}

func TestAdapter_ShouldPropagateCancelledContext(t *testing.T) {
	// Arrange
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	adapter := onepassword.NewAdapter(onepassword.WithCommandRunner(mockRunner{
		runFn: func(runCtx context.Context, _ string, _ ...string) ([]byte, error) {
			return nil, runCtx.Err()
		},
	}))

	// Act
	_, err := adapter.Fetch(ctx, provider.SourceRef{
		Raw:      "op://Production/Backend",
		Scheme:   "op",
		Location: "Production/Backend",
	})

	// Assert
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}
