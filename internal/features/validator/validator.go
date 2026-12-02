package validator

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

const (
	ruleMissingRequired  = "ENVLENS001"
	ruleEmptyRequired    = "ENVLENS002"
	ruleDeprecated       = "ENVLENS003"
	ruleTypeMismatch     = "ENVLENS004"
	ruleRegexMismatch    = "ENVLENS005"
	ruleEnumMismatch     = "ENVLENS006"
	ruleUnknownStrictKey = "ENVLENS007"
)

// Validate evaluates a SourceSnapshot against a Contract and returns deterministic
// findings without ever exposing raw variable values.
func Validate(c contract.Contract, s contract.SourceSnapshot) []contract.Finding {
	findings := make([]contract.Finding, 0)

	keys := make([]string, 0, len(c.Vars))
	for k := range c.Vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		rule := c.Vars[key]
		entry, present := s.Vars[key]
		if !present {
			if rule.Required {
				findings = append(findings, contract.Finding{
					RuleID:   ruleMissingRequired,
					Key:      key,
					Severity: contract.SeverityError,
					Message:  "required variable is missing",
					Source:   s.Source,
				})
			}
			continue
		}

		findings = append(findings, validatePresentEntry(key, rule, entry, s.Source)...)
	}

	if c.Strict {
		extraKeys := make([]string, 0)
		for k := range s.Vars {
			if _, declared := c.Vars[k]; !declared {
				extraKeys = append(extraKeys, k)
			}
		}
		sort.Strings(extraKeys)
		for _, key := range extraKeys {
			entry := s.Vars[key]
			findings = append(findings, contract.Finding{
				RuleID:   ruleUnknownStrictKey,
				Key:      key,
				Severity: contract.SeverityError,
				Message:  "variable is not declared in contract (strict mode)",
				Source:   s.Source,
				File:     entry.SourcePath,
				Line:     entry.Line,
			})
		}
	}

	return findings
}

func validatePresentEntry(key string, rule contract.Rule, entry contract.VarEntry, source string) []contract.Finding {
	var findings []contract.Finding

	if rule.Deprecated {
		msg := "variable is deprecated"
		if strings.TrimSpace(rule.DeprecatedMessage) != "" {
			msg += ": " + rule.DeprecatedMessage
		}
		findings = append(findings, contract.Finding{
			RuleID:   ruleDeprecated,
			Key:      key,
			Severity: contract.SeverityWarning,
			Message:  msg,
			Source:   source,
			File:     entry.SourcePath,
			Line:     entry.Line,
		})
	}

	if !entry.HasValue {
		return findings
	}

	if entry.Value.IsEmpty() {
		if rule.Required {
			findings = append(findings, contract.Finding{
				RuleID:   ruleEmptyRequired,
				Key:      key,
				Severity: contract.SeverityError,
				Message:  "required variable is empty",
				Source:   source,
				File:     entry.SourcePath,
				Line:     entry.Line,
			})
		}
		return findings
	}

	entry.Value.Inspect(func(raw string) {
		if errMsg := validateType(rule.Type, raw, rule.Values); errMsg != "" {
			findings = append(findings, contract.Finding{
				RuleID:   ruleTypeMismatch,
				Key:      key,
				Severity: contract.SeverityError,
				Message:  errMsg,
				Source:   source,
				File:     entry.SourcePath,
				Line:     entry.Line,
			})
		}

		if rule.Type != contract.TypeEnum && len(rule.Values) > 0 && !slices.Contains(rule.Values, raw) {
			findings = append(findings, contract.Finding{
				RuleID:   ruleEnumMismatch,
				Key:      key,
				Severity: contract.SeverityError,
				Message:  fmt.Sprintf("value must be one of [%s]", strings.Join(rule.Values, ", ")),
				Source:   source,
				File:     entry.SourcePath,
				Line:     entry.Line,
			})
		}

		if rule.CompiledRegex != nil && !rule.CompiledRegex.MatchString(raw) {
			findings = append(findings, contract.Finding{
				RuleID:   ruleRegexMismatch,
				Key:      key,
				Severity: contract.SeverityError,
				Message:  fmt.Sprintf("value does not match regex %q", rule.Regex),
				Source:   source,
				File:     entry.SourcePath,
				Line:     entry.Line,
			})
		}
	})

	return findings
}

func validateType(varType contract.VarType, raw string, allowedValues []string) string {
	switch varType {
	case "", contract.TypeString:
		return ""
	case contract.TypeInt:
		if _, err := strconv.ParseInt(raw, 10, 64); err != nil {
			return "expected an integer value"
		}
		return ""
	case contract.TypeFloat:
		val, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
			return "expected a finite floating-point number"
		}
		return ""
	case contract.TypeBool:
		if _, err := strconv.ParseBool(raw); err != nil {
			return "expected a boolean value (true/false/1/0)"
		}
		return ""
	case contract.TypeURL:
		u, err := url.ParseRequestURI(raw)
		if err != nil || u.Scheme == "" || (u.Host == "" && u.Path == "") {
			return "expected a valid URL with scheme"
		}
		return ""
	case contract.TypeEnum:
		if !slices.Contains(allowedValues, raw) {
			return fmt.Sprintf("expected one of [%s]", strings.Join(allowedValues, ", "))
		}
		return ""
	default:
		return fmt.Sprintf("unsupported rule type %q", varType)
	}
}
