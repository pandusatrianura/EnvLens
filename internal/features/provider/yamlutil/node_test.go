package yamlutil_test

import (
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider/yamlutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestYAMLUtil_ShouldResolveAliasesDotPathsAndEnvLists(t *testing.T) {
	// Arrange
	input := `
x-defaults:
  base_port: &default_port "8080"
  common_env: &common
    PORT: *default_port
    APP_ENV: production
    TEMPLATE_VAL: "{{ .Values.secret }}"
    INTERP_VAL: "${MY_SECRET}"
    EMPTY_VAL: null
app:
  env: *common
  list:
    - name: LIST_KEY
      value: "ok"
    - name: LIST_EMPTY
`

	root, err := yamlutil.ParseRoot("values.yaml", []byte(input))
	require.NoError(t, err)

	// Act
	envNode, ok := yamlutil.FindByDotPath(root, "app.env")
	require.True(t, ok)
	listNode, listOK := yamlutil.FindByDotPath(root, "app.list")
	require.True(t, listOK)

	dst := make(map[string]contract.VarEntry)
	yamlutil.ExtractMappingVars(envNode, "values.yaml", map[string]string{"section": "app.env"}, dst)
	yamlutil.ExtractK8sEnvListVars(listNode, "values.yaml", map[string]string{"section": "app.list"}, dst)

	// Assert
	assert.True(t, dst["PORT"].HasValue)
	var gotPort string
	dst["PORT"].Value.Inspect(func(raw string) { gotPort = raw })
	assert.Equal(t, "8080", gotPort)

	assert.False(t, dst["TEMPLATE_VAL"].HasValue)
	assert.Equal(t, "true", dst["TEMPLATE_VAL"].Metadata["templated"])
	assert.False(t, dst["INTERP_VAL"].HasValue)
	assert.Equal(t, "true", dst["INTERP_VAL"].Metadata["interpolated"])
	assert.False(t, dst["EMPTY_VAL"].HasValue)

	assert.True(t, dst["LIST_KEY"].HasValue)
	assert.False(t, dst["LIST_EMPTY"].HasValue)
}

func TestYAMLUtil_ShouldReturnErrorOnEmptyOrInvalidYAML(t *testing.T) {
	// Arrange & Act
	_, emptyErr := yamlutil.ParseRoot("empty.yaml", []byte("   \n"))
	_, badErr := yamlutil.ParseRoot("bad.yaml", []byte(":\n  - [unclosed"))

	// Assert
	require.Error(t, emptyErr)
	require.Error(t, badErr)
}
