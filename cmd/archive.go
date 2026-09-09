package cmd

import (
	"errors"
	"fmt"
	"sort"
	"text/tabwriter"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

func newArchiveCmd(service app.ArchiveService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "archive",
		Short: "Create, list, verify, and delete archives",
	}

	command.AddCommand(
		newArchiveCreateCmd(service, current, ui),
		newArchiveDeleteCmd(service, current, ui),
		newArchiveListCmd(service, current),
		newArchiveVerifyCmd(service, current, ui),
	)
	return command
}

func newArchiveDeleteCmd(service app.ArchiveService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	var confirmed bool
	command := &cobra.Command{
		Use:   "delete [archive-id]",
		Short: "Permanently delete one archive",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if service == nil {
				return pendingFeature("archive delete")
			}
			cfg := current()
			var repository app.ArchiveRepository
			archiveID := ""
			var err error
			if len(args) == 0 {
				if !ui.canPrompt(cmd) {
					return errors.New("archive id is required in non-interactive mode")
				}
				repository, archiveID, err = chooseArchive(cmd, service, cfg, ui, "Archive to delete")
			} else {
				archiveID = args[0]
				repository, err = archiveRepository(cfg)
			}
			if err != nil {
				return err
			}
			if !confirmed {
				if !ui.canPrompt(cmd) {
					return fmt.Errorf("refusing to delete archive %q without --yes", archiveID)
				}
				if err := confirmArchiveDeletion(cmd, ui, repository.Name, archiveID); err != nil {
					return err
				}
			}
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			deleted, err := service.Delete(progressRun.Context(), app.DeleteArchiveRequest{
				Repository: repository,
				ArchiveID:  archiveID,
				Progress:   progressRun.Reporter(),
			})
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("delete archive: %w", err)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Deleted archive "+archiveID,
				summaryItem("Repository", repository.Name),
				summaryItem("Artifacts", deleted.Artifacts),
				summaryItem("Artifact data", fmt.Sprintf("%d (%s)", deleted.ArtifactBytes, humanBytes(deleted.ArtifactBytes))),
			)
		},
	}
	command.Flags().BoolVar(&confirmed, "yes", false, "confirm permanent archive deletion")
	return command
}

func newArchiveCreateCmd(service app.ArchiveService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	var name string
	command := &cobra.Command{
		Use:   "create [path]...",
		Short: "Create an archive from files and directories",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, paths []string) error {
			if service == nil {
				return pendingFeature("archive create")
			}
			cfg := current()
			var repository app.ArchiveRepository
			var err error
			if len(paths) == 0 {
				if !ui.canPrompt(cmd) {
					return errors.New("at least one source path is required in non-interactive mode")
				}
				repository, paths, err = runArchiveCreateWizard(cmd, cfg, ui, &name)
			} else {
				repository, err = archiveRepository(cfg)
			}
			if err != nil {
				return err
			}

			started := time.Now()
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			created, err := service.Create(progressRun.Context(), app.CreateArchiveRequest{
				Repository:  repository,
				Name:        name,
				Paths:       paths,
				ToolVersion: Version,
				Progress:    progressRun.Reporter(),
			})
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("create archive: %w", err)
			}
			elapsed := time.Since(started)
			var artifactBytes int64
			for _, artifact := range created.Artifacts {
				artifactBytes += artifact.Size
			}

			return writeSummary(
				cmd.OutOrStdout(),
				"Created archive "+created.ArchiveID,
				summaryItem("Repository", repository.Name),
				summaryItem("Files", created.Statistics.Files),
				summaryItem("Directories", created.Statistics.Directories),
				summaryItem("Symlinks", created.Statistics.Symlinks),
				summaryItem("Source data", fmt.Sprintf("%d (%s)", created.Statistics.Bytes, humanBytes(created.Statistics.Bytes))),
				summaryItem("Artifacts", len(created.Artifacts)),
				summaryItem("Artifact data", fmt.Sprintf("%d (%s)", artifactBytes, humanBytes(artifactBytes))),
				summaryItem("Duration", archiveSummaryDuration(elapsed)),
			)
		},
	}
	command.Flags().StringVar(&name, "name", "", "human-readable archive name")
	return command
}

