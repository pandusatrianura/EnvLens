package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func buildBinary(t *testing.T) string {
	t.Helper()
	binName := "envlens"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)

	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, "./cmd/envlens") //nolint:gosec // NOLINT: compiles local test binary into t.TempDir()
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "failed to build envlens binary: %s", string(out))
	return binPath
}

func runCLI(t *testing.T, bin, workDir string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...) //nolint:gosec // NOLINT: invokes test-compiled envlens binary against temp fixtures
	cmd.Dir = workDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var exitErr *exec.ExitError
	require.True(t, errors.As(err, &exitErr), "unexpected execution error: %v", err)
	return stdout.String(), stderr.String(), exitErr.ExitCode()
}

func TestE2E_ShouldValidateAndDiffRealFixturesWithCompiledBinary(t *testing.T) {
	// Arrange
	bin := buildBinary(t)
	dir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(dir, "envlens.yaml"), []byte(`
version: 1
strict: true
vars:
  PORT:
    type: int
    required: true
  DATABASE_URL:
    type: url
    required: true
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte(
		"PORT=8080\nDATABASE_URL=postgres://user:pass@localhost:5432/app\n",
	), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(`
services:
  api:
    environment:
      PORT: 8080
`), 0o600))

	// Act & Assert 1: check passes on valid .env
	out, _, code := runCLI(t, bin, dir, "check", "--source", ".env")
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "OK (check)")

	// Act & Assert 2: check fails on docker-compose.yml missing DATABASE_URL (JSON)
	outJSON, _, codeFail := runCLI(t, bin, dir, "check", "--source", "docker-compose.yml", "--format", "json")
	assert.Equal(t, 1, codeFail)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(outJSON), &parsed))
	assert.Contains(t, outJSON, "DATABASE_URL")
	assert.NotContains(t, outJSON, "pass@localhost")

	// Act & Assert 3: diff detects missing key in docker-compose.yml (SARIF)
	outSARIF, _, codeDiff := runCLI(t, bin, dir, "diff", ".env", "docker-compose.yml", "--format", "sarif")
	assert.Equal(t, 1, codeDiff)
	assert.Contains(t, outSARIF, `"version": "2.1.0"`)
	assert.Contains(t, outSARIF, "ENVLENS101")
	assert.NotContains(t, outSARIF, "pass@localhost")

	// Act & Assert 4: providers lists all 4 built-in adapters
	outProviders, _, codeProv := runCLI(t, bin, dir, "providers")
	assert.Equal(t, 0, codeProv)
	assert.Contains(t, outProviders, "dotenv")
	assert.Contains(t, outProviders, "compose")
	assert.Contains(t, outProviders, "helm")
	assert.Contains(t, outProviders, "gh")
}
