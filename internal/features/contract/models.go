package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"regexp"
)

const redactedValue = "[REDACTED]"

// VarType defines the expected data type of an environment variable.
type VarType string

const (
	TypeString VarType = "string"
	TypeInt    VarType = "int"
	TypeFloat  VarType = "float"
	TypeBool   VarType = "bool"
	TypeURL    VarType = "url"
	TypeEnum   VarType = "enum"
)

// Severity represents the impact level of a validation or drift finding.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// SecretValue wraps a raw configuration value and guarantees it is never
// emitted in plaintext via fmt, JSON, text marshaling, or slog.
type SecretValue struct {
	raw string
}

// NewSecretValue wraps a raw configuration string in a redacted container.
func NewSecretValue(raw string) SecretValue {
	return SecretValue{raw: raw}
}

// String implements fmt.Stringer and always returns [REDACTED].
func (s SecretValue) String() string {
	return redactedValue
}

// GoString implements fmt.GoStringer to prevent %#v from exposing raw secrets.
func (s SecretValue) GoString() string {
	return "SecretValue(" + redactedValue + ")"
}

// MarshalJSON implements json.Marshaler and always serializes as "[REDACTED]".
func (s SecretValue) MarshalJSON() ([]byte, error) {
	return json.Marshal(redactedValue)
}

// MarshalText implements encoding.TextMarshaler and always returns [REDACTED].
func (s SecretValue) MarshalText() ([]byte, error) {
	return []byte(redactedValue), nil
}

// LogValue implements slog.LogValuer so structured logs never leak secret values.
func (s SecretValue) LogValue() slog.Value {
	return slog.StringValue(redactedValue)
}

// IsEmpty reports whether the underlying value is empty.
func (s SecretValue) IsEmpty() bool {
	return s.raw == ""
}

// Fingerprint returns a deterministic SHA-256 hex digest for drift comparisons
// without exposing the underlying value. Empty values return an empty string.
func (s SecretValue) Fingerprint() string {
	if s.raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s.raw))
	return hex.EncodeToString(sum[:])
}

// ValidateWith executes fn with the underlying raw value without returning it.
func (s SecretValue) ValidateWith(fn func(raw string) error) error {
	if fn == nil {
		return nil
	}
	return fn(s.raw)
}

// Inspect executes fn with the underlying raw value without returning it.
func (s SecretValue) Inspect(fn func(raw string)) {
	if fn != nil {
		fn(s.raw)
	}
}

// DiffConfig configures optional cross-source diff key exclusions.
type DiffConfig struct {
	Ignore         []string            `yaml:"ignore,omitempty"`
	IgnoreBySource map[string][]string `yaml:"ignore_by_source,omitempty"`
}

// Contract defines the schema rules for environment variables in a project.
type Contract struct {
	Version int             `yaml:"version"`
	Strict  bool            `yaml:"strict"`
	Sources []string        `yaml:"sources"`
	Diff    *DiffConfig     `yaml:"diff,omitempty"`
	Vars    map[string]Rule `yaml:"vars"`
}

// Rule specifies validation constraints for a single environment variable key.
type Rule struct {
	Type              VarType        `yaml:"type"`
	Required          bool           `yaml:"required"`
	Regex             string         `yaml:"regex"`
	Values            []string       `yaml:"values"`
	Deprecated        bool           `yaml:"deprecated"`
	DeprecatedMessage string         `yaml:"deprecated_message"`
	Description       string         `yaml:"description"`
	CompiledRegex     *regexp.Regexp `yaml:"-"`
}

// VarEntry captures a discovered environment variable key and its redacted value.
type VarEntry struct {
	Key        string
	Value      SecretValue
	HasValue   bool
	SourcePath string
	Line       int
	Metadata   map[string]string
}

// SourceSnapshot holds all variables fetched from a single configuration source.
type SourceSnapshot struct {
	Source  string
	Adapter string
	Vars    map[string]VarEntry
}

// Finding describes a schema validation or drift issue without leaking raw values.
type Finding struct {
	RuleID   string   `json:"ruleId"`
	Key      string   `json:"key"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Source   string   `json:"source,omitempty"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
}
