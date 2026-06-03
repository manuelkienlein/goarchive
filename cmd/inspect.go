package cmd

import (
	"fmt"
	"sort"
	"text/tabwriter"

	"GoArchive/internal/app"

	"github.com/spf13/cobra"
)

func newInspectCmd(service app.InspectionService) *cobra.Command {
	command := &cobra.Command{
		Use:   "inspect",
		Short: "Analyze files without archiving them",
	}
	command.AddCommand(
		newInspectStatsCmd(service),
		newInspectFormatsCmd(service),
	)
	return command
}

func newInspectStatsCmd(service app.InspectionService) *cobra.Command {
	var request app.InspectRequest
	command := &cobra.Command{
		Use:   "stats <path>...",
		Short: "Show file counts, sizes, and extension statistics",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if service == nil {
				return pendingFeature("inspect stats")
			}
			request.Paths = paths
			stats, err := service.Statistics(cmd.Context(), request)
			if err != nil {
				return fmt.Errorf("inspect statistics: %w", err)
			}

			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "files: %d\ndirectories: %d\nbytes: %d\n", stats.Files, stats.Directories, stats.Bytes); err != nil {
				return err
			}
			return writeExtensionGroups(cmd, stats.ByExtension)
		},
	}
	addInspectFlags(command, &request)
	return command
}

func newInspectFormatsCmd(service app.InspectionService) *cobra.Command {
	var request app.InspectRequest
	command := &cobra.Command{
		Use:   "formats <path>...",
		Short: "Detect and summarize file formats",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if service == nil {
				return pendingFeature("inspect formats")
			}
			request.Paths = paths
			formats, err := service.Formats(cmd.Context(), request)
			if err != nil {
				return fmt.Errorf("inspect formats: %w", err)
			}

			sort.Slice(formats, func(i, j int) bool { return formats[i].Bytes > formats[j].Bytes })
			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "FORMAT\tFILES\tBYTES"); err != nil {
				return err
			}
			for _, group := range formats {
				if _, err := fmt.Fprintf(writer, "%s\t%d\t%d\n", group.Format, group.Files, group.Bytes); err != nil {
					return err
				}
			}
			return writer.Flush()
		},
	}
	addInspectFlags(command, &request)
	return command
}

func addInspectFlags(command *cobra.Command, request *app.InspectRequest) {
	command.Flags().BoolVar(&request.FollowSymlinks, "follow-symlinks", false, "follow symbolic links")
	command.Flags().BoolVar(&request.Checksums, "checksums", false, "calculate SHA-256 checksums")
}

func writeExtensionGroups(cmd *cobra.Command, groups map[string]app.FileGroup) error {
	if len(groups) == 0 {
		return nil
	}

	extensions := make([]string, 0, len(groups))
	for extension := range groups {
		extensions = append(extensions, extension)
	}
	sort.Strings(extensions)

	writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "\nEXTENSION\tFILES\tBYTES"); err != nil {
		return err
	}
	for _, extension := range extensions {
		group := groups[extension]
		if _, err := fmt.Fprintf(writer, "%s\t%d\t%d\n", extension, group.Files, group.Bytes); err != nil {
			return err
		}
	}
	return writer.Flush()
}
