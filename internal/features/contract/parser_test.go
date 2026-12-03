package contract_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse_ShouldParseValidContractWithAllRuleFields(t *testing.T) {
	// Arrange
	yamlInput := `
version: 1
strict: true
sources:
  - .env
  - docker-compose.yml
vars:
  PORT:
    type: int
    required: true
    description: HTTP listen port
  APP_ENV:
    type: enum
    required: true
    values: [development, staging, production]
  DATABASE_URL:
    type: url
    required: true
    regex: '^postgres(ql)?://'
  LEGACY_API_KEY:
    deprecated: true
    deprecated_message: Use API_KEY_V2 instead
`

	// Act
	c, err := contract.Parse(strings.NewReader(yamlInput))

	// Assert
	require.NoError(t, err)
	assert.Equal(t, 1, c.Version)
	assert.True(t, c.Strict)
	assert.Equal(t, []string{".env", "docker-compose.yml"}, c.Sources)
	require.Len(t, c.Vars, 4)

	assert.Equal(t, contract.TypeInt, c.Vars["PORT"].Type)
	assert.True(t, c.Vars["PORT"].Required)

	assert.Equal(t, contract.TypeEnum, c.Vars["APP_ENV"].Type)
	assert.Equal(t, []string{"development", "staging", "production"}, c.Vars["APP_ENV"].Values)

	assert.Equal(t, contract.TypeURL, c.Vars["DATABASE_URL"].Type)
	require.NotNil(t, c.Vars["DATABASE_URL"].CompiledRegex)
	assert.True(t, c.Vars["DATABASE_URL"].CompiledRegex.MatchString("postgresql://localhost/db"))

	assert.Equal(t, contract.TypeString, c.Vars["LEGACY_API_KEY"].Type)
	assert.True(t, c.Vars["LEGACY_API_KEY"].Deprecated)
	assert.Equal(t, "Use API_KEY_V2 instead", c.Vars["LEGACY_API_KEY"].DeprecatedMessage)
}

func TestParse_ShouldReturnTypedErrorsForInvalidContracts(t *testing.T) {
	tests := []struct {
		name      string
		yamlInput string
		wantErr   error
	}{
		{
			name:      "should fail on empty input",
			yamlInput: "",
			wantErr:   contract.ErrInvalidContract,
		},
		{
			name: "should fail on unsupported schema version",
			yamlInput: `
version: 99
vars:
  PORT:
    type: int
`,
			wantErr: contract.ErrInvalidContract,
		},
		{
			name: "should fail on unsupported var type",
			yamlInput: `
version: 1
vars:
  PORT:
    type: decimal
`,
			wantErr: contract.ErrUnsupportedType,
		},
		{
			name: "should fail when enum has no values",
			yamlInput: `
version: 1
vars:
  APP_ENV:
    type: enum
`,
			wantErr: contract.ErrInvalidContract,
		},
		{
			name: "should fail on invalid regex",
			yamlInput: `
version: 1
vars:
  TOKEN:
    type: string
    regex: '[unclosed'
`,
			wantErr: contract.ErrInvalidContract,
		},
		{
			name: "should fail on unknown field typo",
			yamlInput: `
version: 1
vars:
  PORT:
    type: int
    requried: true
`,
			wantErr: contract.ErrInvalidContract,
		},
		{
			name: "should fail on empty source entry",
			yamlInput: `
version: 1
sources:
  - "   "
vars:
  PORT:
    type: int
`,
			wantErr: contract.ErrInvalidContract,
		},
		{
			name: "should fail on empty diff ignore key",
			yamlInput: `
version: 1
diff:
  ignore:
    - "   "
vars:
  PORT:
    type: int
`,
			wantErr: contract.ErrInvalidContract,
		},
		{
			name: "should fail on empty diff ignore_by_source key",
			yamlInput: `
version: 1
diff:
  ignore_by_source:
    docker-compose.yml:
      - ""
vars:
  PORT:
    type: int
`,
			wantErr: contract.ErrInvalidContract,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange & Act
			_, err := contract.Parse(strings.NewReader(tt.yamlInput))

			// Assert
			require.Error(t, err)
			assert.True(t, errors.Is(err, tt.wantErr), "got error: %v", err)
		})
	}
}

func TestParse_ShouldParseDiffIgnoreConfiguration(t *testing.T) {
	// Arrange
	yamlInput := `
version: 1
sources:
  - .env.example
  - docker-compose.yml
diff:
  ignore:
    - " DEBUG "
  ignore_by_source:
    docker-compose.yml:
      - " POSTGRES_PASSWORD "
vars:
  PORT:
    type: int
`

	// Act
	c, err := contract.Parse(strings.NewReader(yamlInput))

	// Assert
	require.NoError(t, err)
	require.NotNil(t, c.Diff)
	assert.Equal(t, []string{"DEBUG"}, c.Diff.Ignore)
	assert.Equal(t, []string{"POSTGRES_PASSWORD"}, c.Diff.IgnoreBySource["docker-compose.yml"])
}
