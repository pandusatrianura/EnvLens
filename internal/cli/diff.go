package cli

import (
	"fmt"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/diff"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/pandusatrianura/envlens/internal/platform/logger"
	"github.com/spf13/cobra"
)

func newDiffCommand(deps Dependencies) *cobra.Command {
	var (
		format       string
		keysOnly     bool
		strictValues bool
		failOnWarn   bool
	)

	cmd := &cobra.Command{
		Use:   "diff <sourceA> <sourceB>",
		Short: "Compare two configuration sources for key or value drift",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			start := time.Now()
			corrID := logger.NewCorrelationID()
			ctx := cmd.Context()
			sourceA, sourceB := args[0], args[1]

			deps.Logger.Info("starting cross-source diff",
				"correlationId", corrID,
				"operation", "diff",
				"sourceA", sourceA,
				"sourceB", sourceB,
			)

			formatter, err := report.NewFormatter(format)
			if err != nil {
				return err
			}

			snapA, err := deps.Registry.Fetch(ctx, sourceA)
			if err != nil {
				return fmt.Errorf("fetching left source %s: %w", sourceA, err)
			}
			snapB, err := deps.Registry.Fetch(ctx, sourceB)
			if err != nil {
				return fmt.Errorf("fetching right source %s: %w", sourceB, err)
			}

			res := diff.Compare(snapA, snapB,
				diff.WithKeysOnly(keysOnly),
				diff.WithStrictValues(strictValues),
			)
			findings := res.ToFindings()
			rep := report.NewReport("diff", []string{sourceA, sourceB}, findings)

			if renderErr := formatter.Render(deps.Stdout, rep); renderErr != nil {
				return fmt.Errorf("rendering diff report: %w", renderErr)
			}

			code := report.ExitCode(findings, failOnWarn)
			deps.Logger.Info("completed cross-source diff",
				"correlationId", corrID,
				"operation", "diff",
				"driftCount", len(findings),
				"exitCode", code,
				"durationMs", time.Since(start).Milliseconds(),
			)

			if code != report.ExitOK {
				return &exitError{code: code}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&format, "format", "f", "terminal", "Output format: terminal, json, sarif")
	cmd.Flags().BoolVar(&keysOnly, "keys-only", false, "Compare key presence only without comparing value fingerprints")
	cmd.Flags().BoolVar(&strictValues, "strict-values", false, "Treat value differences as errors instead of warnings")
	cmd.Flags().BoolVar(&failOnWarn, "fail-on-warn", false, "Exit with code 1 when warnings are present")
	return cmd
}
