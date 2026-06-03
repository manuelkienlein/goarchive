package cmd

import (
	"fmt"

	appconfig "GoArchive/internal/config"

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

			_, err := fmt.Fprintf(
				cmd.OutOrStdout(),
				"config_file: %s\nlog_level: %s\nworking_dir: %s\ndefault_repository: %s\nrepositories: %d\n",
				source,
				cfg.LogLevel,
				cfg.WorkingDir,
				cfg.DefaultRepository,
				len(cfg.Repositories),
			)
			return err
		},
	}
}
