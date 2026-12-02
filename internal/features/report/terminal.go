package report

import (
	"fmt"
	"io"
	"strings"
)

// TerminalFormatter renders human-readable findings and summary lines.
type TerminalFormatter struct{}

// Render writes a concise, CI-friendly summary of findings to w.
func (TerminalFormatter) Render(w io.Writer, rep Report) error {
	if len(rep.Findings) == 0 {
		_, err := fmt.Fprintf(w, "OK (%s): 0 issues across %s\n", rep.Operation, strings.Join(rep.Targets, ", "))
		return err
	}

	for _, f := range rep.Findings {
		loc := f.Source
		if f.File != "" {
			loc = f.File
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			}
		}

		sev := strings.ToUpper(string(f.Severity))
		if loc != "" {
			if _, err := fmt.Fprintf(w, "[%s] %s %s (%s): %s\n", sev, f.RuleID, f.Key, loc, f.Message); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "[%s] %s %s: %s\n", sev, f.RuleID, f.Key, f.Message); err != nil {
				return err
			}
		}
	}

	_, err := fmt.Fprintf(w, "\nSummary (%s): %d errors, %d warnings, %d info\n",
		rep.Operation, rep.Summary.Errors, rep.Summary.Warnings, rep.Summary.Infos)
	return err
}
