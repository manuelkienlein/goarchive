package cmd

import (
	"fmt"
	"sort"
	"text/tabwriter"

	"GoArchive/internal/app"
	appconfig "GoArchive/internal/config"

	"github.com/spf13/cobra"
)

func newArchiveCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	command := &cobra.Command{
		Use:   "archive",
		Short: "Create, list, verify, and delete archives",
	}

	command.AddCommand(
		newArchiveCreateCmd(service, current),
		newArchiveDeleteCmd(service, current),
		newArchiveListCmd(service, current),
		newArchiveVerifyCmd(service, current),
	)
	return command
}

func newArchiveDeleteCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	var confirmed bool
	command := &cobra.Command{
		Use:   "delete <archive-id>",
		Short: "Permanently delete one archive",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !confirmed {
				return fmt.Errorf("refusing to delete archive %q without --yes", args[0])
			}
			repository, err := archiveRepository(current())
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("archive delete")
			}
			deleted, err := service.Delete(cmd.Context(), app.DeleteArchiveRequest{
				Repository: repository,
				ArchiveID:  args[0],
			})
			if err != nil {
				return fmt.Errorf("delete archive: %w", err)
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Deleted archive %s from repository %s.\nartifacts: %d\nartifact_bytes: %d (%s)\n",
				args[0],
				repository.Name,
				deleted.Artifacts,
				deleted.ArtifactBytes,
				humanBytes(deleted.ArtifactBytes),
			)
			return err
		},
	}
	command.Flags().BoolVar(&confirmed, "yes", false, "confirm permanent archive deletion")
	return command
}

func newArchiveCreateCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	var name string
	command := &cobra.Command{
		Use:   "create <path>...",
		Short: "Create an archive from files and directories",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			repository, err := archiveRepository(current())
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("archive create")
			}

			created, err := service.Create(cmd.Context(), app.CreateArchiveRequest{
				Repository:  repository,
				Name:        name,
				Paths:       paths,
				ToolVersion: Version,
			})
			if err != nil {
				return fmt.Errorf("create archive: %w", err)
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Created archive %s in repository %s.\nfiles: %d\nbytes: %d (%s)\nartifacts: %d\n",
				created.ArchiveID,
				repository.Name,
				created.Statistics.Files,
				created.Statistics.Bytes,
				humanBytes(created.Statistics.Bytes),
				len(created.Artifacts),
			)
			return err
		},
	}
	command.Flags().StringVar(&name, "name", "", "human-readable archive name")
	return command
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
			if _, err := fmt.Fprintln(writer, "ARCHIVE ID\tNAME\tCREATED\tFILES\tBYTES\tSIZE"); err != nil {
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

func newArchiveVerifyCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	var artifactsOnly bool
	command := &cobra.Command{
		Use:   "verify <archive-id>",
		Short: "Verify archive artifacts and checksums",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repository, err := archiveRepository(current())
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("archive verify")
			}

			result, err := service.Verify(cmd.Context(), app.VerifyArchiveRequest{
				Repository:    repository,
				ArchiveID:     args[0],
				ArtifactsOnly: artifactsOnly,
			})
			if err != nil {
				return fmt.Errorf("verify archive: %w", err)
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Archive %s is valid.\nartifacts: %d\nartifact_bytes: %d (%s)\nfiles: %d\nfile_bytes: %d (%s)\n",
				args[0],
				result.Artifacts,
				result.ArtifactBytes,
				humanBytes(result.ArtifactBytes),
				result.Files,
				result.FileBytes,
				humanBytes(result.FileBytes),
			)
			return err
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
