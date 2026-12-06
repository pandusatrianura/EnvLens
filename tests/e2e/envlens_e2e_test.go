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

	// Act & Assert 4: providers lists all 9 built-in adapters
	outProviders, _, codeProv := runCLI(t, bin, dir, "providers")
	assert.Equal(t, 0, codeProv)
	assert.Contains(t, outProviders, "dotenv")
	assert.Contains(t, outProviders, "compose")
	assert.Contains(t, outProviders, "helm")
	assert.Contains(t, outProviders, "toml")
	assert.Contains(t, outProviders, "tfvars")
	assert.Contains(t, outProviders, "env")
	assert.Contains(t, outProviders, "gh")
	assert.Contains(t, outProviders, "doppler")
	assert.Contains(t, outProviders, "infisical")
}

func TestE2E_ShouldSupportContractSourcesComposeEnvFileAndProcessEnv(t *testing.T) {
	// Arrange
	bin := buildBinary(t)
	dir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env.base"), []byte(
		"PORT=8080\nDATABASE_URL=postgres://user:pass@localhost:5432/app\n",
	), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(`
services:
  api:
    env_file:
      - .env.base
    environment:
      PORT: 9000
`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "envlens.yaml"), []byte(`
version: 1
strict: true
sources:
  - .env.base
  - docker-compose.yml
vars:
  PORT:
    type: int
    required: true
  DATABASE_URL:
    type: url
    required: true
`), 0o600))

	// Act 1: check reads sources from envlens.yaml without --source flag
	out, _, code := runCLI(t, bin, dir, "check")
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "OK (check)")

	// Arrange 2: runtime env:// validation with prefix filter
	t.Setenv("ENVLENS_E2E_PORT", "8080")
	t.Setenv("ENVLENS_E2E_MODE", "prod")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "runtime.yaml"), []byte(`
version: 1
strict: true
sources:
  - env://?prefix=ENVLENS_E2E_
vars:
  ENVLENS_E2E_PORT:
    type: int
    required: true
  ENVLENS_E2E_MODE:
    type: enum
    required: true
    values: [dev, prod]
`), 0o600))

	// Act 2
	envOut, _, envCode := runCLI(t, bin, dir, "check", "--contract", "runtime.yaml")
	assert.Equal(t, 0, envCode)
	assert.Contains(t, envOut, "OK (check)")

	// Arrange 3: wrangler.toml validation
	require.NoError(t, os.WriteFile(filepath.Join(dir, "wrangler.toml"), []byte(`
name = "worker"

[vars]
PORT = 9000
DATABASE_URL = "postgres://localhost:5432/app"
`), 0o600))

	// Act 3
	tomlOut, _, tomlCode := runCLI(t, bin, dir, "check", "--source", "wrangler.toml")
	assert.Equal(t, 0, tomlCode)
	assert.Contains(t, tomlOut, "OK (check)")

	// Arrange 4: terraform.tfvars validation
	require.NoError(t, os.WriteFile(filepath.Join(dir, "terraform.tfvars"), []byte(`
# Terraform env config
PORT = 9000
DATABASE_URL = "postgres://localhost:5432/app"
`), 0o600))

	// Act 4
	tfvarsOut, _, tfvarsCode := runCLI(t, bin, dir, "check", "--source", "terraform.tfvars")
	assert.Equal(t, 0, tfvarsCode)
	assert.Contains(t, tfvarsOut, "OK (check)")
}

func TestE2E_ShouldDiffContractSourcesWithZeroArgs(t *testing.T) {
	bin := buildBinary(t)

	// Arrange 1: real repository examples/envlens.yaml (3 sources, in sync)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)

	// Act 1
	cleanOut, cleanErr, cleanCode := runCLI(t, bin, repoRoot, "diff", "--contract", "examples/envlens.yaml")

	// Assert 1
	assert.Equal(t, 0, cleanCode, "stderr: %s", cleanErr)
	assert.Contains(t, cleanOut, "OK (diff)")

	// Arrange 2: isolated temp dir with 3-source contract where 3rd source has missing key drift
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "envlens.yaml"), []byte(`version: 1
sources:
  - .env.example
  - docker-compose.yml
  - wrangler.toml
vars:
  PORT:
    type: int
    required: true
  LOG_LEVEL:
    type: string
    required: true
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env.example"), []byte("PORT=8080\nLOG_LEVEL=info\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(`services:
  api:
    environment:
      PORT: 8080
      LOG_LEVEL: info
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "wrangler.toml"), []byte(`[vars]
PORT = 8080
`), 0o600))

	// Act 2
	driftOut, _, driftCode := runCLI(t, bin, dir, "diff", "--contract", "envlens.yaml")

	// Assert 2
	assert.Equal(t, 1, driftCode)
	assert.Contains(t, driftOut, "LOG_LEVEL")
	assert.Contains(t, driftOut, "ENVLENS101")

	// Act 3: ignore missing LOG_LEVEL via --ignore-keys
	ignoredOut, ignoredErr, ignoredCode := runCLI(t, bin, dir, "diff", "--contract", "envlens.yaml", "--ignore-keys", "LOG_LEVEL")

	// Assert 3
	assert.Equal(t, 0, ignoredCode, "stderr: %s", ignoredErr)
	assert.Contains(t, ignoredOut, "OK (diff)")
}

func TestE2E_ShouldListAllThirteenRegisteredProviders(t *testing.T) {
	// Arrange
	bin := buildBinary(t)
	dir := t.TempDir()

	// Act
	out, errOut, code := runCLI(t, bin, dir, "providers")

	// Assert
	assert.Equal(t, 0, code, "stderr: %s", errOut)
	for _, scheme := range []string{
		"azure-kv",
		"compose",
		"doppler",
		"dotenv",
		"env",
		"gcp-sm",
		"gh",
		"helm",
		"infisical",
		"op",
		"tfvars",
		"toml",
		"vault",
	} {
		assert.Contains(t, out, scheme)
	}
}
