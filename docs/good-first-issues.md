# Good First Issues — New Provider Adapters

New providers are intentionally isolated behind `provider.Adapter` so contributors can build and test them without modifying the core validator, diff engine, or SARIF formatter. See [Add a New Provider in 15 Minutes](add-a-provider.md) before opening a PR.

---

## 1. `feat(provider): add TOML config adapter (toml://)`

- **Summary:** Extract environment/config keys from `.toml` files (`wrangler.toml`, `pyproject.toml`, `fly.toml`, `config.toml`).
- **Implementation Notes:**
  - Create `internal/features/provider/toml/adapter.go` (`Name()` returns `"toml"`).
  - Read files through `provider.FileReader` (`MemoryFileReader` in unit tests).
  - Support `#dot.path` selector via `ref.Selector` (e.g. `toml://wrangler.toml#vars`).
  - Wrap concrete values with `contract.NewSecretValue(...)` (`HasValue: true`).
  - Register in `cmd/envlens/main.go` (`buildRegistry`) and optionally auto-detect `*.toml` in `internal/features/provider/provider.go`.
- **Acceptance Criteria:** Unit tests with `MemoryFileReader`, secret redaction preserved, `go test -race ./...` and `go vet ./...` pass.

---

## 2. `feat(provider): add Terraform tfvars adapter (tfvars://)`

- **Summary:** Extract variable assignments from `*.tfvars` files.
- **Implementation Notes:**
  - Create `internal/features/provider/tfvars/adapter.go` (`Name()` returns `"tfvars"`).
  - Read files through `provider.FileReader`.
  - Parse `key = "value"`, numbers, and booleans while skipping `#`, `//`, and `/* ... */` comments and tracking 1-based line numbers for SARIF.
  - Wrap values with `contract.NewSecretValue(...)` and register in `cmd/envlens/main.go`.
- **Acceptance Criteria:** Unit tests with `MemoryFileReader`, accurate line numbers, `go test -race ./...` and `go vet ./...` pass.

---

## 3. `feat(provider): add AWS SSM Parameter Store adapter (ssm://)`

- **Summary:** Fetch parameter keys from AWS Systems Manager Parameter Store by path prefix (e.g. `ssm:///prod/myapp/`).
- **Implementation Notes:**
  - Create `internal/features/provider/ssm/adapter.go` (`Name()` returns `"ssm"`).
  - Isolate AWS SDK calls behind a small `SSMClient` interface (`GetParametersByPath`) so unit tests run offline.
  - Strip the path prefix (`ref.Location`) to normalize keys and handle pagination + explicit timeouts.
  - Never log parameter values or AWS credentials; document any binary size impact of AWS SDK packages.
- **Acceptance Criteria:** Offline unit tests with a mocked `SSMClient` (pagination + error cases), `go test -race ./...` and `go vet ./...` pass.

---

## 4. `feat(provider): add Doppler adapter (doppler://)`

- **Summary:** Fetch config keys from Doppler (`doppler://<project>/<config>`) using `DOPPLER_TOKEN` and the Doppler REST API.
- **Implementation Notes:**
  - Create `internal/features/provider/doppler/adapter.go` (`Name()` returns `"doppler"`).
  - Use stdlib `net/http` with injectable `HTTPDoer` and `TokenProvider` (see `internal/features/provider/github/adapter.go` for reference).
  - Set an explicit timeout, drain/close `resp.Body`, and fail closed on missing `DOPPLER_TOKEN` or 401/403/404 without leaking tokens.
- **Acceptance Criteria:** `httptest.NewServer` unit tests (success, missing token, 401/403/404, timeout), zero external dependencies added, `go test -race ./...` and `go vet ./...` pass.

---

## 5. `feat(provider): add Infisical adapter (infisical://)`

- **Summary:** Fetch secret keys from the Infisical REST API (`infisical://<projectID>/<envSlug>#<secretPath>`) using `INFISICAL_TOKEN`.
- **Implementation Notes:**
  - Create `internal/features/provider/infisical/adapter.go` (`Name()` returns `"infisical"`).
  - Use stdlib `net/http` with injectable `HTTPDoer`, configurable base URL (for self-hosted instances via `INFISICAL_API_URL`), and `TokenProvider`.
  - Wrap fetched values in `contract.NewSecretValue(...)` and fail closed on auth/network errors without exposing `INFISICAL_TOKEN`.
- **Acceptance Criteria:** `httptest.NewServer` unit tests (success, self-hosted base URL, 401/403/404, timeout, token non-leakage), zero external dependencies added, `go test -race ./...` and `go vet ./...` pass.
