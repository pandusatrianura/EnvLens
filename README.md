# EnvLens

[![CI](https://github.com/pandusatrianura/EnvLens/actions/workflows/ci.yml/badge.svg)](https://github.com/pandusatrianura/EnvLens/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pandusatrianura/EnvLens)](https://github.com/pandusatrianura/EnvLens/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/pandusatrianura/EnvLens)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Schema contract validation & cross-source drift detection for `.env`, Docker Compose, Helm/Kubernetes, TOML, Terraform `.tfvars`, runtime OS env, GitHub Actions, Doppler, Infisical, HashiCorp Vault, GCP Secret Manager, Azure Key Vault, and 1Password CLI.**

EnvLens goes beyond `.env` syntax linting or secret scanning: it enforces a single typed contract (`envlens.yaml`) and compares keys across your local files, containers, charts, and remote CI/secret stores—without ever printing secret values.

## Why EnvLens?

- **Schema Contract (`envlens.yaml`):** Validate `int`, `float`, `bool`, `url`, `enum`, `regex`, `required`, `deprecated`, and `strict` mode.
- **Cross-Source Drift (`envlens diff`):** Catch missing keys or redacted value drift between `.env.example`, `docker-compose.yml`, Helm `values.yaml`, `wrangler.toml`, `terraform.tfvars`, and remote providers.
- **Redacted by Default:** All concrete values are wrapped in `SecretValue`—neither terminal logs, JSON reports, nor SARIF annotations expose raw secrets.
- **CI-Native Output:** Supports `terminal`, `json`, and `sarif` (v2.1.0 for GitHub PR annotations) with standard exit codes (`0` clean, `1` violations/drift, `2` config/runtime error).

## Installation

### One-Line Installer (Linux, macOS, Windows)

Install the latest pre-built static binary with automatic `SHA-256` verification against GitHub Release `checksums.txt`:

**Linux / macOS:**

```bash
curl -fsSL https://raw.githubusercontent.com/pandusatrianura/EnvLens/main/scripts/install.sh | sh
```

Optional overrides: `ENVLENS_VERSION=v0.5.0` and `ENVLENS_INSTALL_DIR="$HOME/.local/bin"`.

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/pandusatrianura/EnvLens/main/scripts/install.ps1 | iex
```

Optional overrides: `$env:ENVLENS_VERSION="v0.5.0"` and `$env:ENVLENS_INSTALL_DIR="$env:LOCALAPPDATA\Programs\EnvLens\bin"`.

### Go Install

```bash
go install github.com/pandusatrianura/envlens/cmd/envlens@latest
```

> **Note:** Use lowercase `envlens` in the Go module path (`github.com/pandusatrianura/envlens/cmd/envlens@latest`), matching `go.mod` rather than the capitalized GitHub repository name (`EnvLens`).

### Pre-built Binaries

Download the single static binary for Linux, macOS, or Windows (`amd64` / `arm64`) from [GitHub Releases](https://github.com/pandusatrianura/EnvLens/releases).

### Docker

Run the multi-arch (`linux/amd64`, `linux/arm64`) non-root distroless image from GitHub Container Registry:

```bash
docker run --rm -v "$PWD:/work" ghcr.io/pandusatrianura/envlens:latest check --contract examples/envlens.yaml
```

### Build from Source

```bash
CGO_ENABLED=0 go build -o envlens ./cmd/envlens
```

## Quickstart

```bash
# Try the included examples in 10 seconds
envlens check --contract examples/envlens.yaml

# Diff all sources listed in envlens.yaml (baseline = first source)
envlens diff --contract examples/envlens.yaml

# Or diff envlens.yaml in the current directory with zero arguments
envlens diff

# Detect drift between two explicit sources
envlens diff examples/.env.example examples/docker-compose.yml

# Exclude runtime-specific keys from drift comparison
envlens diff --ignore-keys POSTGRES_PASSWORD,CLOUDFLARE_ACCOUNT_ID

# Generate a starter envlens.yaml from .env.example (types inferred, values never copied)
envlens init --from .env.example --out envlens.yaml

# Emit SARIF for GitHub Pull Request annotations
envlens check --contract examples/envlens.yaml --format sarif > envlens.sarif
```

Sample output (`envlens check` & `envlens diff` never print secret values):

```text
$ envlens check --contract examples/envlens.yaml
OK (check): 0 issues across examples/.env.example, examples/docker-compose.yml, examples/wrangler.toml

$ envlens diff --contract examples/envlens.yaml
OK (diff): 0 issues across examples/.env.example, examples/docker-compose.yml, examples/wrangler.toml
```

### Shell Autocompletion

Generate completion scripts for your shell:

```bash
# Bash (Linux / macOS)
envlens completion bash > /usr/local/etc/bash_completion.d/envlens

# Zsh
envlens completion zsh > "${fpath[1]}/_envlens"

# Fish
envlens completion fish > ~/.config/fish/completions/envlens.fish

# PowerShell
envlens completion powershell | Out-String | Invoke-Expression
```

## GitHub Actions Integration

Add EnvLens to your pull request workflow and surface findings directly as PR annotations via SARIF:

```yaml
name: EnvLens Check
on: [pull_request]

permissions:
  contents: read
  security-events: write

jobs:
  envlens:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Validate config contract
        id: envlens
        continue-on-error: true
        uses: pandusatrianura/EnvLens@v0.5.0
        with:
          command: "check --contract envlens.yaml --source .env.example --source docker-compose.yml --format sarif"
          sarif-file: "envlens.sarif"

      - name: Upload SARIF report
        if: always()
        uses: github/codeql-action/upload-sarif@v3
        with:
          sarif_file: envlens.sarif

      - name: Fail if violations found
        if: steps.envlens.outcome == 'failure'
        run: exit 1
```

## Pre-commit Hook

Add to `.pre-commit-config.yaml`:

```yaml
repos:
  - repo: https://github.com/pandusatrianura/EnvLens
    rev: v0.5.0
    hooks:
      - id: envlens-check
        args: [--contract, envlens.yaml, --source, .env.example]
      - id: envlens-diff
        args: [.env.example, docker-compose.yml]
```

## Example `envlens.yaml`

```yaml
version: 1
strict: true
sources:
  - .env.example
  - docker-compose.yml
diff:
  ignore:
    - DEBUG
  ignore_by_source:
    docker-compose.yml:
      - POSTGRES_PASSWORD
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
  LEGACY_TOKEN:
    deprecated: true
    deprecated_message: Use API_TOKEN instead
```

## Supported Sources

| Scheme | Example | Notes |
| --- | --- | --- |
| `dotenv` | `.env`, `dotenv://.env.production` | Auto-detected for `.env*` files; tracks line numbers |
| `compose` | `docker-compose.yml`, `compose://docker-compose.yml#api` | Supports `environment` (list/map), `env_file` resolution, and optional `#service` filter |
| `helm` | `values.yaml`, `helm://values.yaml#app.env`, `helm://configmap.yaml` | Extracts `env`/`secrets`/K8s `ConfigMap`/`Secret`, optional `#dot.path` |
| `toml` | `wrangler.toml`, `toml://pyproject.toml#tool.envlens.vars` | Extracts `[vars]`/`[env]`/`[secrets]`/`[config]`, flat scalars, or `#dot.path` |
| `tfvars` | `terraform.tfvars`, `tfvars://prod.tfvars` | Parses Terraform `.tfvars` scalars (`string`, number, `bool`) with line tracking |
| `env` | `env://`, `env://?prefix=APP_` | Reads runtime OS environment variables with optional prefix filtering |
| `gh` | `gh://owner/repo`, `gh://owner/repo?variables_only=true#production` | Reads GitHub Actions Variables & Secrets via `GITHUB_TOKEN` (use `variables_only=true` when token lacks `Secrets: read`) |
| `doppler` | `doppler://my-project/prd` | Reads config keys from Doppler REST API via `DOPPLER_TOKEN` |
| `infisical` | `infisical://proj-id/prod#backend` | Reads secret keys from Infisical REST API via `INFISICAL_TOKEN` (supports `INFISICAL_API_URL`) |
| `vault` | `vault://secret/prod/myapp` | Reads KV v2 secrets from HashiCorp Vault via `VAULT_ADDR`, `VAULT_TOKEN`, and optional `VAULT_NAMESPACE` |
| `gcp-sm` | `gcp-sm://my-project?normalize=env` | Lists secret keys from GCP Secret Manager via `GOOGLE_OAUTH_ACCESS_TOKEN` / `GCP_ACCESS_TOKEN` (`HasValue: false`) |
| `azure-kv` | `azure-kv://my-vault?normalize=env` | Lists secret keys from Azure Key Vault via `AZURE_KEYVAULT_TOKEN` / `AZURE_ACCESS_TOKEN` (`HasValue: false`) |
| `op` | `op://Production/Backend-Env` | Reads item fields from 1Password CLI (`op item get`) with `SecretValue` redaction |

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md), [Add a New Provider in 15 Minutes](docs/add-a-provider.md), and our open [Good First Issues](docs/good-first-issues.md) (such as AWS SSM Parameter Store `ssm://`).

## Security

See [SECURITY.md](SECURITY.md) for our secret redaction guarantees and vulnerability reporting process.

## License

Released under the [MIT License](LICENSE).
