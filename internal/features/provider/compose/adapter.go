package compose

import (
	"context"
	"fmt"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/yamlutil"
	"gopkg.in/yaml.v3"
)

// Adapter extracts service environment variables from docker-compose YAML files.
type Adapter struct {
	reader provider.FileReader
}

// NewAdapter constructs a compose Adapter using the provided FileReader.
func NewAdapter(reader provider.FileReader) *Adapter {
	if reader == nil {
		reader = provider.OSFileReader{}
	}
	return &Adapter{reader: reader}
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "compose"
}

// Fetch reads a docker-compose file and extracts environment variables across
// all services or the service specified by ref.Selector.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	data, err := a.reader.ReadFile(ctx, ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("fetching compose %s: %w", ref.Location, err)
	}

	root, err := yamlutil.ParseRoot(ref.Location, data)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	servicesNode, ok := yamlutil.FindMapValue(root, "services")
	if !ok || servicesNode.Kind != yaml.MappingNode {
		return contract.SourceSnapshot{}, fmt.Errorf("compose %s: missing services mapping", ref.Location)
	}

	vars := make(map[string]contract.VarEntry)
	matchedService := false

	for i := 0; i+1 < len(servicesNode.Content); i += 2 {
		svcName := servicesNode.Content[i].Value
		svcNode := servicesNode.Content[i+1]

		if ref.Selector != "" && svcName != ref.Selector {
			continue
		}
		matchedService = true

		envNode, hasEnv := yamlutil.FindMapValue(svcNode, "environment")
		if !hasEnv {
			continue
		}

		if err := extractServiceEnv(envNode, ref.Location, svcName, vars); err != nil {
			return contract.SourceSnapshot{}, err
		}
	}

	if ref.Selector != "" && !matchedService {
		return contract.SourceSnapshot{}, fmt.Errorf("compose %s: service %q not found", ref.Location, ref.Selector)
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func extractServiceEnv(envNode *yaml.Node, path, svcName string, dst map[string]contract.VarEntry) error {
	meta := map[string]string{"service": svcName}

	switch envNode.Kind {
	case yaml.MappingNode:
		parsed := make(map[string]contract.VarEntry)
		yamlutil.ExtractMappingVars(envNode, path, meta, parsed)
		for k, entry := range parsed {
			if err := mergeComposeEntry(dst, path, k, entry); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, item := range envNode.Content {
			if item.Kind != yaml.ScalarNode {
				continue
			}
			raw := strings.TrimSpace(item.Value)
			if raw == "" {
				continue
			}
			var key string
			var entry contract.VarEntry
			if eqIdx := strings.IndexByte(raw, '='); eqIdx > 0 {
				key = strings.TrimSpace(raw[:eqIdx])
				val := raw[eqIdx+1:]
				entry = yamlutil.BuildVarEntry(key, val, path, item.Line, true, meta)
			} else {
				key = raw
				entry = yamlutil.BuildVarEntry(raw, "", path, item.Line, false, meta)
			}
			if err := mergeComposeEntry(dst, path, key, entry); err != nil {
				return err
			}
		}
	}
	return nil
}

func mergeComposeEntry(dst map[string]contract.VarEntry, path, key string, entry contract.VarEntry) error {
	existing, exists := dst[key]
	if !exists {
		dst[key] = entry
		return nil
	}
	if existing.HasValue == entry.HasValue && existing.Value.Fingerprint() == entry.Value.Fingerprint() {
		existing.Metadata["service"] = existing.Metadata["service"] + "," + entry.Metadata["service"]
		dst[key] = existing
		return nil
	}
	return fmt.Errorf(
		"compose %s: conflicting definitions for %q across services (%s vs %s); use compose://%s#<service>",
		path, key, existing.Metadata["service"], entry.Metadata["service"], path,
	)
}
