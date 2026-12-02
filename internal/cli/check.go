package cli

import (
	"fmt"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/pandusatrianura/envlens/internal/features/validator"
	"github.com/pandusatrianura/envlens/internal/platform/logger"
	"github.com/spf13/cobra"
)

func newCheckCommand(deps Dependencies) *cobra.Command {
	var (
		contractPath string
		sources      []string
		format       string
		failOnWarn   bool
	)

	cmd := &cobra.Command{
		Use:   "check",
		Short: "Validate one or more config sources against envlens.yaml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			start := time.Now()
			corrID := logger.NewCorrelationID()
			ctx := cmd.Context()

			formatter, err := report.NewFormatter(format)
			if err != nil {
				return err
			}

			rawContract, err := deps.FileReader.ReadFile(ctx, contractPath)
			if err != nil {
				return fmt.Errorf("reading contract %s: %w", contractPath, err)
			}

			schema, err := contract.ParseBytes(rawContract)
			if err != nil {
				return fmt.Errorf("parsing contract %s: %w", contractPath, err)
			}

			targetSources := sources
			if len(targetSources) == 0 {
				targetSources = schema.Sources
			}
			if len(targetSources) == 0 {
				targetSources = []string{".env"}
			}

			deps.Logger.Info("starting contract check",
				"correlationId", corrID,
				"operation", "check",
				"contract", contractPath,
				"sourceCount", len(targetSources),
			)

			var allFindings []contract.Finding
			for _, src := range targetSources {
				snap, fetchErr := deps.Registry.Fetch(ctx, src)
				if fetchErr != nil {
					return fmt.Errorf("fetching source %s: %w", src, fetchErr)
				}
				allFindings = append(allFindings, validator.Validate(schema, snap)...)
			}

			rep := report.NewReport("check", targetSources, allFindings)
			if renderErr := formatter.Render(deps.Stdout, rep); renderErr != nil {
				return fmt.Errorf("rendering report: %w", renderErr)
			}

			code := report.ExitCode(allFindings, failOnWarn)
			deps.Logger.Info("completed contract check",
				"correlationId", corrID,
				"operation", "check",
				"errors", rep.Summary.Errors,
				"warnings", rep.Summary.Warnings,
				"exitCode", code,
				"durationMs", time.Since(start).Milliseconds(),
			)

			if code != report.ExitOK {
				return &exitError{code: code}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&contractPath, "contract", "c", "envlens.yaml", "Path to envlens.yaml schema contract")
	cmd.Flags().StringSliceVarP(&sources, "source", "s", nil, "Config source(s) to validate (defaults to .env)")
	cmd.Flags().StringVarP(&format, "format", "f", "terminal", "Output format: terminal, json, sarif")
	cmd.Flags().BoolVar(&failOnWarn, "fail-on-warn", false, "Exit with code 1 when warnings are present")
	return cmd
}
