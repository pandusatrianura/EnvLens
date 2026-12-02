package logger_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/pandusatrianura/envlens/internal/platform/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_ShouldWriteJSONToProvidedWriterWhenConfigured(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	log := logger.New(&buf, slog.LevelInfo, logger.FormatJSON)

	// Act
	log.Info("operation started", "correlationId", "corr-123", "operation", "check")

	// Assert
	var payload map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &payload))
	assert.Equal(t, "operation started", payload["msg"])
	assert.Equal(t, "corr-123", payload["correlationId"])
	assert.Equal(t, "check", payload["operation"])
}

func TestNew_ShouldRedactSensitiveKeysWhenLogged(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{name: "should redact token key", key: "token"},
		{name: "should redact api_token key", key: "api_token"},
		{name: "should redact secret key", key: "secret"},
		{name: "should redact password key", key: "password"},
		{name: "should redact authorization key", key: "authorization"},
		{name: "should redact value key", key: "value"},
		{name: "should redact raw_value key", key: "raw_value"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var buf bytes.Buffer
			log := logger.New(&buf, slog.LevelInfo, logger.FormatJSON)
			sensitive := "super-secret-credential-value"

			// Act
			log.Info("checking config", tt.key, sensitive, "safeKey", "PORT")

			// Assert
			output := buf.String()
			assert.NotContains(t, output, sensitive)
			assert.Contains(t, output, "[REDACTED]")
			assert.Contains(t, output, "PORT")
		})
	}
}

func TestNew_ShouldFilterLowerLevelLogsWhenLevelIsWarn(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	log := logger.New(&buf, slog.LevelWarn, logger.FormatText)

	// Act
	log.Info("ignored info message")
	log.Warn("important warning", "operation", "diff")

	// Assert
	output := buf.String()
	assert.NotContains(t, output, "ignored info message")
	assert.Contains(t, output, "important warning")
}

func TestParseLevel_ShouldReturnExpectedLevelOrError(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    slog.Level
		wantErr bool
	}{
		{name: "should parse debug", input: "debug", want: slog.LevelDebug},
		{name: "should parse info", input: "INFO", want: slog.LevelInfo},
		{name: "should parse warn", input: "warn", want: slog.LevelWarn},
		{name: "should parse error", input: "error", want: slog.LevelError},
		{name: "should default empty to warn", input: "", want: slog.LevelWarn},
		{name: "should reject unknown level", input: "verbose", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange & Act
			got, err := logger.ParseLevel(tt.input)

			// Assert
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
