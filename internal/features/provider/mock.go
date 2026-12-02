package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

// MockAdapter is an in-memory Adapter double for unit tests.
type MockAdapter struct {
	AdapterName string
	Snapshot    contract.SourceSnapshot
	Err         error
	Calls       []SourceRef
}

// Name returns the configured mock adapter name.
func (m *MockAdapter) Name() string {
	return m.AdapterName
}

// Fetch records ref and returns the configured Snapshot or Err.
func (m *MockAdapter) Fetch(_ context.Context, ref SourceRef) (contract.SourceSnapshot, error) {
	m.Calls = append(m.Calls, ref)
	if m.Err != nil {
		return contract.SourceSnapshot{}, m.Err
	}
	return m.Snapshot, nil
}

// MemoryFileReader serves in-memory file fixtures for isolated adapter unit tests.
type MemoryFileReader struct {
	Files map[string][]byte
}

// ReadFile returns file content from Files or os.ErrNotExist if absent.
func (m MemoryFileReader) ReadFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	content, ok := m.Files[path]
	if !ok {
		return nil, fmt.Errorf("reading %s: %w", path, os.ErrNotExist)
	}
	return content, nil
}
