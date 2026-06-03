package cmd

import (
	"fmt"
	"sort"
	"text/tabwriter"

	appconfig "GoArchive/internal/config"

	"github.com/spf13/cobra"
)

func newRepositoryCmd(current func() appconfig.Config) *cobra.Command {
	command := &cobra.Command{
		Use:     "repository",
		Aliases: []string{"repo"},
		Short:   "Manage configured archive repositories",
	}

	command.AddCommand(
		newRepositoryListCmd(current),
		newRepositoryShowCmd(current),
	)
	return command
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
			if _, err := fmt.Fprintln(writer, "NAME\tBACKEND\tDESTINATION\tDEFAULT"); err != nil {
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

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"name: %s\ndescription: %s\nbackend: %s\ndestination: %s\narchive_format: %s\ncompression: %s\ncompression_level: %d\npart_size: %s\n",
				name,
				repository.Description,
				repository.Backend,
				repositoryDestination(repository),
				repository.Archive.Format,
				repository.Archive.Compression,
				repository.Archive.Level,
				repository.Archive.PartSize,
			)
			return err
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
