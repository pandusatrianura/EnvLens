package diff_test

import (
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/diff"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompare_ShouldDetectMissingKeysAndValueDriftWithoutExposingSecrets(t *testing.T) {
	// Arrange
	leftSecret := "super-secret-left-db-pass"
	rightSecret := "super-secret-right-db-pass"

	left := contract.SourceSnapshot{
		Source:  ".env.example",
		Adapter: "dotenv",
		Vars: map[string]contract.VarEntry{
			"SHARED_SAME": {Key: "SHARED_SAME", Value: contract.NewSecretValue("8080"), HasValue: true, SourcePath: ".env.example", Line: 1},
			"DB_PASS":     {Key: "DB_PASS", Value: contract.NewSecretValue(leftSecret), HasValue: true, SourcePath: ".env.example", Line: 2},
			"ONLY_LEFT":   {Key: "ONLY_LEFT", Value: contract.NewSecretValue("abc"), HasValue: true, SourcePath: ".env.example", Line: 3},
			"SECRET_KEY":  {Key: "SECRET_KEY", HasValue: false, SourcePath: ".env.example", Line: 4},
		},
	}
	right := contract.SourceSnapshot{
		Source:  "docker-compose.yml",
		Adapter: "compose",
		Vars: map[string]contract.VarEntry{
			"SHARED_SAME": {Key: "SHARED_SAME", Value: contract.NewSecretValue("8080"), HasValue: true, SourcePath: "docker-compose.yml", Line: 10},
			"DB_PASS":     {Key: "DB_PASS", Value: contract.NewSecretValue(rightSecret), HasValue: true, SourcePath: "docker-compose.yml", Line: 11},
			"ONLY_RIGHT":  {Key: "ONLY_RIGHT", Value: contract.NewSecretValue("xyz"), HasValue: true, SourcePath: "docker-compose.yml", Line: 12},
			"SECRET_KEY":  {Key: "SECRET_KEY", HasValue: false, SourcePath: "docker-compose.yml", Line: 13},
		},
	}

	// Act
	res := diff.Compare(left, right)
	findings := res.ToFindings()

	// Assert
	require.Len(t, res.Items, 3)
	require.Len(t, findings, 3)

	byKey := make(map[string]diff.DriftItem)
	for _, item := range res.Items {
		byKey[item.Key] = item
		assert.NotContains(t, item.Message, leftSecret)
		assert.NotContains(t, item.Message, rightSecret)
	}

	assert.Equal(t, diff.KindValueChanged, byKey["DB_PASS"].Kind)
	assert.Equal(t, diff.KindMissingInRight, byKey["ONLY_LEFT"].Kind)
	assert.Equal(t, diff.KindMissingInLeft, byKey["ONLY_RIGHT"].Kind)
	assert.NotContains(t, byKey, "SHARED_SAME")
	assert.NotContains(t, byKey, "SECRET_KEY")
}

func TestCompare_ShouldRespectKeysOnlyAndStrictValuesOptions(t *testing.T) {
	// Arrange
	left := contract.SourceSnapshot{
		Source: ".env",
		Vars: map[string]contract.VarEntry{
			"PORT": {Key: "PORT", Value: contract.NewSecretValue("8080"), HasValue: true},
		},
	}
	right := contract.SourceSnapshot{
		Source: "values.yaml",
		Vars: map[string]contract.VarEntry{
			"PORT": {Key: "PORT", Value: contract.NewSecretValue("9090"), HasValue: true},
		},
	}

	// Act
	keysOnly := diff.Compare(left, right, diff.WithKeysOnly(true))
	strictValues := diff.Compare(left, right, diff.WithStrictValues(true))

	// Assert
	assert.Empty(t, keysOnly.Items)
	require.Len(t, strictValues.Items, 1)
	findings := strictValues.ToFindings()
	require.Len(t, findings, 1)
	assert.Equal(t, contract.SeverityError, findings[0].Severity)
}

func TestCompare_ShouldExcludeKeysPassedToWithIgnoreKeys(t *testing.T) {
	// Arrange
	left := contract.SourceSnapshot{
		Source: ".env.example",
		Vars: map[string]contract.VarEntry{
			"PORT":              {Key: "PORT", Value: contract.NewSecretValue("8080"), HasValue: true},
			"POSTGRES_PASSWORD": {Key: "POSTGRES_PASSWORD", Value: contract.NewSecretValue("local-dev"), HasValue: true},
			"APP_ENV":           {Key: "APP_ENV", Value: contract.NewSecretValue("dev"), HasValue: true},
		},
	}
	right := contract.SourceSnapshot{
		Source: "wrangler.toml",
		Vars: map[string]contract.VarEntry{
			"PORT":                  {Key: "PORT", Value: contract.NewSecretValue("8080"), HasValue: true},
			"CLOUDFLARE_ACCOUNT_ID": {Key: "CLOUDFLARE_ACCOUNT_ID", Value: contract.NewSecretValue("acct"), HasValue: true},
			"APP_ENV":               {Key: "APP_ENV", Value: contract.NewSecretValue("staging"), HasValue: true},
		},
	}

	// Act
	res := diff.Compare(left, right,
		diff.WithIgnoreKeys([]string{" POSTGRES_PASSWORD ", "", "CLOUDFLARE_ACCOUNT_ID"}),
	)

	// Assert
	require.Len(t, res.Items, 1)
	assert.Equal(t, "APP_ENV", res.Items[0].Key)
	assert.Equal(t, diff.KindValueChanged, res.Items[0].Kind)
}
