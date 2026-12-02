package cli

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/platform/logger"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func newInitCommand(deps Dependencies) *cobra.Command {
	var (
		fromSource string
		outPath    string
		force      bool
	)

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Generate a starter envlens.yaml contract from an existing config source",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			start := time.Now()
			corrID := logger.NewCorrelationID()
			ctx := cmd.Context()

			deps.Logger.Info("initializing contract",
				"correlationId", corrID,
				"operation", "init",
				"from", fromSource,
				"out", outPath,
			)

			if !force {
				if _, readErr := deps.FileReader.ReadFile(ctx, outPath); readErr == nil {
					return fmt.Errorf("%s already exists (use --force to overwrite)", outPath)
				}
			}

			snap, err := deps.Registry.Fetch(ctx, fromSource)
			if err != nil {
				return fmt.Errorf("reading starter source %s: %w", fromSource, err)
			}

			schema := contract.Contract{
				Version: 1,
				Strict:  false,
				Vars:    make(map[string]contract.Rule, len(snap.Vars)),
			}

			for key, entry := range snap.Vars {
				schema.Vars[key] = contract.Rule{
					Type:     inferVarType(key, entry),
					Required: true,
				}
			}

			yamlBytes, err := yaml.Marshal(schema)
			if err != nil {
				return fmt.Errorf("serializing contract YAML: %w", err)
			}

			if err := deps.FileWriter.WriteFile(ctx, outPath, yamlBytes); err != nil {
				return err
			}

			_, printErr := fmt.Fprintf(deps.Stdout, "Generated %s with %d variables from %s\n", outPath, len(schema.Vars), fromSource)
			deps.Logger.Info("contract initialized",
				"correlationId", corrID,
				"operation", "init",
				"varCount", len(schema.Vars),
				"durationMs", time.Since(start).Milliseconds(),
			)
			return printErr
		},
	}

	cmd.Flags().StringVar(&fromSource, "from", ".env.example", "Source to infer initial contract keys and types from")
	cmd.Flags().StringVar(&outPath, "out", "envlens.yaml", "Output path for generated contract")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite output file if it already exists")
	return cmd
}

func inferVarType(key string, entry contract.VarEntry) contract.VarType {
	if !entry.HasValue || entry.Value.IsEmpty() {
		if strings.HasSuffix(strings.ToUpper(key), "_PORT") || strings.EqualFold(key, "PORT") {
			return contract.TypeInt
		}
		if strings.HasSuffix(strings.ToUpper(key), "_URL") {
			return contract.TypeURL
		}
		return contract.TypeString
	}

	inferred := contract.TypeString
	entry.Value.Inspect(func(raw string) {
		if _, err := strconv.ParseInt(raw, 10, 64); err == nil {
			inferred = contract.TypeInt
			return
		}
		if _, err := strconv.ParseFloat(raw, 64); err == nil {
			inferred = contract.TypeFloat
			return
		}
		lower := strings.ToLower(raw)
		if lower == "true" || lower == "false" {
			inferred = contract.TypeBool
			return
		}
		if u, err := url.ParseRequestURI(raw); err == nil && u.Scheme != "" && (u.Host != "" || u.Path != "") {
			inferred = contract.TypeURL
			return
		}
	})
	return inferred
}
