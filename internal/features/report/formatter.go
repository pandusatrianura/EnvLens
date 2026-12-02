package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
)

const (
	// ExitOK indicates zero blocking violations.
	ExitOK = 0
	// ExitViolation indicates validation or drift violations were detected.
	ExitViolation = 1
	// ExitRuntimeError indicates invalid CLI arguments, schema errors, or adapter failures.
	ExitRuntimeError = 2
)

// Format identifies a supported output renderer.
type Format string

const (
	FormatTerminal Format = "terminal"
	FormatJSON     Format = "json"
	FormatSARIF    Format = "sarif"
)

// Summary aggregates finding counts by severity.
type Summary struct {
	Total    int `json:"total"`
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Infos    int `json:"infos"`
}

// Report is the unified payload rendered by all formatters.
type Report struct {
	Operation string             `json:"operation"`
	Targets   []string           `json:"targets"`
	Findings  []contract.Finding `json:"findings"`
	Summary   Summary            `json:"summary"`
}

// Formatter renders a Report to an io.Writer.
type Formatter interface {
	Render(w io.Writer, rep Report) error
}

// NewReport constructs a Report with computed severity counts.
func NewReport(operation string, targets []string, findings []contract.Finding) Report {
	if findings == nil {
		findings = []contract.Finding{}
	}
	if targets == nil {
		targets = []string{}
	}

	var sum Summary
	sum.Total = len(findings)
	for _, f := range findings {
		switch f.Severity {
		case contract.SeverityError:
			sum.Errors++
		case contract.SeverityWarning:
			sum.Warnings++
		default:
			sum.Infos++
		}
	}

	return Report{
		Operation: operation,
		Targets:   targets,
		Findings:  findings,
		Summary:   sum,
	}
}

// ExitCode computes the CI exit status from findings.
func ExitCode(findings []contract.Finding, failOnWarn bool) int {
	for _, f := range findings {
		if f.Severity == contract.SeverityError {
			return ExitViolation
		}
		if failOnWarn && f.Severity == contract.SeverityWarning {
			return ExitViolation
		}
	}
	return ExitOK
}

// NewFormatter selects the Formatter implementation matching format.
func NewFormatter(format string) (Formatter, error) {
	switch Format(strings.ToLower(strings.TrimSpace(format))) {
	case "", FormatTerminal:
		return TerminalFormatter{}, nil
	case FormatJSON:
		return JSONFormatter{}, nil
	case FormatSARIF:
		return SARIFFormatter{}, nil
	default:
		return nil, fmt.Errorf("unsupported output format %q: expected terminal, json, or sarif", format)
	}
}
