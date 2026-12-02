package toml

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

var defaultEnvSections = []string{"vars", "env", "environment", "secrets", "config"}

// Adapter extracts environment and configuration variables from TOML files.
type Adapter struct {
	reader provider.FileReader
}

// NewAdapter constructs a toml Adapter using the provided FileReader.
// If reader is nil, provider.OSFileReader is used.
func NewAdapter(reader provider.FileReader) *Adapter {
	if reader == nil {
		reader = provider.OSFileReader{}
	}
	return &Adapter{reader: reader}
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "toml"
}

// Fetch reads and parses the TOML file referenced by ref into a redacted SourceSnapshot.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	data, err := a.reader.ReadFile(ctx, ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("fetching toml %s: %w", ref.Location, err)
	}

	var root map[string]any
	if _, err := toml.Decode(string(data), &root); err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("parsing toml %s: %w", ref.Location, err)
	}

	vars := make(map[string]contract.VarEntry)
	if ref.Selector != "" {
		tbl, ok := findTableByDotPath(root, ref.Selector)
		if !ok {
			return contract.SourceSnapshot{}, fmt.Errorf("toml %s: path %q not found", ref.Location, ref.Selector)
		}
		extractTableScalars(tbl, ref.Location, ref.Selector, vars)
	} else {
		extractDefaults(root, ref.Location, vars)
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func findTableByDotPath(root map[string]any, dotPath string) (map[string]any, bool) {
	cur := root
	for _, seg := range strings.Split(dotPath, ".") {
		trimmed := strings.TrimSpace(seg)
		if trimmed == "" {
			continue
		}
		next, ok := cur[trimmed]
		if !ok {
			return nil, false
		}
		tbl, isMap := next.(map[string]any)
		if !isMap {
			return nil, false
		}
		cur = tbl
	}
	return cur, true
}

func extractDefaults(root map[string]any, path string, dst map[string]contract.VarEntry) {
	foundSection := false
	for _, section := range defaultEnvSections {
		raw, exists := root[section]
		if !exists {
			continue
		}
		tbl, isMap := raw.(map[string]any)
		if !isMap {
			continue
		}
		foundSection = true
		extractTableScalars(tbl, path, section, dst)
	}

	if !foundSection {
		extractTableScalars(root, path, "", dst)
	}
}

func extractTableScalars(tbl map[string]any, path, section string, dst map[string]contract.VarEntry) {
	for rawKey, rawVal := range tbl {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		strVal, ok := formatScalar(rawVal)
		if !ok {
			continue
		}

		var meta map[string]string
		if section != "" {
			meta = map[string]string{"section": section}
		}

		dst[key] = contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(strVal),
			HasValue:   true,
			SourcePath: path,
			Metadata:   meta,
		}
	}
}

func formatScalar(val any) (string, bool) {
	switch v := val.(type) {
	case string:
		return v, true
	case int64:
		return strconv.FormatInt(v, 10), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(v), true
	case time.Time:
		return v.Format(time.RFC3339), true
	default:
		return "", false
	}
}
