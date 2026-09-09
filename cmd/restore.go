package cmd

import (
	"errors"
	"fmt"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

func newRestoreCmd(service app.ArchiveService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	var (
		targetDir string
		verify    bool
		overwrite bool
	)

	command := &cobra.Command{
		Use:   "restore [archive-id]",
		Short: "Restore an archive into a local directory",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if service == nil {
				return pendingFeature("restore")
			}
			cfg := current()
			var repository app.ArchiveRepository
			archiveID := ""
			var err error
			if len(args) == 0 {
				if !ui.canPrompt(cmd) {
					return errors.New("archive id is required in non-interactive mode")
				}
				repository, archiveID, err = chooseArchive(cmd, service, cfg, ui, "Archive to restore")
				if err == nil {
					err = runRestoreOptionsWizard(cmd, ui, repository.Name, archiveID, &targetDir, &verify, &overwrite)
				}
			} else {
				archiveID = args[0]
				repository, err = archiveRepository(cfg)
			}
			if err != nil {
				return err
			}

			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			err = service.Restore(progressRun.Context(), app.RestoreArchiveRequest{
				Repository: repository,
				ArchiveID:  archiveID,
				TargetDir:  targetDir,
				Verify:     verify,
				Overwrite:  overwrite,
				Progress:   progressRun.Reporter(),
			})
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("restore archive: %w", err)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Restored archive "+archiveID,
				summaryItem("Repository", repository.Name),
				summaryItem("Destination", targetDir),
			)
		},
	}

	command.Flags().StringVar(&targetDir, "target", ".", "restore destination")
	command.Flags().BoolVar(&verify, "verify", true, "verify checksums while restoring")
	command.Flags().BoolVar(&overwrite, "overwrite", false, "overwrite existing files")
	return command
}
