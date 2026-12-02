package report

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

const sarifSchemaURI = "https://json.schemastore.org/sarif-2.1.0.json"

// SARIFFormatter renders findings in SARIF v2.1.0 format for GitHub Code Scanning.
type SARIFFormatter struct{}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name  string      `json:"name"`
	Rules []sarifRule `json:"rules,omitempty"`
}

type sarifRule struct {
	ID               string       `json:"id"`
	ShortDescription sarifMessage `json:"shortDescription"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	Level     string          `json:"level"`
	Message   sarifMessage    `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           *sarifRegion          `json:"region,omitempty"`
}

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
}

// Render writes a SARIF v2.1.0 document representing rep.Findings to w.
func (SARIFFormatter) Render(w io.Writer, rep Report) error {
	ruleSet := make(map[string]sarifRule)
	results := make([]sarifResult, 0, len(rep.Findings))

	for _, f := range rep.Findings {
		if _, exists := ruleSet[f.RuleID]; !exists {
			ruleSet[f.RuleID] = sarifRule{
				ID:               f.RuleID,
				ShortDescription: sarifMessage{Text: f.RuleID},
			}
		}

		res := sarifResult{
			RuleID:  f.RuleID,
			Level:   toSARIFLevel(f.Severity),
			Message: sarifMessage{Text: fmt.Sprintf("%s: %s", f.Key, f.Message)},
		}

		if f.File != "" {
			loc := sarifLocation{
				PhysicalLocation: sarifPhysicalLocation{
					ArtifactLocation: sarifArtifactLocation{
						URI: filepath.ToSlash(f.File),
					},
				},
			}
			if f.Line > 0 {
				loc.PhysicalLocation.Region = &sarifRegion{StartLine: f.Line}
			}
			res.Locations = []sarifLocation{loc}
		}

		results = append(results, res)
	}

	ruleIDs := make([]string, 0, len(ruleSet))
	for id := range ruleSet {
		ruleIDs = append(ruleIDs, id)
	}
	sort.Strings(ruleIDs)

	rules := make([]sarifRule, 0, len(ruleIDs))
	for _, id := range ruleIDs {
		rules = append(rules, ruleSet[id])
	}

	doc := sarifLog{
		Schema:  sarifSchemaURI,
		Version: "2.1.0",
		Runs: []sarifRun{
			{
				Tool: sarifTool{
					Driver: sarifDriver{
						Name:  "EnvLens",
						Rules: rules,
					},
				},
				Results: results,
			},
		},
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

func toSARIFLevel(sev contract.Severity) string {
	switch sev {
	case contract.SeverityError:
		return "error"
	case contract.SeverityWarning:
		return "warning"
	default:
		return "note"
	}
}
