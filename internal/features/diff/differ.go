package diff

import (
	"fmt"
	"sort"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

const (
	ruleMissingInRight = "ENVLENS101"
	ruleMissingInLeft  = "ENVLENS102"
	ruleValueChanged   = "ENVLENS103"
)

// Kind classifies a cross-source configuration drift.
type Kind string

const (
	KindMissingInRight Kind = "missing_in_right"
	KindMissingInLeft  Kind = "missing_in_left"
	KindValueChanged   Kind = "value_changed"
)

// DriftItem represents a single key difference between two SourceSnapshots.
type DriftItem struct {
	Key       string            `json:"key"`
	Kind      Kind              `json:"kind"`
	Severity  contract.Severity `json:"severity"`
	Message   string            `json:"message"`
	LeftFile  string            `json:"leftFile,omitempty"`
	LeftLine  int               `json:"leftLine,omitempty"`
	RightFile string            `json:"rightFile,omitempty"`
	RightLine int               `json:"rightLine,omitempty"`
}

// Result contains all detected drift items between Left and Right sources.
type Result struct {
	LeftSource  string      `json:"leftSource"`
	RightSource string      `json:"rightSource"`
	Items       []DriftItem `json:"items"`
}

// Option customizes cross-source drift detection.
type Option func(*config)

type config struct {
	keysOnly     bool
	strictValues bool
	ignoreKeys   map[string]struct{}
}

// WithKeysOnly disables value fingerprint comparison and reports only missing keys.
func WithKeysOnly(enabled bool) Option {
	return func(c *config) {
		c.keysOnly = enabled
	}
}

// WithStrictValues promotes value drift findings from warning to error severity.
func WithStrictValues(enabled bool) Option {
	return func(c *config) {
		c.strictValues = enabled
	}
}

// WithIgnoreKeys excludes the given variable keys from drift detection.
func WithIgnoreKeys(keys []string) Option {
	return func(c *config) {
		if len(keys) == 0 {
			return
		}
		if c.ignoreKeys == nil {
			c.ignoreKeys = make(map[string]struct{}, len(keys))
		}
		for _, k := range keys {
			trimmed := strings.TrimSpace(k)
			if trimmed != "" {
				c.ignoreKeys[trimmed] = struct{}{}
			}
		}
	}
}

// Compare diffs two SourceSnapshots deterministically without exposing raw secret values.
func Compare(left, right contract.SourceSnapshot, opts ...Option) Result {
	cfg := config{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	keySet := make(map[string]struct{}, len(left.Vars)+len(right.Vars))
	for k := range left.Vars {
		if _, ignored := cfg.ignoreKeys[k]; !ignored {
			keySet[k] = struct{}{}
		}
	}
	for k := range right.Vars {
		if _, ignored := cfg.ignoreKeys[k]; !ignored {
			keySet[k] = struct{}{}
		}
	}

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	items := make([]DriftItem, 0)
	for _, key := range keys {
		lEntry, inLeft := left.Vars[key]
		rEntry, inRight := right.Vars[key]

		switch {
		case inLeft && !inRight:
			items = append(items, DriftItem{
				Key:      key,
				Kind:     KindMissingInRight,
				Severity: contract.SeverityError,
				Message:  fmt.Sprintf("key exists in %s but is missing in %s", left.Source, right.Source),
				LeftFile: lEntry.SourcePath,
				LeftLine: lEntry.Line,
			})
		case !inLeft && inRight:
			items = append(items, DriftItem{
				Key:       key,
				Kind:      KindMissingInLeft,
				Severity:  contract.SeverityError,
				Message:   fmt.Sprintf("key exists in %s but is missing in %s", right.Source, left.Source),
				RightFile: rEntry.SourcePath,
				RightLine: rEntry.Line,
			})
		case !cfg.keysOnly && lEntry.HasValue && rEntry.HasValue:
			if lEntry.Value.Fingerprint() != rEntry.Value.Fingerprint() {
				sev := contract.SeverityWarning
				if cfg.strictValues {
					sev = contract.SeverityError
				}
				items = append(items, DriftItem{
					Key:       key,
					Kind:      KindValueChanged,
					Severity:  sev,
					Message:   fmt.Sprintf("value differs between %s and %s (redacted)", left.Source, right.Source),
					LeftFile:  lEntry.SourcePath,
					LeftLine:  lEntry.Line,
					RightFile: rEntry.SourcePath,
					RightLine: rEntry.Line,
				})
			}
		}
	}

	return Result{
		LeftSource:  left.Source,
		RightSource: right.Source,
		Items:       items,
	}
}

// ToFindings converts drift items into contract.Finding records for uniform reporting.
func (r Result) ToFindings() []contract.Finding {
	findings := make([]contract.Finding, 0, len(r.Items))
	for _, item := range r.Items {
		ruleID := ruleValueChanged
		file := item.LeftFile
		line := item.LeftLine
		source := r.LeftSource

		switch item.Kind {
		case KindMissingInRight:
			ruleID = ruleMissingInRight
		case KindMissingInLeft:
			ruleID = ruleMissingInLeft
			file = item.RightFile
			line = item.RightLine
			source = r.RightSource
		}

		findings = append(findings, contract.Finding{
			RuleID:   ruleID,
			Key:      item.Key,
			Severity: item.Severity,
			Message:  item.Message,
			Source:   source,
			File:     file,
			Line:     line,
		})
	}
	return findings
}
