package validator_test

import (
	"regexp"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/validator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidate_ShouldPassWhenAllRulesSatisfied(t *testing.T) {
	// Arrange
	c := contract.Contract{
		Version: 1,
		Strict:  true,
		Vars: map[string]contract.Rule{
			"PORT":         {Type: contract.TypeInt, Required: true},
			"RATE":         {Type: contract.TypeFloat, Required: true},
			"DEBUG":        {Type: contract.TypeBool, Required: true},
			"APP_ENV":      {Type: contract.TypeEnum, Required: true, Values: []string{"dev", "prod"}},
			"DATABASE_URL": {Type: contract.TypeURL, Required: true, CompiledRegex: regexp.MustCompile(`^postgres://`)},
			"REMOTE_KEY":   {Type: contract.TypeString, Required: true},
		},
	}
	snap := contract.SourceSnapshot{
		Source:  ".env",
		Adapter: "dotenv",
		Vars: map[string]contract.VarEntry{
			"PORT":         {Key: "PORT", Value: contract.NewSecretValue("8080"), HasValue: true, SourcePath: ".env", Line: 1},
			"RATE":         {Key: "RATE", Value: contract.NewSecretValue("0.75"), HasValue: true, SourcePath: ".env", Line: 2},
			"DEBUG":        {Key: "DEBUG", Value: contract.NewSecretValue("true"), HasValue: true, SourcePath: ".env", Line: 3},
			"APP_ENV":      {Key: "APP_ENV", Value: contract.NewSecretValue("prod"), HasValue: true, SourcePath: ".env", Line: 4},
			"DATABASE_URL": {Key: "DATABASE_URL", Value: contract.NewSecretValue("postgres://localhost/db"), HasValue: true, SourcePath: ".env", Line: 5},
			"REMOTE_KEY":   {Key: "REMOTE_KEY", HasValue: false, SourcePath: "org/app"}, // Secret existence only
		},
	}

	// Act
	findings := validator.Validate(c, snap)

	// Assert
	assert.Empty(t, findings)
}

func TestValidate_ShouldDetectViolationsWithoutLeakingSecretValues(t *testing.T) {
	// Arrange
	secretAttempt := "invalid-secret-value-xyz999"
	c := contract.Contract{
		Version: 1,
		Strict:  true,
		Vars: map[string]contract.Rule{
			"REQUIRED_MISSING": {Type: contract.TypeString, Required: true},
			"REQUIRED_EMPTY":   {Type: contract.TypeString, Required: true},
			"PORT":             {Type: contract.TypeInt, Required: true},
			"APP_ENV":          {Type: contract.TypeEnum, Values: []string{"dev", "prod"}},
			"API_TOKEN":        {Type: contract.TypeString, CompiledRegex: regexp.MustCompile(`^tok_`)},
			"OLD_KEY":          {Type: contract.TypeString, Deprecated: true, DeprecatedMessage: "use NEW_KEY"},
		},
	}
	snap := contract.SourceSnapshot{
		Source:  ".env",
		Adapter: "dotenv",
		Vars: map[string]contract.VarEntry{
			"REQUIRED_EMPTY": {Key: "REQUIRED_EMPTY", Value: contract.NewSecretValue(""), HasValue: true, SourcePath: ".env", Line: 1},
			"PORT":           {Key: "PORT", Value: contract.NewSecretValue("not-an-int"), HasValue: true, SourcePath: ".env", Line: 2},
			"APP_ENV":        {Key: "APP_ENV", Value: contract.NewSecretValue("qa"), HasValue: true, SourcePath: ".env", Line: 3},
			"API_TOKEN":      {Key: "API_TOKEN", Value: contract.NewSecretValue(secretAttempt), HasValue: true, SourcePath: ".env", Line: 4},
			"OLD_KEY":        {Key: "OLD_KEY", Value: contract.NewSecretValue("1"), HasValue: true, SourcePath: ".env", Line: 5},
			"EXTRA_UNKNOWN":  {Key: "EXTRA_UNKNOWN", Value: contract.NewSecretValue("foo"), HasValue: true, SourcePath: ".env", Line: 6},
		},
	}

	// Act
	findings := validator.Validate(c, snap)

	// Assert
	require.Len(t, findings, 7)

	byKey := make(map[string]contract.Finding)
	for _, f := range findings {
		byKey[f.Key] = f
		assert.NotContains(t, f.Message, secretAttempt)
		assert.NotContains(t, f.Message, "not-an-int")
	}

	assert.Equal(t, contract.SeverityError, byKey["REQUIRED_MISSING"].Severity)
	assert.Equal(t, contract.SeverityError, byKey["REQUIRED_EMPTY"].Severity)
	assert.Equal(t, contract.SeverityError, byKey["PORT"].Severity)
	assert.Equal(t, 2, byKey["PORT"].Line)
	assert.Equal(t, contract.SeverityError, byKey["APP_ENV"].Severity)
	assert.Equal(t, contract.SeverityError, byKey["API_TOKEN"].Severity)
	assert.Equal(t, contract.SeverityWarning, byKey["OLD_KEY"].Severity)
	assert.Contains(t, byKey["OLD_KEY"].Message, "use NEW_KEY")
	assert.Equal(t, contract.SeverityError, byKey["EXTRA_UNKNOWN"].Severity)
}
