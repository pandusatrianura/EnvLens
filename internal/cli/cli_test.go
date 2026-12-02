package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/pandusatrianura/envlens/internal/cli"
	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/compose"
	"github.com/pandusatrianura/envlens/internal/features/provider/dotenv"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memoryWriter struct {
	files map[string][]byte
}

func (m *memoryWriter) WriteFile(_ context.Context, path string, data []byte) error {
	if m.files == nil {
		m.files = make(map[string][]byte)
	}
	m.files[path] = data
	return nil
}

func newTestDeps(t *testing.T, files map[string][]byte) (cli.Dependencies, *bytes.Buffer, *bytes.Buffer, *memoryWriter) {
	t.Helper()
	reader := provider.MemoryFileReader{Files: files}
	reg := provider.NewRegistry()
	require.NoError(t, reg.Register(dotenv.NewAdapter(reader)))
	require.NoError(t, reg.Register(compose.NewAdapter(reader)))

	var stdout, stderr bytes.Buffer
	writer := &memoryWriter{}
	deps := cli.Dependencies{
		Registry:   reg,
		FileReader: reader,
		FileWriter: writer,
		Logger:     slog.New(slog.NewTextHandler(&stderr, &slog.HandlerOptions{Level: slog.LevelError})),
		Stdout:     &stdout,
		Stderr:     &stderr,
		Version:    "0.1.0-test",
	}
	return deps, &stdout, &stderr, writer
}

func TestCLI_CheckShouldReturnZeroWhenValidAndOneOnViolation(t *testing.T) {
	// Arrange - passing case
	files := map[string][]byte{
		"envlens.yaml": []byte("version: 1\nvars:\n  PORT:\n    type: int\n    required: true\n"),
		".env":         []byte("PORT=8080\n"),
	}
	deps, stdout, _, _ := newTestDeps(t, files)

	// Act
	code := cli.Execute(context.Background(), []string{"check", "--format", "json"}, deps)

	// Assert
	assert.Equal(t, report.ExitOK, code)
	var rep report.Report
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &rep))
	assert.Equal(t, 0, rep.Summary.Total)

	// Arrange - failing case
	files[".env"] = []byte("PORT=not-an-int\n")
	depsFail, stdoutFail, _, _ := newTestDeps(t, files)

	// Act
	failCode := cli.Execute(context.Background(), []string{"check", "--format", "sarif"}, depsFail)

	// Assert
	assert.Equal(t, report.ExitViolation, failCode)
	assert.Contains(t, stdoutFail.String(), `"version": "2.1.0"`)
	assert.Contains(t, stdoutFail.String(), `"ENVLENS004"`)
}

func TestCLI_CheckShouldUseContractSourcesAndAllowCLIOverride(t *testing.T) {
	// Arrange
	files := map[string][]byte{
		"envlens.yaml":       []byte("version: 1\nsources:\n  - .env.example\n  - docker-compose.yml\nvars:\n  PORT:\n    type: int\n    required: true\n"),
		".env.example":       []byte("PORT=8080\n"),
		"docker-compose.yml": []byte("services:\n  api:\n    environment:\n      PORT: invalid\n"),
	}
	deps, stdout, _, _ := newTestDeps(t, files)

	// Act - uses sources from envlens.yaml when --source is omitted
	code := cli.Execute(context.Background(), []string{"check", "--format", "json"}, deps)

	// Assert
	assert.Equal(t, report.ExitViolation, code)
	var rep report.Report
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &rep))
	assert.Equal(t, []string{".env.example", "docker-compose.yml"}, rep.Targets)
	assert.Equal(t, 1, rep.Summary.Errors)

	// Act - CLI --source flag overrides envlens.yaml sources
	depsOverride, stdoutOverride, _, _ := newTestDeps(t, files)
	overrideCode := cli.Execute(context.Background(), []string{"check", "--source", ".env.example", "--format", "json"}, depsOverride)

	// Assert
	assert.Equal(t, report.ExitOK, overrideCode)
	var overrideRep report.Report
	require.NoError(t, json.Unmarshal(stdoutOverride.Bytes(), &overrideRep))
	assert.Equal(t, []string{".env.example"}, overrideRep.Targets)
	assert.Equal(t, 0, overrideRep.Summary.Total)
}

func TestCLI_DiffShouldDetectDriftBetweenSources(t *testing.T) {
	// Arrange
	files := map[string][]byte{
		".env.example":       []byte("PORT=8080\nDATABASE_URL=postgres://localhost/db\n"),
		"docker-compose.yml": []byte("services:\n  api:\n    environment:\n      PORT: 8080\n"),
	}
	deps, stdout, _, _ := newTestDeps(t, files)

	// Act
	code := cli.Execute(context.Background(), []string{"diff", ".env.example", "docker-compose.yml"}, deps)

	// Assert
	assert.Equal(t, report.ExitViolation, code)
	assert.Contains(t, stdout.String(), "DATABASE_URL")
	assert.Contains(t, stdout.String(), "ENVLENS101")
}

func TestCLI_InitShouldGenerateContractWithoutLeakingValues(t *testing.T) {
	// Arrange
	sampleValue := "fixture-do-not-copy-value"
	files := map[string][]byte{
		".env.example": []byte("PORT=8080\nENABLED=true\nAPI_URL=https://api.example.com\nAPI_KEY=" + sampleValue + "\n"),
	}
	deps, _, _, writer := newTestDeps(t, files)

	// Act
	code := cli.Execute(context.Background(), []string{"init", "--from", ".env.example", "--out", "envlens.yaml"}, deps)

	// Assert
	assert.Equal(t, report.ExitOK, code)
	generated := string(writer.files["envlens.yaml"])
	assert.Contains(t, generated, "version: 1")
	assert.Contains(t, generated, "PORT:")
	assert.Contains(t, generated, "type: int")
	assert.Contains(t, generated, "type: bool")
	assert.Contains(t, generated, "type: url")
	assert.NotContains(t, generated, sampleValue)
}

func TestCLI_ProvidersShouldListRegisteredAdapters(t *testing.T) {
	// Arrange
	deps, stdout, _, _ := newTestDeps(t, map[string][]byte{})

	// Act
	code := cli.Execute(context.Background(), []string{"providers"}, deps)

	// Assert
	assert.Equal(t, report.ExitOK, code)
	assert.Contains(t, stdout.String(), "compose")
	assert.Contains(t, stdout.String(), "dotenv")
}
