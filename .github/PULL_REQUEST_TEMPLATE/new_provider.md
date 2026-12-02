## New Provider Submission

- **Provider name / scheme:** (e.g. `doppler://project/config` or `toml://config.toml`)
- **Type:** [ ] File parser  [ ] Remote / Secret Manager

### Implementation Checklist
- [ ] Implements `provider.Adapter` (`Name()` and `Fetch(ctx, ref)`) under `internal/features/provider/<name>/`
- [ ] All I/O is abstracted behind `provider.FileReader` or an injectable HTTP/SDK interface
- [ ] Concrete values are wrapped in `contract.NewSecretValue(...)` (`HasValue: true`), or marked `HasValue: false` for key-only secret stores
- [ ] Error messages and logs never expose raw secret values or API tokens
- [ ] Registered in `cmd/envlens/main.go` (`buildRegistry`)
- [ ] Unit tests added using `MemoryFileReader` or `httptest.NewServer` (no live network/cloud required)
- [ ] `go test -race ./...` and `go vet ./...` pass
