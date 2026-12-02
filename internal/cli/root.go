package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/pandusatrianura/envlens/internal/platform/logger"
	"github.com/spf13/cobra"
)

// FileWriter abstracts file creation so CLI commands stay testable without disk I/O.
type FileWriter interface {
	WriteFile(ctx context.Context, path string, data []byte) error
}

// OSFileWriter writes files to the local filesystem with restrictive 0600 permissions.
type OSFileWriter struct{}

// WriteFile writes data to path while respecting context cancellation.
func (OSFileWriter) WriteFile(ctx context.Context, path string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context cancelled before writing %s: %w", path, err)
	}
	cleaned := filepath.Clean(path)
	if err := os.WriteFile(cleaned, data, 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", cleaned, err)
	}
	return nil
}

// Dependencies holds injected infrastructure adapters for CLI execution.
type Dependencies struct {
	Registry   *provider.Registry
	FileReader provider.FileReader
	FileWriter FileWriter
	Logger     *slog.Logger
	Stdout     io.Writer
	Stderr     io.Writer
	Version    string
}

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("exit code %d", e.code)
}

func (e *exitError) Unwrap() error {
	return e.err
}

// Execute builds and runs the EnvLens CLI command tree, returning a CI exit code.
func Execute(ctx context.Context, args []string, deps Dependencies) int {
	deps = normalizeDeps(deps)
	root := newRootCommand(deps)
	root.SetArgs(args)

	if err := root.ExecuteContext(ctx); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		deps.Logger.Error("command failed",
			"correlationId", logger.NewCorrelationID(),
			"operation", "cli_execute",
			"error", err,
		)
		if _, wErr := fmt.Fprintf(deps.Stderr, "error: %v\n", err); wErr != nil {
			deps.Logger.Error("failed writing error to stderr", "error", wErr)
		}
		return report.ExitRuntimeError
	}
	return report.ExitOK
}

func normalizeDeps(deps Dependencies) Dependencies {
	if deps.Stdout == nil {
		deps.Stdout = os.Stdout
	}
	if deps.Stderr == nil {
		deps.Stderr = os.Stderr
	}
	if deps.FileReader == nil {
		deps.FileReader = provider.OSFileReader{}
	}
	if deps.FileWriter == nil {
		deps.FileWriter = OSFileWriter{}
	}
	if deps.Logger == nil {
		deps.Logger = logger.New(deps.Stderr, slog.LevelWarn, logger.FormatText)
	}
	if deps.Registry == nil {
		deps.Registry = provider.NewRegistry()
	}
	if deps.Version == "" {
		deps.Version = "dev"
	}
	return deps
}

func newRootCommand(deps Dependencies) *cobra.Command {
	root := &cobra.Command{
		Use:           "envlens",
		Short:         "Validate environment contracts and detect cross-source config drift",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)

	root.AddCommand(
		newCheckCommand(deps),
		newDiffCommand(deps),
		newInitCommand(deps),
		newProvidersCommand(deps),
		newVersionCommand(deps),
	)
	return root
}

func newProvidersCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "providers",
		Short: "List registered configuration source adapters",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			start := time.Now()
			corrID := logger.NewCorrelationID()
			deps.Logger.Info("listing providers", "correlationId", corrID, "operation", "providers")

			names := deps.Registry.List()
			if len(names) == 0 {
				_, err := fmt.Fprintln(deps.Stdout, "no providers registered")
				return err
			}
			_, err := fmt.Fprintln(deps.Stdout, strings.Join(names, "\n"))
			deps.Logger.Info("listed providers", "correlationId", corrID, "operation", "providers", "count", len(names), "durationMs", time.Since(start).Milliseconds())
			return err
		},
	}
}

func newVersionCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print EnvLens version",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(deps.Stdout, "envlens %s\n", deps.Version)
			return err
		},
	}
}
