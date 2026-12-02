package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

// Registry maps provider scheme names to Adapter implementations.
type Registry struct {
	mu       sync.RWMutex
	adapters map[string]Adapter
}

// NewRegistry constructs an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		adapters: make(map[string]Adapter),
	}
}

// Register adds an adapter under its normalized Name().
func (r *Registry) Register(adapter Adapter) error {
	if adapter == nil {
		return fmt.Errorf("%w: adapter is nil", ErrInvalidSourceRef)
	}
	name := strings.ToLower(strings.TrimSpace(adapter.Name()))
	if name == "" {
		return fmt.Errorf("%w: adapter name cannot be empty", ErrInvalidSourceRef)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.adapters[name]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateProvider, name)
	}
	r.adapters[name] = adapter
	return nil
}

// Resolve returns the registered adapter for ref.Scheme.
func (r *Registry) Resolve(ref SourceRef) (Adapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	adapter, ok := r.adapters[strings.ToLower(ref.Scheme)]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownProvider, ref.Scheme)
	}
	return adapter, nil
}

// Fetch parses rawSource, resolves the matching adapter, and returns its snapshot.
func (r *Registry) Fetch(ctx context.Context, rawSource string) (contract.SourceSnapshot, error) {
	ref, err := ParseSourceRef(rawSource)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}
	adapter, err := r.Resolve(ref)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}
	return adapter.Fetch(ctx, ref)
}

// List returns sorted names of all registered adapters.
func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.adapters))
	for name := range r.adapters {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
