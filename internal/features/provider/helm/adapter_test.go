package helm_test

import (
	"context"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdapter_ShouldExtractHelmValuesMapAndK8sEnvList(t *testing.T) {
	// Arrange
	valuesYAML := `
replicaCount: 2
env:
  PORT: 8080
  LOG_LEVEL: info
  DYNAMIC_TOKEN: "{{ .Values.secretToken }}"
secrets:
  DATABASE_URL: postgres://db:5432/app
`
	adapter := helm.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{"values.yaml": []byte(valuesYAML)},
	})

	// Act
	snap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "values.yaml",
		Scheme:   "helm",
		Location: "values.yaml",
	})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "helm", snap.Adapter)
	require.Len(t, snap.Vars, 4)
	assert.Equal(t, 4, snap.Vars["PORT"].Line)
	assert.True(t, snap.Vars["PORT"].HasValue)
	assert.False(t, snap.Vars["DYNAMIC_TOKEN"].HasValue)
	assert.Equal(t, "true", snap.Vars["DYNAMIC_TOKEN"].Metadata["templated"])
	assert.True(t, snap.Vars["DATABASE_URL"].HasValue)
}

func TestAdapter_ShouldExtractNestedSelectorAndConfigMapData(t *testing.T) {
	// Arrange
	valuesYAML := `
app:
  env:
    - name: SERVICE_NAME
      value: billing
    - name: FEATURE_X
      value: "true"
`
	configMapYAML := `
apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config
data:
  APP_MODE: production
  TIMEOUT_SEC: "30"
`
	adapter := helm.NewAdapter(provider.MemoryFileReader{
		Files: map[string][]byte{
			"values.yaml":    []byte(valuesYAML),
			"configmap.yaml": []byte(configMapYAML),
		},
	})

	// Act
	helmSnap, err := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "helm://values.yaml#app.env",
		Scheme:   "helm",
		Location: "values.yaml",
		Selector: "app.env",
	})
	cmSnap, cmErr := adapter.Fetch(context.Background(), provider.SourceRef{
		Raw:      "helm://configmap.yaml",
		Scheme:   "helm",
		Location: "configmap.yaml",
	})

	// Assert
	require.NoError(t, err)
	require.Len(t, helmSnap.Vars, 2)
	assert.True(t, helmSnap.Vars["SERVICE_NAME"].HasValue)
	assert.True(t, helmSnap.Vars["FEATURE_X"].HasValue)

	require.NoError(t, cmErr)
	require.Len(t, cmSnap.Vars, 2)
	var gotAppMode string
	cmSnap.Vars["APP_MODE"].Value.Inspect(func(raw string) {
		gotAppMode = raw
	})
	assert.Equal(t, "production", gotAppMode)
}