func archiveSummaryDuration(value time.Duration) string {
	if value < time.Millisecond {
		return "<1ms"
	}
	if value < time.Second {
		return value.Round(time.Millisecond).String()
	}
	return value.Round(100 * time.Millisecond).String()
}

func newArchiveListCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List archives in a repository",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			repository, err := archiveRepository(current())
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("archive list")
			}

			archives, err := service.List(cmd.Context(), repository)
			if err != nil {
				return fmt.Errorf("list archives: %w", err)
			}
			sort.Slice(archives, func(i, j int) bool {
				return archives[i].CreatedAt.After(archives[j].CreatedAt)
			})

			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "Archives\n\nARCHIVE ID\tNAME\tCREATED\tFILES\tBYTES\tSIZE"); err != nil {
				return err
			}
			for _, archive := range archives {
				if _, err := fmt.Fprintf(
					writer,
					"%s\t%s\t%s\t%d\t%d\t%s\n",
					archive.ArchiveID,
					archive.Name,
					archive.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
					archive.Statistics.Files,
					archive.Statistics.Bytes,
					humanBytes(archive.Statistics.Bytes),
				); err != nil {
					return err
				}
			}
			return writer.Flush()
		},
	}
}

func newArchiveVerifyCmd(service app.ArchiveService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	var artifactsOnly bool
	command := &cobra.Command{
		Use:   "verify [archive-id]",
		Short: "Verify archive artifacts and checksums",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if service == nil {
				return pendingFeature("archive verify")
			}
			cfg := current()
			var repository app.ArchiveRepository
			archiveID := ""
			var err error
			if len(args) == 0 {
				if !ui.canPrompt(cmd) {
					return errors.New("archive id is required in non-interactive mode")
				}
				repository, archiveID, err = chooseArchive(cmd, service, cfg, ui, "Archive to verify")
			} else {
				archiveID = args[0]
				repository, err = archiveRepository(cfg)
			}
			if err != nil {
				return err
			}

			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			result, err := service.Verify(progressRun.Context(), app.VerifyArchiveRequest{
				Repository:    repository,
				ArchiveID:     archiveID,
				ArtifactsOnly: artifactsOnly,
				Progress:      progressRun.Reporter(),
			})
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("verify archive: %w", err)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Archive "+archiveID+" is valid",
				summaryItem("Artifacts", result.Artifacts),
				summaryItem("Artifact data", fmt.Sprintf("%d (%s)", result.ArtifactBytes, humanBytes(result.ArtifactBytes))),
				summaryItem("Files", result.Files),
				summaryItem("File data", fmt.Sprintf("%d (%s)", result.FileBytes, humanBytes(result.FileBytes))),
			)
		},
	}
	command.Flags().BoolVar(&artifactsOnly, "artifacts-only", false, "verify stored ZIP artifacts without reading their file contents")
	return command
}

func pendingFeature(name string) error {
	return fmt.Errorf("%s: %w", name, app.ErrNotImplemented)
}

func archiveRepository(cfg appconfig.Config) (app.ArchiveRepository, error) {
	name, configured, err := cfg.ResolveRepository("")
	if err != nil {
		return app.ArchiveRepository{}, err
	}
	request, err := repositoryRequest(cfg, name)
	if err != nil {
		return app.ArchiveRepository{}, err
	}
	return app.ArchiveRepository{
		Name:             request.Name,
		Backend:          request.Backend,
		Location:         request.Location,
		Format:           configured.Archive.Format,
		Compression:      configured.Archive.Compression,
		CompressionLevel: configured.Archive.Level,
		PartSize:         configured.Archive.PartSize,
		WorkingDir:       request.WorkingDir,
		S3:               request.S3,
	}, nil
}
