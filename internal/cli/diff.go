package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/diff"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/pandusatrianura/envlens/internal/platform/logger"
	"github.com/spf13/cobra"
)

func newDiffCommand(deps Dependencies) *cobra.Command {
	var (
		contractPath string
		format       string
		keysOnly     bool
		strictValues bool
		failOnWarn   bool
		ignoreKeys   []string
	)

	cmd := &cobra.Command{
		Use:   "diff [sourceA sourceB]",
		Short: "Compare configuration sources for key or value drift",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 || len(args) == 2 {
				return nil
			}
			return fmt.Errorf("accepts 0 or 2 arguments, received %d", len(args))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			start := time.Now()
			corrID := logger.NewCorrelationID()
			ctx := cmd.Context()

			formatter, err := report.NewFormatter(format)
			if err != nil {
				return err
			}

			contractChanged := cmd.Flags().Changed("contract")
			targetSources, diffCfg, err := resolveDiffConfig(ctx, deps, contractPath, args, contractChanged)
			if err != nil {
				deps.Logger.Error("failed to resolve diff sources",
					"correlationId", corrID,
					"operation", "diff",
					"error", err,
					"durationMs", time.Since(start).Milliseconds(),
				)
				return err
			}

			deps.Logger.Info("starting cross-source diff",
				"correlationId", corrID,
				"operation", "diff",
				"sources", targetSources,
			)

			allFindings, err := compareDiffSources(ctx, deps, targetSources, diffCfg, ignoreKeys, keysOnly, strictValues)
			if err != nil {
				deps.Logger.Error("cross-source diff failed",
					"correlationId", corrID,
					"operation", "diff",
					"error", err,
					"durationMs", time.Since(start).Milliseconds(),
				)
				return err
			}

			rep := report.NewReport("diff", targetSources, allFindings)
			if renderErr := formatter.Render(deps.Stdout, rep); renderErr != nil {
				deps.Logger.Error("failed to render diff report",
					"correlationId", corrID,
					"operation", "diff",
					"error", renderErr,
					"durationMs", time.Since(start).Milliseconds(),
				)
				return fmt.Errorf("rendering diff report: %w", renderErr)
			}

			code := report.ExitCode(allFindings, failOnWarn)
			deps.Logger.Info("completed cross-source diff",
				"correlationId", corrID,
				"operation", "diff",
				"driftCount", len(allFindings),
				"exitCode", code,
				"durationMs", time.Since(start).Milliseconds(),
			)

			if code != report.ExitOK {
				return &exitError{code: code}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&contractPath, "contract", "c", "envlens.yaml", "Path to envlens.yaml contract (used when no source arguments are provided)")
	cmd.Flags().StringVarP(&format, "format", "f", "terminal", "Output format: terminal, json, sarif")
	cmd.Flags().BoolVar(&keysOnly, "keys-only", false, "Compare key presence only without comparing value fingerprints")
	cmd.Flags().BoolVar(&strictValues, "strict-values", false, "Treat value differences as errors instead of warnings")
	cmd.Flags().BoolVar(&failOnWarn, "fail-on-warn", false, "Exit with code 1 when warnings are present")
	cmd.Flags().StringSliceVar(&ignoreKeys, "ignore-keys", nil, "Comma-separated variable keys to exclude from diff comparison")
	return cmd
}

func resolveDiffConfig(
	ctx context.Context,
	deps Dependencies,
	contractPath string,
	args []string,
	contractChanged bool,
) ([]string, *contract.DiffConfig, error) {
	if len(args) == 2 && !contractChanged {
		return args, nil, nil
	}

	rawContract, err := deps.FileReader.ReadFile(ctx, contractPath)
	if err != nil {
		return nil, nil, fmt.Errorf("reading contract %s: %w", contractPath, err)
	}

	schema, err := contract.ParseBytes(rawContract)
	if err != nil {
		return nil, nil, fmt.Errorf("parsing contract %s: %w", contractPath, err)
	}

	if len(args) == 2 {
		return args, schema.Diff, nil
	}

	if len(schema.Sources) < 2 {
		return nil, nil, fmt.Errorf("contract %s requires at least 2 sources for diff, found %d", contractPath, len(schema.Sources))
	}

	return schema.Sources, schema.Diff, nil
}

func compareDiffSources(
	ctx context.Context,
	deps Dependencies,
	targetSources []string,
	diffCfg *contract.DiffConfig,
	cliIgnoreKeys []string,
	keysOnly bool,
	strictValues bool,
) ([]contract.Finding, error) {
	snapshots := make([]contract.SourceSnapshot, 0, len(targetSources))
	for _, src := range targetSources {
		snap, err := deps.Registry.Fetch(ctx, src)
		if err != nil {
			return nil, fmt.Errorf("fetching source %s: %w", src, err)
		}
		snapshots = append(snapshots, snap)
	}

	allFindings := make([]contract.Finding, 0)
	for i := 1; i < len(snapshots); i++ {
		pairIgnore := mergeIgnoreKeys(cliIgnoreKeys, diffCfg, targetSources[0], targetSources[i])
		res := diff.Compare(snapshots[0], snapshots[i],
			diff.WithKeysOnly(keysOnly),
			diff.WithStrictValues(strictValues),
			diff.WithIgnoreKeys(pairIgnore),
		)
		allFindings = append(allFindings, res.ToFindings()...)
	}
	return allFindings, nil
}

func mergeIgnoreKeys(cliIgnore []string, diffCfg *contract.DiffConfig, leftSource, rightSource string) []string {
	merged := make([]string, 0, len(cliIgnore))
	merged = append(merged, cliIgnore...)
	if diffCfg == nil {
		return merged
	}
	merged = append(merged, diffCfg.Ignore...)
	merged = append(merged, diffCfg.IgnoreBySource[leftSource]...)
	merged = append(merged, diffCfg.IgnoreBySource[rightSource]...)
	return merged
}
