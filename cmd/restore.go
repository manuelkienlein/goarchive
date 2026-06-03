package cmd

import (
	"fmt"

	"GoArchive/internal/app"
	appconfig "GoArchive/internal/config"

	"github.com/spf13/cobra"
)

func newRestoreCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	var (
		targetDir string
		verify    bool
		overwrite bool
	)

	command := &cobra.Command{
		Use:   "restore <archive-id>",
		Short: "Restore an archive into a local directory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repository, _, err := current().ResolveRepository("")
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("restore")
			}

			if err := service.Restore(cmd.Context(), app.RestoreArchiveRequest{
				Repository: repository,
				ArchiveID:  args[0],
				TargetDir:  targetDir,
				Verify:     verify,
				Overwrite:  overwrite,
			}); err != nil {
				return fmt.Errorf("restore archive: %w", err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Restored archive %s to %s.\n", args[0], targetDir)
			return err
		},
	}

	command.Flags().StringVar(&targetDir, "target", ".", "restore destination")
	command.Flags().BoolVar(&verify, "verify", true, "verify checksums while restoring")
	command.Flags().BoolVar(&overwrite, "overwrite", false, "overwrite existing files")
	return command
}
