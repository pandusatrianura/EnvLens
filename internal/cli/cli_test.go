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

func TestCLI_DiffShouldPassWhenContractSourcesMatch(t *testing.T) {
	// Arrange
	files := map[string][]byte{
		"envlens.yaml": []byte("version: 1\nsources:\n  - .env.example\n  - docker-compose.yml\n  - .env.staging\nvars:\n  PORT:\n    type: int\n"),
		".env.example": []byte("PORT=8080\n"),
		"docker-compose.yml": []byte(
			"services:\n  api:\n    environment:\n      PORT: \"8080\"\n",
		),
		".env.staging": []byte("PORT=8080\n"),
	}
	deps, stdout, _, _ := newTestDeps(t, files)

	// Act
	code := cli.Execute(context.Background(), []string{"diff", "--format", "json"}, deps)

	// Assert
	assert.Equal(t, report.ExitOK, code)
	var rep report.Report
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &rep))
	assert.Equal(t, []string{".env.example", "docker-compose.yml", ".env.staging"}, rep.Targets)
	assert.Empty(t, rep.Findings)
}

func TestCLI_DiffShouldDetectDriftOnThirdContractSource(t *testing.T) {
	// Arrange
	files := map[string][]byte{
		"custom.yaml":  []byte("version: 1\nsources:\n  - .env.example\n  - docker-compose.yml\n  - .env.staging\nvars:\n  PORT:\n    type: int\n  REDIS_URL:\n    type: string\n"),
		".env.example": []byte("PORT=8080\nREDIS_URL=redis://localhost:6379\n"),
		"docker-compose.yml": []byte(
			"services:\n  api:\n    environment:\n      PORT: \"8080\"\n      REDIS_URL: redis://localhost:6379\n",
		),
		".env.staging": []byte("PORT=8080\n"),
	}
	deps, stdout, _, _ := newTestDeps(t, files)

	// Act
	code := cli.Execute(context.Background(), []string{"diff", "--contract", "custom.yaml"}, deps)

	// Assert
	assert.Equal(t, report.ExitViolation, code)
	assert.Contains(t, stdout.String(), "REDIS_URL")
	assert.Contains(t, stdout.String(), "ENVLENS101")
}

func TestCLI_DiffShouldFailWhenContractHasFewerThanTwoSources(t *testing.T) {
	// Arrange
	files := map[string][]byte{
		"envlens.yaml": []byte("version: 1\nsources:\n  - .env.example\nvars:\n  PORT:\n    type: int\n"),
		".env.example": []byte("PORT=8080\n"),
	}
	deps, _, stderr, _ := newTestDeps(t, files)

	// Act
	code := cli.Execute(context.Background(), []string{"diff"}, deps)

	// Assert
	assert.Equal(t, report.ExitRuntimeError, code)
	assert.Contains(t, stderr.String(), "at least 2 sources")
}

func TestCLI_DiffShouldFailWhenGivenInvalidArgumentCount(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "should reject single source argument",
			args: []string{"diff", ".env.example"},
			want: "accepts 0 or 2 arguments, received 1",
		},
		{
			name: "should reject three source arguments",
			args: []string{"diff", ".env.example", "docker-compose.yml", ".env.staging"},
			want: "accepts 0 or 2 arguments, received 3",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			deps, _, stderr, _ := newTestDeps(t, map[string][]byte{})

			// Act
			code := cli.Execute(context.Background(), tc.args, deps)

			// Assert
			assert.Equal(t, report.ExitRuntimeError, code)
			assert.Contains(t, stderr.String(), tc.want)
		})
	}
}

func TestCLI_DiffShouldRespectIgnoreKeysFlagAndContractDiffIgnore(t *testing.T) {
	// Arrange 1: explicit 2-arg diff with --ignore-keys flag (no envlens.yaml needed)
	filesFlag := map[string][]byte{
		".env.example":       []byte("PORT=8080\nDATABASE_URL=postgres://localhost/db\n"),
		"docker-compose.yml": []byte("services:\n  api:\n    environment:\n      PORT: \"8080\"\n      POSTGRES_PASSWORD: dev\n"),
	}
	deps1, stdout1, _, _ := newTestDeps(t, filesFlag)

	// Act 1
	code1 := cli.Execute(context.Background(), []string{
		"diff", ".env.example", "docker-compose.yml", "--ignore-keys", "DATABASE_URL,POSTGRES_PASSWORD",
	}, deps1)

	// Assert 1
	assert.Equal(t, report.ExitOK, code1)
	assert.Contains(t, stdout1.String(), "OK (diff)")

	// Arrange 2: zero-arg contract diff with diff.ignore + diff.ignore_by_source
	filesContract := map[string][]byte{
		"envlens.yaml": []byte(`version: 1
sources:
  - .env.example
  - docker-compose.yml
  - .env.staging
diff:
  ignore:
    - GLOBAL_DEBUG
  ignore_by_source:
    docker-compose.yml:
      - POSTGRES_PASSWORD
    .env.staging:
      - STAGING_ONLY
vars:
  PORT:
    type: int
`),
		".env.example": []byte("PORT=8080\nGLOBAL_DEBUG=true\n"),
		"docker-compose.yml": []byte(`services:
  api:
    environment:
      PORT: "8080"
      POSTGRES_PASSWORD: dev
`),
		".env.staging": []byte("PORT=8080\nSTAGING_ONLY=1\n"),
	}
	deps2, stdout2, stderr2, _ := newTestDeps(t, filesContract)

	// Act 2
	code2 := cli.Execute(context.Background(), []string{"diff"}, deps2)

	// Assert 2
	assert.Equal(t, report.ExitOK, code2, "stderr: %s", stderr2.String())
	assert.Contains(t, stdout2.String(), "OK (diff)")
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

func TestCLI_CompletionShouldGenerateShellScripts(t *testing.T) {
	shells := []struct {
		shell string
		want  string
	}{
		{shell: "bash", want: "__start_envlens"},
		{shell: "zsh", want: "#compdef envlens"},
		{shell: "fish", want: "complete -c envlens"},
		{shell: "powershell", want: "Register-ArgumentCompleter"},
	}

	for _, tc := range shells {
		t.Run(tc.shell, func(t *testing.T) {
			// Arrange
			deps, stdout, stderr, _ := newTestDeps(t, map[string][]byte{})

			// Act
			code := cli.Execute(context.Background(), []string{"completion", tc.shell}, deps)

			// Assert
			assert.Equal(t, report.ExitOK, code, "stderr: %s", stderr.String())
			assert.Contains(t, stdout.String(), tc.want)
		})
	}
}
