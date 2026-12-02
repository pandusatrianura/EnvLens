package compose

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/dotenv"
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

		svcVars := make(map[string]contract.VarEntry)
		if envFileNode, hasEnvFile := yamlutil.FindMapValue(svcNode, "env_file"); hasEnvFile {
			if err := a.loadServiceEnvFiles(ctx, envFileNode, ref.Location, svcName, svcVars); err != nil {
				return contract.SourceSnapshot{}, err
			}
		}

		if envNode, hasEnv := yamlutil.FindMapValue(svcNode, "environment"); hasEnv {
			extractServiceEnv(envNode, ref.Location, svcName, svcVars)
		}

		for k, entry := range svcVars {
			if err := mergeComposeEntry(vars, ref.Location, k, entry); err != nil {
				return contract.SourceSnapshot{}, err
			}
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

type envFileSpec struct {
	Path     string
	Required bool
}

func (a *Adapter) loadServiceEnvFiles(
	ctx context.Context,
	envFileNode *yaml.Node,
	composePath, svcName string,
	dst map[string]contract.VarEntry,
) error {
	specs, err := parseEnvFileSpecs(envFileNode, composePath)
	if err != nil {
		return err
	}

	for _, spec := range specs {
		resolved, err := resolveEnvFilePath(composePath, spec.Path)
		if err != nil {
			return err
		}

		raw, err := a.reader.ReadFile(ctx, resolved)
		if err != nil {
			if !spec.Required && errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("compose %s service %s env_file %s: %w", composePath, svcName, resolved, err)
		}

		parsed, err := dotenv.ParseBytes(resolved, raw)
		if err != nil {
			return fmt.Errorf("compose %s service %s env_file %s: %w", composePath, svcName, resolved, err)
		}

		for k, entry := range parsed {
			if entry.Metadata == nil {
				entry.Metadata = make(map[string]string)
			}
			entry.Metadata["service"] = svcName
			dst[k] = entry
		}
	}

	return nil
}

func parseEnvFileSpecs(node *yaml.Node, composePath string) ([]envFileSpec, error) {
	node = yamlutil.UnwrapAlias(node)
	if node == nil {
		return nil, nil
	}
	switch node.Kind {
	case yaml.ScalarNode:
		p := strings.TrimSpace(node.Value)
		if p == "" {
			return nil, nil
		}
		return []envFileSpec{{Path: p, Required: true}}, nil
	case yaml.SequenceNode:
		specs := make([]envFileSpec, 0, len(node.Content))
		for _, rawItem := range node.Content {
			item := yamlutil.UnwrapAlias(rawItem)
			if item == nil {
				continue
			}
			switch item.Kind {
			case yaml.ScalarNode:
				p := strings.TrimSpace(item.Value)
				if p != "" {
					specs = append(specs, envFileSpec{Path: p, Required: true})
				}
			case yaml.MappingNode:
				pathNode, ok := yamlutil.FindMapValue(item, "path")
				if !ok || strings.TrimSpace(pathNode.Value) == "" {
					return nil, fmt.Errorf("compose %s: env_file object entry missing path", composePath)
				}
				required := true
				if reqNode, hasReq := yamlutil.FindMapValue(item, "required"); hasReq {
					required = !strings.EqualFold(strings.TrimSpace(reqNode.Value), "false")
				}
				specs = append(specs, envFileSpec{
					Path:     strings.TrimSpace(pathNode.Value),
					Required: required,
				})
			}
		}
		return specs, nil
	default:
		return nil, nil
	}
}

func resolveEnvFilePath(composePath, rawEnvPath string) (string, error) {
	if filepath.IsAbs(rawEnvPath) || filepath.VolumeName(rawEnvPath) != "" || hasDrivePrefix(rawEnvPath) ||
		strings.HasPrefix(rawEnvPath, "/") || strings.HasPrefix(rawEnvPath, `\`) {
		return "", fmt.Errorf("compose %s: absolute env_file path %q is not allowed", composePath, rawEnvPath)
	}

	baseDir := path.Dir(filepath.ToSlash(composePath))
	cleaned := path.Clean(path.Join(baseDir, filepath.ToSlash(rawEnvPath)))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("compose %s: env_file path %q escapes project directory", composePath, rawEnvPath)
	}
	return cleaned, nil
}

func hasDrivePrefix(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	return (p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')
}

func extractServiceEnv(envNode *yaml.Node, path, svcName string, dst map[string]contract.VarEntry) {
	meta := map[string]string{"service": svcName}

	switch envNode.Kind {
	case yaml.MappingNode:
		yamlutil.ExtractMappingVars(envNode, path, meta, dst)
	case yaml.SequenceNode:
		for _, rawItem := range envNode.Content {
			item := yamlutil.UnwrapAlias(rawItem)
			if item == nil || item.Kind != yaml.ScalarNode {
				continue
			}
			raw := strings.TrimSpace(item.Value)
			if raw == "" {
				continue
			}
			if eqIdx := strings.IndexByte(raw, '='); eqIdx > 0 {
				key := strings.TrimSpace(raw[:eqIdx])
				val := raw[eqIdx+1:]
				dst[key] = yamlutil.BuildVarEntry(key, val, path, item.Line, true, meta)
			} else {
				dst[raw] = yamlutil.BuildVarEntry(raw, "", path, item.Line, false, meta)
			}
		}
	}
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
