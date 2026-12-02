package contract_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecretValue_ShouldRedactRawValueAcrossAllFormattingAndSerialization(t *testing.T) {
	// Arrange
	sampleInput := "fixture-redacted-value-987654"
	secret := contract.NewSecretValue(sampleInput)

	// Act
	asString := secret.String()
	asFmtV := fmt.Sprintf("%v", secret)
	asFmtPlusV := fmt.Sprintf("%+v", secret)
	asFmtSharpV := fmt.Sprintf("%#v", secret)
	jsonBytes, jsonErr := json.Marshal(struct {
		Val contract.SecretValue `json:"val"`
	}{Val: secret})

	var logBuf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logBuf, nil))
	log.Info("inspecting entry", "entryVal", secret)

	// Assert
	require.NoError(t, jsonErr)
	assert.Equal(t, "[REDACTED]", asString)
	assert.NotContains(t, asFmtV, sampleInput)
	assert.NotContains(t, asFmtPlusV, sampleInput)
	assert.NotContains(t, asFmtSharpV, sampleInput)
	assert.NotContains(t, string(jsonBytes), sampleInput)
	assert.Contains(t, string(jsonBytes), "[REDACTED]")
	assert.NotContains(t, logBuf.String(), sampleInput)
	assert.Contains(t, logBuf.String(), "[REDACTED]")
}

func TestSecretValue_ShouldReportEmptyAndDeterministicFingerprint(t *testing.T) {
	// Arrange
	empty := contract.NewSecretValue("")
	a1 := contract.NewSecretValue("postgres://user:pass@localhost:5432/app")
	a2 := contract.NewSecretValue("postgres://user:pass@localhost:5432/app")
	b := contract.NewSecretValue("postgres://user:pass@prod:5432/app")

	// Act
	fpEmpty := empty.Fingerprint()
	fpA1 := a1.Fingerprint()
	fpA2 := a2.Fingerprint()
	fpB := b.Fingerprint()

	// Assert
	assert.True(t, empty.IsEmpty())
	assert.False(t, a1.IsEmpty())
	assert.Empty(t, fpEmpty)
	assert.NotEmpty(t, fpA1)
	assert.Equal(t, fpA1, fpA2)
	assert.NotEqual(t, fpA1, fpB)
	assert.NotContains(t, fpA1, "pass")
}

func TestSecretValue_ShouldValidateViaCallbackWithoutExposingOutside(t *testing.T) {
	// Arrange
	secret := contract.NewSecretValue("8080")
	var observedLen int

	// Act
	err := secret.ValidateWith(func(raw string) error {
		observedLen = len(raw)
		return nil
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, 4, observedLen)
}
