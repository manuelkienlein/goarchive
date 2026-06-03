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
		Short: "Create, list, and verify archives",
	}

	command.AddCommand(
		newArchiveCreateCmd(service, current),
		newArchiveListCmd(service, current),
		newArchiveVerifyCmd(service, current),
	)
	return command
}

func newArchiveCreateCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	var name string
	command := &cobra.Command{
		Use:   "create <path>...",
		Short: "Create an archive from files and directories",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			repository, _, err := current().ResolveRepository("")
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("archive create")
			}

			created, err := service.Create(cmd.Context(), app.CreateArchiveRequest{
				Repository: repository,
				Name:       name,
				Paths:      paths,
			})
			if err != nil {
				return fmt.Errorf("create archive: %w", err)
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created archive %s in repository %s.\n", created.ArchiveID, repository)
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
			repository, _, err := current().ResolveRepository("")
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
			if _, err := fmt.Fprintln(writer, "ARCHIVE ID\tCREATED\tFILES\tBYTES"); err != nil {
				return err
			}
			for _, archive := range archives {
				if _, err := fmt.Fprintf(writer, "%s\t%s\t%d\t%d\n", archive.ArchiveID, archive.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), archive.Statistics.Files, archive.Statistics.Bytes); err != nil {
					return err
				}
			}
			return writer.Flush()
		},
	}
}

func newArchiveVerifyCmd(service app.ArchiveService, current func() appconfig.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "verify <archive-id>",
		Short: "Verify archive artifacts and checksums",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repository, _, err := current().ResolveRepository("")
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("archive verify")
			}

			if err := service.Verify(cmd.Context(), repository, args[0]); err != nil {
				return fmt.Errorf("verify archive: %w", err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Archive %s is valid.\n", args[0])
			return err
		},
	}
}

func pendingFeature(name string) error {
	return fmt.Errorf("%s: %w", name, app.ErrNotImplemented)
}
