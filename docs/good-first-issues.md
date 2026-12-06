# Good First Issues — New Provider Adapters

New providers are intentionally isolated behind `provider.Adapter` so contributors can build and test them without modifying the core validator, diff engine, or SARIF formatter. See [CONTRIBUTING.md](../CONTRIBUTING.md) and [Add a New Provider in 15 Minutes](add-a-provider.md) before opening a PR.

> **Shipped adapters:** `dotenv://`, `compose://`, `helm://`, `env://`, `gh://`, `toml://` (#1), `tfvars://` (#2), `doppler://` (#4), `infisical://` (#5), `vault://` (#6), `gcp-sm://` (#7), `azure-kv://` (#8), and `op://` (#9) are already implemented. Only `#3` (`ssm://`) remains open below, alongside reference specs for the shipped cloud adapters.

---

## 1. `feat(provider): add AWS SSM Parameter Store adapter (ssm://)` *(Issue #3 — Open)*

- **Summary:** Fetch parameter keys from AWS Systems Manager Parameter Store by path prefix (e.g. `ssm:///prod/myapp/`).
- **Implementation Notes:**
  - Create `internal/features/provider/ssm/adapter.go` (`Name()` returns `"ssm"`).
  - Isolate AWS SDK calls behind a small `SSMClient` interface (`GetParametersByPath`) so unit tests run offline.
  - Strip the path prefix (`ref.Location`) to normalize keys and handle pagination + explicit timeouts.
  - Never log parameter values or AWS credentials; document any binary size impact of AWS SDK packages.
- **Acceptance Criteria:** Offline unit tests with a mocked `SSMClient` (pagination + error cases), `go test -race ./...` and `go vet ./...` pass.

---

## 2. `feat(provider): add HashiCorp Vault KV v2 adapter (vault://)`

- **Summary:** Fetch secret keys from HashiCorp Vault KV v2 (`vault://<mount>/<path>`) using `VAULT_ADDR` and `VAULT_TOKEN`.
- **Implementation Notes:**
  - Create `internal/features/provider/vault/adapter.go` (`Name()` returns `"vault"`).
  - Use stdlib `net/http` with injectable `HTTPDoer`, `TokenProvider`, and base URL provider (`VAULT_ADDR`)—zero external dependencies.
  - Support optional `VAULT_NAMESPACE` header if present.
  - Wrap fetched values in `contract.NewSecretValue(...)` and fail closed on missing token/addr or HTTP 401/403/404 without exposing `VAULT_TOKEN`.
- **Acceptance Criteria:** `httptest.NewServer` unit tests (success, namespace header, missing token/addr, 401/403/404, timeout, token non-leakage), `go test -race ./...` and `go vet ./...` pass.

---

## 3. `feat(provider): add GCP Secret Manager adapter (gcp-sm://)`

- **Summary:** List secret keys (and optionally latest versions) from Google Cloud Secret Manager (`gcp-sm://<projectID>`).
- **Implementation Notes:**
  - Create `internal/features/provider/gcpsm/adapter.go` (`Name()` returns `"gcp-sm"`).
  - Isolate Secret Manager calls behind a minimal interface so unit tests run offline without GCP credentials.
  - If only listing secret names (without accessing payloads), set `HasValue: false` so key presence is still validated against `envlens.yaml` and `envlens diff`.
- **Acceptance Criteria:** Offline unit tests with a mock client (pagination + auth/not-found errors), `go test -race ./...` and `go vet ./...` pass.

---

## 4. `feat(provider): add Azure Key Vault adapter (azure-kv://)`

- **Summary:** List secret keys from Azure Key Vault (`azure-kv://<vaultName>`) via REST or a minimal injectable client interface.
- **Implementation Notes:**
  - Create `internal/features/provider/azurekv/adapter.go` (`Name()` returns `"azure-kv"`).
  - Isolate API calls behind an injectable interface for offline unit testing.
  - Normalize Azure Key Vault secret names (note `-` vs `_` mapping option if needed) and wrap any concrete values in `contract.NewSecretValue(...)`.
- **Acceptance Criteria:** Offline unit tests covering pagination, auth errors, and timeout handling; `go test -race ./...` and `go vet ./...` pass.

---

## 5. `feat(provider): add 1Password CLI adapter (op://)`

- **Summary:** Read environment items from 1Password CLI (`op://<vault>/<item>`) using an injectable command runner interface.
- **Implementation Notes:**
  - Create `internal/features/provider/onepassword/adapter.go` (`Name()` returns `"op"`).
  - Abstract subprocess execution behind a `CommandRunner` interface using `exec.CommandContext` (never shell string concatenation).
  - Wrap values in `contract.NewSecretValue(...)` and never include CLI stdout/stderr secret data in returned errors.
- **Acceptance Criteria:** Offline unit tests using a mock `CommandRunner` (success, missing `op` binary, non-zero exit), `go test -race ./...` and `go vet ./...` pass.
