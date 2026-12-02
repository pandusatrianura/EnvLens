package yamlutil

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"gopkg.in/yaml.v3"
)

// ParseRoot parses YAML bytes into the root content yaml.Node.
func ParseRoot(path string, data []byte) (*yaml.Node, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("YAML file %s is empty", path)
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing YAML %s: %w", path, err)
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, fmt.Errorf("YAML file %s has no document content", path)
	}
	return doc.Content[0], nil
}

// UnwrapAlias resolves YAML alias nodes up to a bounded depth.
func UnwrapAlias(node *yaml.Node) *yaml.Node {
	cur := node
	for i := 0; i < 8 && cur != nil && cur.Kind == yaml.AliasNode; i++ {
		cur = cur.Alias
	}
	return cur
}

// FindMapValue looks up key in a MappingNode and returns its value node.
func FindMapValue(node *yaml.Node, key string) (*yaml.Node, bool) {
	node = UnwrapAlias(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return UnwrapAlias(node.Content[i+1]), true
		}
	}
	return nil, false
}

// FindByDotPath traverses a dot-separated path (e.g. "app.env") in a MappingNode.
func FindByDotPath(root *yaml.Node, dotPath string) (*yaml.Node, bool) {
	cur := root
	for _, seg := range strings.Split(dotPath, ".") {
		trimmed := strings.TrimSpace(seg)
		if trimmed == "" {
			continue
		}
		next, ok := FindMapValue(cur, trimmed)
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

// IsTemplatedOrInterpolated reports whether a scalar value is a shell interpolation (${...})
// or Go/Helm template ({{ ... }}).
func IsTemplatedOrInterpolated(val string) (isInterp bool, isTemplate bool) {
	trimmed := strings.TrimSpace(val)
	if strings.Contains(trimmed, "{{") && strings.Contains(trimmed, "}}") {
		return false, true
	}
	if strings.HasPrefix(trimmed, "${") && strings.HasSuffix(trimmed, "}") {
		return true, false
	}
	return false, false
}

// BuildVarEntry creates a contract.VarEntry, marking interpolated/templated placeholders as HasValue=false.
func BuildVarEntry(key, rawVal, path string, line int, hasLiteral bool, baseMeta map[string]string) contract.VarEntry {
	meta := make(map[string]string, len(baseMeta)+1)
	for k, v := range baseMeta {
		meta[k] = v
	}

	if !hasLiteral {
		return contract.VarEntry{
			Key:        key,
			HasValue:   false,
			SourcePath: path,
			Line:       line,
			Metadata:   meta,
		}
	}

	isInterp, isTmpl := IsTemplatedOrInterpolated(rawVal)
	if isInterp {
		meta["interpolated"] = "true"
		return contract.VarEntry{
			Key:        key,
			HasValue:   false,
			SourcePath: path,
			Line:       line,
			Metadata:   meta,
		}
	}
	if isTmpl {
		meta["templated"] = "true"
		return contract.VarEntry{
			Key:        key,
			HasValue:   false,
			SourcePath: path,
			Line:       line,
			Metadata:   meta,
		}
	}

	return contract.VarEntry{
		Key:        key,
		Value:      contract.NewSecretValue(rawVal),
		HasValue:   true,
		SourcePath: path,
		Line:       line,
		Metadata:   meta,
	}
}

// ExtractMappingVars extracts scalar entries from a YAML MappingNode into dst.
func ExtractMappingVars(node *yaml.Node, path string, baseMeta map[string]string, dst map[string]contract.VarEntry) {
	node = UnwrapAlias(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		kNode := UnwrapAlias(node.Content[i])
		vNode := UnwrapAlias(node.Content[i+1])
		if kNode == nil || vNode == nil {
			continue
		}
		key := strings.TrimSpace(kNode.Value)
		if key == "" || vNode.Kind != yaml.ScalarNode {
			continue
		}
		hasVal := vNode.Tag != "!!null"
		dst[key] = BuildVarEntry(key, vNode.Value, path, kNode.Line, hasVal, baseMeta)
	}
}

// ExtractK8sEnvListVars extracts Kubernetes-style `- name: KEY / value: VAL` entries into dst.
func ExtractK8sEnvListVars(node *yaml.Node, path string, baseMeta map[string]string, dst map[string]contract.VarEntry) {
	node = UnwrapAlias(node)
	if node == nil || node.Kind != yaml.SequenceNode {
		return
	}
	for _, rawItem := range node.Content {
		item := UnwrapAlias(rawItem)
		if item == nil || item.Kind != yaml.MappingNode {
			continue
		}
		nameNode, hasName := FindMapValue(item, "name")
		if !hasName || strings.TrimSpace(nameNode.Value) == "" {
			continue
		}
		key := strings.TrimSpace(nameNode.Value)
		valNode, hasValNode := FindMapValue(item, "value")
		if !hasValNode || valNode.Kind != yaml.ScalarNode || valNode.Tag == "!!null" {
			dst[key] = BuildVarEntry(key, "", path, nameNode.Line, false, baseMeta)
			continue
		}
		dst[key] = BuildVarEntry(key, valNode.Value, path, nameNode.Line, true, baseMeta)
	}
}
