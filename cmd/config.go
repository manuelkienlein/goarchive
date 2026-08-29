package cmd

import (
	"fmt"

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

			_, err := fmt.Fprintf(
				cmd.OutOrStdout(),
				"config_file: %s\nlog_level: %s\nworking_dir: %s\ndefault_repository: %s\nrepositories: %d\nmodernize_policy: %s\nmodernize_policies: %d\nmodernize_profile: %s\nmodernize_compression_level: %d\nmodernize_rules: %d\nmodernize_exclusions: %d\n",
				source,
				cfg.LogLevel,
				cfg.WorkingDir,
				cfg.DefaultRepository,
				len(cfg.Repositories),
				displayModernizePolicyName(policyName),
				len(catalog.Policies),
				profile,
				compressionLevel,
				len(policy.Rules),
				len(policy.ExcludeFormats),
			)
			return err
		},
	}
}
