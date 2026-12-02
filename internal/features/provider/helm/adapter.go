package helm

import (
	"context"
	"fmt"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/yamlutil"
	"gopkg.in/yaml.v3"
)

var defaultEnvSections = []string{"env", "envVars", "environment", "secrets", "config"}

// Adapter extracts environment variables from Helm values.yaml and Kubernetes ConfigMap/Secret manifests.
type Adapter struct {
	reader provider.FileReader
}

// NewAdapter constructs a helm Adapter using the provided FileReader.
func NewAdapter(reader provider.FileReader) *Adapter {
	if reader == nil {
		reader = provider.OSFileReader{}
	}
	return &Adapter{reader: reader}
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "helm"
}

// Fetch parses a Helm values.yaml or Kubernetes manifest and extracts variables.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	data, err := a.reader.ReadFile(ctx, ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("fetching helm %s: %w", ref.Location, err)
	}

	root, err := yamlutil.ParseRoot(ref.Location, data)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	vars := make(map[string]contract.VarEntry)

	if ref.Selector != "" {
		target, ok := yamlutil.FindByDotPath(root, ref.Selector)
		if !ok {
			return contract.SourceSnapshot{}, fmt.Errorf("helm %s: path %q not found", ref.Location, ref.Selector)
		}
		extractNode(target, ref.Location, ref.Selector, vars)
	} else {
		extractDefaults(root, ref.Location, vars)
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

func extractDefaults(root *yaml.Node, path string, dst map[string]contract.VarEntry) {
	if kindNode, ok := yamlutil.FindMapValue(root, "kind"); ok &&
		(kindNode.Value == "ConfigMap" || kindNode.Value == "Secret") {
		for _, section := range []string{"data", "stringData"} {
			if node, found := yamlutil.FindMapValue(root, section); found {
				extractNode(node, path, section, dst)
			}
		}
		return
	}

	for _, section := range defaultEnvSections {
		if node, found := yamlutil.FindMapValue(root, section); found {
			extractNode(node, path, section, dst)
		}
	}
}

func extractNode(node *yaml.Node, path, section string, dst map[string]contract.VarEntry) {
	meta := map[string]string{"section": section}
	switch node.Kind {
	case yaml.MappingNode:
		yamlutil.ExtractMappingVars(node, path, meta, dst)
	case yaml.SequenceNode:
		yamlutil.ExtractK8sEnvListVars(node, path, meta, dst)
	}
}
