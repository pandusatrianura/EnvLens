# Security Policy

## Security Guarantees in EnvLens

EnvLens inspects sensitive environment configurations (`.env`, Docker Compose, Kubernetes/Helm manifests, and remote secret stores) and is designed around **redacted-by-default** handling:

- **`SecretValue` Wrapper:** Every concrete configuration value is wrapped in `contract.SecretValue`, which returns `[REDACTED]` across `fmt.Stringer`, `fmt.GoStringer`, `json.Marshaler`, `encoding.TextMarshaler`, and `slog.LogValuer`.
- **No Plaintext Leakage:** Validation findings, cross-source diffs (`SHA-256` fingerprints), JSON reports, SARIF PR annotations, and `stderr` logs never emit raw secret values or API tokens.
- **I/O & Resource Limits:** Local files are capped at 10 MiB (`2 MiB` for `envlens.yaml`), HTTP responses are capped at 4 MiB with explicit request timeouts, and Docker Compose `env_file:` paths reject absolute paths, drive prefixes, and directory traversal outside the project root.
- **Fail-Closed Remote Adapters:** Missing credentials or HTTP `401`/`403`/`404`/timeout responses abort cleanly without exposing bearer tokens.

## Supported Versions

| Version | Supported |
| --- | --- |
| `0.5.x` | Yes |
| `< 0.5.0` | Upgrade to `0.5.x` |

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

1. Use **GitHub Private Vulnerability Reporting** (`Security` → `Advisories` → `Report a vulnerability`) at `https://github.com/pandusatrianura/EnvLens/security/advisories/new`.
2. Include a clear description, affected component/adapter, reproduction steps, and potential impact.
3. We aim to acknowledge reports within 48 hours and provide a fix or mitigation plan promptly.
