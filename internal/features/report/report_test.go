package report_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleFindings() []contract.Finding {
	return []contract.Finding{
		{
			RuleID:   "ENVLENS004",
			Key:      "PORT",
			Severity: contract.SeverityError,
			Message:  "expected an integer value",
			Source:   ".env",
			File:     ".env",
			Line:     3,
		},
		{
			RuleID:   "ENVLENS003",
			Key:      "LEGACY_KEY",
			Severity: contract.SeverityWarning,
			Message:  "variable is deprecated: use NEW_KEY",
			Source:   ".env",
			File:     ".env",
			Line:     7,
		},
	}
}

func TestNewFormatter_ShouldRenderTerminalJSONAndSARIF(t *testing.T) {
	rep := report.NewReport("check", []string{".env"}, sampleFindings())

	t.Run("should render terminal output", func(t *testing.T) {
		// Arrange
		f, err := report.NewFormatter("terminal")
		require.NoError(t, err)
		var buf bytes.Buffer

		// Act
		err = f.Render(&buf, rep)

		// Assert
		require.NoError(t, err)
		out := buf.String()
		assert.Contains(t, out, "ENVLENS004")
		assert.Contains(t, out, "PORT")
		assert.Contains(t, out, ".env:3")
		assert.Contains(t, out, "1 errors, 1 warnings")
	})

	t.Run("should render valid JSON output", func(t *testing.T) {
		// Arrange
		f, err := report.NewFormatter("json")
		require.NoError(t, err)
		var buf bytes.Buffer

		// Act
		err = f.Render(&buf, rep)

		// Assert
		require.NoError(t, err)
		var decoded report.Report
		require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))
		assert.Equal(t, "check", decoded.Operation)
		assert.Equal(t, 1, decoded.Summary.Errors)
		assert.Equal(t, 1, decoded.Summary.Warnings)
		require.Len(t, decoded.Findings, 2)
	})

	t.Run("should render valid SARIF 2.1.0 output with physical locations", func(t *testing.T) {
		// Arrange
		f, err := report.NewFormatter("sarif")
		require.NoError(t, err)
		var buf bytes.Buffer

		// Act
		err = f.Render(&buf, rep)

		// Assert
		require.NoError(t, err)
		var doc map[string]any
		require.NoError(t, json.Unmarshal(buf.Bytes(), &doc))
		assert.Equal(t, "2.1.0", doc["version"])

		runs := doc["runs"].([]any)
		require.Len(t, runs, 1)
		run := runs[0].(map[string]any)
		results := run["results"].([]any)
		require.Len(t, results, 2)

		first := results[0].(map[string]any)
		assert.Equal(t, "ENVLENS004", first["ruleId"])
		assert.Equal(t, "error", first["level"])
		locs := first["locations"].([]any)
		phys := locs[0].(map[string]any)["physicalLocation"].(map[string]any)
		assert.Equal(t, ".env", phys["artifactLocation"].(map[string]any)["uri"])
		assert.Equal(t, float64(3), phys["region"].(map[string]any)["startLine"])
	})

	t.Run("should reject unknown format", func(t *testing.T) {
		_, err := report.NewFormatter("xml")
		require.Error(t, err)
	})
}

func TestExitCode_ShouldReturnZeroOneOrFailOnWarn(t *testing.T) {
	// Arrange
	clean := []contract.Finding{}
	warnOnly := []contract.Finding{{Severity: contract.SeverityWarning}}
	withError := []contract.Finding{{Severity: contract.SeverityError}}

	// Act & Assert
	assert.Equal(t, report.ExitOK, report.ExitCode(clean, false))
	assert.Equal(t, report.ExitOK, report.ExitCode(warnOnly, false))
	assert.Equal(t, report.ExitViolation, report.ExitCode(warnOnly, true))
	assert.Equal(t, report.ExitViolation, report.ExitCode(withError, false))
}
