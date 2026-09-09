package cmd

import (
	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

func newConfigCmd(current func() appconfig.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "config",
		Short: "Show the effective configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := current()
			source := cfg.ConfigFile
			if source == "" {
				source = "defaults/environment"
			}

			catalog := cfg.ResolveModernizePolicies()
			policyName := catalog.DefaultPolicy
			policy := catalog.Policies[policyName]
			profile := policy.Extends
			if profile == "" {
				profile = "compatible"
			}
			compressionLevel := 5
			if policy.CompressionLevel != nil {
				compressionLevel = *policy.CompressionLevel
			}

			return writeSummary(
				cmd.OutOrStdout(),
				"Effective configuration",
				summaryItem("Config file", source),
				summaryItem("Log level", cfg.LogLevel),
				summaryItem("Working directory", cfg.WorkingDir),
				summaryItem("Default repository", fallback(cfg.DefaultRepository, "—")),
				summaryItem("Repositories", len(cfg.Repositories)),
				summaryItem("Modernize policy", displayModernizePolicyName(policyName)),
				summaryItem("Named policies", len(catalog.Policies)),
				summaryItem("Modernize profile", profile),
				summaryItem("Compression level", compressionLevel),
				summaryItem("Rules", len(policy.Rules)),
				summaryItem("Exclusions", len(policy.ExcludeFormats)),
			)
		},
	}
}
