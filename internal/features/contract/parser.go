package contract

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const maxContractSizeBytes = 2 << 20 // 2 MiB safety limit for schema files

// Parse reads and validates an envlens.yaml contract from r.
func Parse(r io.Reader) (Contract, error) {
	if r == nil {
		return Contract{}, &ParseError{Message: "contract reader is nil", Err: ErrInvalidContract}
	}

	limited := io.LimitReader(r, maxContractSizeBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return Contract{}, fmt.Errorf("reading contract: %w", err)
	}
	if len(data) > maxContractSizeBytes {
		return Contract{}, &ParseError{Message: "contract exceeds maximum allowed size", Err: ErrInvalidContract}
	}

	return ParseBytes(data)
}

// ParseBytes parses and validates raw YAML bytes into a Contract.
func ParseBytes(data []byte) (Contract, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return Contract{}, &ParseError{Message: "contract file is empty", Err: ErrInvalidContract}
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	var c Contract
	if err := dec.Decode(&c); err != nil {
		if errors.Is(err, io.EOF) {
			return Contract{}, &ParseError{Message: "contract file is empty", Err: ErrInvalidContract}
		}
		return Contract{}, &ParseError{
			Message: fmt.Sprintf("invalid YAML syntax: %v", err),
			Err:     fmt.Errorf("%w: %w", ErrInvalidContract, err),
		}
	}

	if err := normalizeAndValidate(&c); err != nil {
		return Contract{}, err
	}

	return c, nil
}

func normalizeAndValidate(c *Contract) error {
	if c.Version == 0 {
		c.Version = 1
	}
	if c.Version != 1 {
		return &ParseError{
			Field:   "version",
			Message: fmt.Sprintf("unsupported version %d (expected 1)", c.Version),
			Err:     ErrInvalidContract,
		}
	}

	if c.Vars == nil {
		c.Vars = make(map[string]Rule)
	}

	for i, src := range c.Sources {
		trimmed := strings.TrimSpace(src)
		if trimmed == "" {
			return &ParseError{
				Field:   "sources",
				Message: "source entry cannot be empty",
				Err:     ErrInvalidContract,
			}
		}
		c.Sources[i] = trimmed
	}

	if err := validateDiffConfig(c.Diff); err != nil {
		return err
	}

	for key, rule := range c.Vars {
		if strings.TrimSpace(key) == "" {
			return &ParseError{
				Field:   "vars",
				Message: "variable key cannot be empty",
				Err:     ErrInvalidContract,
			}
		}

		normalized, err := validateRule(key, rule)
		if err != nil {
			return err
		}
		c.Vars[key] = normalized
	}

	return nil
}

func validateDiffConfig(cfg *DiffConfig) error {
	if cfg == nil {
		return nil
	}

	for i, key := range cfg.Ignore {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			return &ParseError{
				Field:   "diff.ignore",
				Message: "ignore key cannot be empty",
				Err:     ErrInvalidContract,
			}
		}
		cfg.Ignore[i] = trimmed
	}

	for src, keys := range cfg.IgnoreBySource {
		if strings.TrimSpace(src) == "" {
			return &ParseError{
				Field:   "diff.ignore_by_source",
				Message: "source name cannot be empty",
				Err:     ErrInvalidContract,
			}
		}
		for i, key := range keys {
			trimmed := strings.TrimSpace(key)
			if trimmed == "" {
				return &ParseError{
					Field:   "diff.ignore_by_source." + src,
					Message: "ignore key cannot be empty",
					Err:     ErrInvalidContract,
				}
			}
			keys[i] = trimmed
		}
	}

	return nil
}

func validateRule(key string, rule Rule) (Rule, error) {
	if rule.Type == "" {
		rule.Type = TypeString
	}

	if !isSupportedType(rule.Type) {
		return Rule{}, &ParseError{
			Field:   "vars." + key + ".type",
			Message: fmt.Sprintf("unsupported type %q", rule.Type),
			Err:     ErrUnsupportedType,
		}
	}

	if rule.Type == TypeEnum && len(rule.Values) == 0 {
		return Rule{}, &ParseError{
			Field:   "vars." + key + ".values",
			Message: "enum type requires at least one allowed value",
			Err:     ErrInvalidContract,
		}
	}

	if rule.Regex != "" {
		compiled, err := regexp.Compile(rule.Regex)
		if err != nil {
			return Rule{}, &ParseError{
				Field:   "vars." + key + ".regex",
				Message: fmt.Sprintf("invalid regular expression: %v", err),
				Err:     ErrInvalidContract,
			}
		}
		rule.CompiledRegex = compiled
	}

	return rule, nil
}

func isSupportedType(t VarType) bool {
	switch t {
	case TypeString, TypeInt, TypeFloat, TypeBool, TypeURL, TypeEnum:
		return true
	default:
		return false
	}
}
