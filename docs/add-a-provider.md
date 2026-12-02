# Add a New Provider in 15 Minutes

EnvLens isolates every configuration source behind a two-method Go interface (`provider.Adapter`). You do **not** need to understand the schema parser, validator, diff engine, or SARIF formatter to add a new provider (for example: Infisical, Doppler, AWS SSM, GCP Secret Manager, TOML, or `wrangler.toml`).

## 1. Implement `provider.Adapter`

Create a new package under `internal/features/provider/<name>/adapter.go`:

```go
package myprovider

import (
	"context"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

type Adapter struct {
	reader provider.FileReader // or an HTTPDoer/SDK interface for remote providers
}

func NewAdapter(reader provider.FileReader) *Adapter {
	if reader == nil {
		reader = provider.OSFileReader{}
	}
	return &Adapter{reader: reader}
}

func (a *Adapter) Name() string {
	return "myprovider" // matches myprovider://...
}

func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	// 1. Read using injected FileReader or HTTP interface (never direct os.ReadFile/http.Get).
	// 2. Wrap any concrete value with contract.NewSecretValue(raw) and HasValue: true.
	// 3. If the remote API only returns key names (e.g. secret stores), set HasValue: false.
	// 4. Populate SourcePath and Line (1-based) whenever available for SARIF PR annotations.
	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    map[string]contract.VarEntry{},
	}, nil
}
```

## 2. Security & Redaction Rules (Mandatory)

- **Never** log, print, or include raw variable values inside returned `error` messages.
- Always wrap raw values with `contract.NewSecretValue(val)`.
- For remote HTTP adapters, always pass `ctx`, set an explicit HTTP timeout, and drain/close `resp.Body`.

## 3. Write Isolated Unit Tests

Add `internal/features/provider/<name>/adapter_test.go` using:
- `provider.MemoryFileReader` for file-based adapters, or
- `httptest.NewServer` for remote HTTP adapters.

Your tests must run offline without real cloud credentials or network access.

## 4. Register the Adapter

1. Register your adapter inside `buildRegistry` in `cmd/envlens/main.go`.
2. (Optional) Add filename auto-detection in `inferSchemeFromPath` inside `internal/features/provider/provider.go`.

## 5. Verify Before Opening a PR

```bash
go test -race ./...
go vet ./...
```
