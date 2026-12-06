package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/pandusatrianura/envlens/internal/cli"
	"github.com/pandusatrianura/envlens/internal/features/provider"
	"github.com/pandusatrianura/envlens/internal/features/provider/azurekv"
	"github.com/pandusatrianura/envlens/internal/features/provider/compose"
	"github.com/pandusatrianura/envlens/internal/features/provider/doppler"
	"github.com/pandusatrianura/envlens/internal/features/provider/dotenv"
	"github.com/pandusatrianura/envlens/internal/features/provider/env"
	"github.com/pandusatrianura/envlens/internal/features/provider/gcpsm"
	"github.com/pandusatrianura/envlens/internal/features/provider/github"
	"github.com/pandusatrianura/envlens/internal/features/provider/helm"
	"github.com/pandusatrianura/envlens/internal/features/provider/infisical"
	"github.com/pandusatrianura/envlens/internal/features/provider/onepassword"
	"github.com/pandusatrianura/envlens/internal/features/provider/tfvars"
	"github.com/pandusatrianura/envlens/internal/features/provider/toml"
	"github.com/pandusatrianura/envlens/internal/features/provider/vault"
	"github.com/pandusatrianura/envlens/internal/features/report"
	"github.com/pandusatrianura/envlens/internal/platform/logger"
)

// version is overridden at build time via -ldflags "-X main.version=..."
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	level, err := logger.ParseLevel(os.Getenv("ENVLENS_LOG_LEVEL"))
	if err != nil {
		fallback := logger.New(os.Stderr, slog.LevelError, logger.FormatText)
		fallback.Error("invalid ENVLENS_LOG_LEVEL configuration", "error", err)
		if _, wErr := fmt.Fprintf(os.Stderr, "error: %v\n", err); wErr != nil {
			fallback.Error("failed writing error to stderr", "error", wErr)
		}
		return report.ExitRuntimeError
	}

	log := logger.New(os.Stderr, level, logger.FormatText)
	reader := provider.OSFileReader{}

	reg, err := buildRegistry(reader)
	if err != nil {
		log.Error("failed to initialize provider registry", "error", err)
		if _, wErr := fmt.Fprintf(os.Stderr, "error: %v\n", err); wErr != nil {
			log.Error("failed writing error to stderr", "error", wErr)
		}
		return report.ExitRuntimeError
	}

	return cli.Execute(ctx, args, cli.Dependencies{
		Registry:   reg,
		FileReader: reader,
		FileWriter: cli.OSFileWriter{},
		Logger:     log,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Version:    version,
	})
}

func buildRegistry(reader provider.FileReader) (*provider.Registry, error) {
	reg := provider.NewRegistry()
	adapters := []provider.Adapter{
		dotenv.NewAdapter(reader),
		compose.NewAdapter(reader),
		helm.NewAdapter(reader),
		toml.NewAdapter(reader),
		tfvars.NewAdapter(reader),
		env.NewAdapter(nil),
		github.NewAdapter(),
		doppler.NewAdapter(),
		infisical.NewAdapter(),
		vault.NewAdapter(),
		gcpsm.NewAdapter(),
		azurekv.NewAdapter(),
		onepassword.NewAdapter(),
	}
	for _, a := range adapters {
		if err := reg.Register(a); err != nil {
			return nil, fmt.Errorf("registering adapter %s: %w", a.Name(), err)
		}
	}
	return reg, nil
}
