package cmd

import (
	"fmt"
	"sort"
	"text/tabwriter"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

func newRepositoryCmd(service app.RepositoryService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:     "repository",
		Aliases: []string{"repo"},
		Short:   "Manage configured archive repositories",
	}

	command.AddCommand(
		newRepositoryAddCmd(service, current, ui),
		newRepositoryCheckCmd(service, current, ui),
		newRepositoryDefaultCmd(current),
		newRepositoryDeleteCmd(service, current, ui),
		newRepositoryInitCmd(service, current, ui),
		newRepositoryListCmd(current),
		newRepositoryRemoveCmd(current),
		newRepositoryShowCmd(current),
	)
	return command
}

func newRepositoryInitCmd(service app.RepositoryService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "init [name]",
		Short: "Initialize a configured repository",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := repositoryRequest(current(), optionalName(args))
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("repository init")
			}

			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			metadata, err := service.Initialize(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("initialize repository: %w", err)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Initialized repository "+metadata.Name,
				summaryItem("ID", metadata.ID),
				summaryItem("Location", request.Location),
				summaryItem("Created", metadata.CreatedAt.Format("2006-01-02T15:04:05Z07:00")),
			)
		},
	}
}

func newRepositoryCheckCmd(service app.RepositoryService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "check [name]",
		Short: "Validate repository metadata and object layout",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := repositoryRequest(current(), optionalName(args))
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("repository check")
			}

			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			status, err := service.Check(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("check repository: %w", err)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Repository check passed",
				summaryItem("Name", status.Metadata.Name),
				summaryItem("ID", status.Metadata.ID),
				summaryItem("Location", request.Location),
				summaryItem("Schema version", status.Metadata.SchemaVersion),
				summaryItem("Objects", status.Objects),
				summaryItem("Stored data", fmt.Sprintf("%d (%s)", status.Bytes, humanBytes(status.Bytes))),
			)
		},
	}
}

func newRepositoryListCmd(current func() appconfig.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List configured repositories",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := current()
			if len(cfg.Repositories) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No repositories configured.")
				return err
			}

			names := make([]string, 0, len(cfg.Repositories))
			for name := range cfg.Repositories {
				names = append(names, name)
			}
			sort.Strings(names)

			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "Repositories\n\nNAME\tBACKEND\tDESTINATION\tDEFAULT"); err != nil {
				return err
			}
			for _, name := range names {
				repository := cfg.Repositories[name]
				isDefault := ""
				if name == cfg.DefaultRepository {
					isDefault = "*"
				}
				if _, err := fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n", name, repository.Backend, repositoryDestination(repository), isDefault); err != nil {
					return err
				}
			}
			return writer.Flush()
		},
	}
}

func newRepositoryShowCmd(current func() appconfig.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show one repository configuration",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, repository, err := current().ResolveRepository(args[0])
			if err != nil {
				return err
			}

			return writeSummary(
				cmd.OutOrStdout(),
				"Repository "+name,
				summaryItem("Description", fallback(repository.Description, "—")),
				summaryItem("Backend", repository.Backend),
				summaryItem("Destination", repositoryDestination(repository)),
				summaryItem("Archive format", repository.Archive.Format),
				summaryItem("Compression", repository.Archive.Compression),
				summaryItem("Compression level", repository.Archive.Level),
				summaryItem("Part size", repository.Archive.PartSize),
			)
		},
	}
}

func repositoryDestination(repository appconfig.RepositoryConfig) string {
	switch repository.Backend {
	case "local":
		return repository.Local.Path
	case "s3":
		if repository.S3.Prefix == "" {
			return "s3://" + repository.S3.Bucket
		}
		return fmt.Sprintf("s3://%s/%s", repository.S3.Bucket, repository.S3.Prefix)
	default:
		return ""
	}
}

func repositoryRequest(cfg appconfig.Config, selected string) (app.RepositoryRequest, error) {
	name, configured, err := cfg.ResolveRepository(selected)
	if err != nil {
		return app.RepositoryRequest{}, err
	}

	location := repositoryDestination(configured)
	if configured.Backend == "local" {
		location, err = cfg.ResolveLocalPath(configured)
		if err != nil {
			return app.RepositoryRequest{}, err
		}
	}
	workingDir, err := cfg.ResolveWorkingDir()
	if err != nil {
		return app.RepositoryRequest{}, err
	}
	return app.RepositoryRequest{
		Name:        name,
		Description: configured.Description,
		Backend:     configured.Backend,
		Location:    location,
		WorkingDir:  workingDir,
		S3: app.S3Repository{
			Bucket:    configured.S3.Bucket,
			Prefix:    configured.S3.Prefix,
			Region:    configured.S3.Region,
			Endpoint:  configured.S3.Endpoint,
			PathStyle: configured.S3.PathStyle,
		},
	}, nil
}

func optionalName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}
