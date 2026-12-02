package logger

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Format selects the structured log encoding.
type Format string

const (
	// FormatText emits human-readable key-value log lines.
	FormatText Format = "text"
	// FormatJSON emits newline-delimited JSON log records.
	FormatJSON Format = "json"

	redactedPlaceholder = "[REDACTED]"
)

// New builds a structured slog.Logger writing to w (defaults to os.Stderr)
// with automatic redaction of sensitive attribute keys.
func New(w io.Writer, level slog.Level, format Format) *slog.Logger {
	if w == nil {
		w = os.Stderr
	}

	opts := &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: redactSensitiveAttr,
	}

	var handler slog.Handler
	if format == FormatJSON {
		handler = slog.NewJSONHandler(w, opts)
	} else {
		handler = slog.NewTextHandler(w, opts)
	}

	return slog.New(handler)
}

// ParseLevel converts a string log level into slog.Level.
// Empty input defaults to slog.LevelWarn for clean CLI output.
func ParseLevel(raw string) (slog.Level, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "":
		return slog.LevelWarn, nil
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelWarn, fmt.Errorf("invalid log level %q: expected debug, info, warn, or error", raw)
	}
}

// NewCorrelationID returns a random 128-bit hex correlation identifier for tracing operations.
func NewCorrelationID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(buf[:])
}

func redactSensitiveAttr(_ []string, a slog.Attr) slog.Attr {
	if isSensitiveKey(a.Key) {
		return slog.String(a.Key, redactedPlaceholder)
	}
	return a
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "value" || lower == "raw_value" || lower == "rawvalue" {
		return true
	}

	sensitiveSubstrings := []string{
		"secret",
		"token",
		"password",
		"passwd",
		"credential",
		"authorization",
		"api_key",
		"apikey",
		"private_key",
	}
	for _, sub := range sensitiveSubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}
