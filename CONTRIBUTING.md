# Contributing to EnvLens

Thank you for your interest in contributing to **EnvLens**!

## Prerequisites

- **Go 1.24+** (`go version`; CI and releases build with Go `1.26.x`)
- Optional local linters: `golangci-lint` (v2) and `govulncheck`

## Quick Development Workflow

1. Fork the repository and create a feature branch (`git checkout -b feat/my-change`).
2. Follow Test-Driven Development (TDD) and keep I/O isolated behind interfaces (`provider.FileReader`, `HTTPDoer`, `EnvironFunc`).
3. Run the verification suite before opening a PR:
   ```bash
   gofmt -l .
   go test -race -v ./...
   go vet ./...
   ```
4. If you have `golangci-lint` installed locally:
   ```bash
   golangci-lint run
   golangci-lint fmt --diff
   ```

## Architecture Overview

- `cmd/envlens/main.go`: CLI wiring and adapter registration (`buildRegistry`).
- `internal/features/contract/`: `envlens.yaml` schema parser and `SecretValue` redaction wrapper.
- `internal/features/provider/`: `Adapter` interface, `SourceRef` parser, `Registry`, and built-in adapters (`dotenv`, `compose`, `helm`, `toml`, `tfvars`, `env`, `github`, `doppler`, `infisical`).
- `internal/features/validator/`: Pure contract validation rules (`ENVLENS001`–`ENVLENS007`).
- `internal/features/diff/`: Cross-source key & redacted fingerprint diff engine (`ENVLENS101`–`ENVLENS103`).
- `internal/features/report/`: `terminal`, `json`, and `sarif` v2.1.0 formatters.
- `tests/e2e/`: Compiled-binary end-to-end tests.

## Adding a New Provider

Looking for a great first contribution? Check [docs/good-first-issues.md](docs/good-first-issues.md) and follow [Add a New Provider in 15 Minutes](docs/add-a-provider.md). When opening your PR, use the New Provider PR template and verify:

- [ ] Concrete values are wrapped in `contract.NewSecretValue(...)` (or `HasValue: false` for key-only secret stores).
- [ ] All tests run offline using `MemoryFileReader`, `httptest.NewServer`, or a mock interface.
- [ ] Error messages and logs never expose raw secret values or API tokens.
- [ ] Commit messages follow Conventional Commits (`feat(provider): ...`, `fix(...): ...`).
