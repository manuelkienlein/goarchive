package cmd

import (
	"fmt"
	"sort"
	"text/tabwriter"

	"github.com/manuelkienlein/goarchive/internal/app"

	"github.com/spf13/cobra"
)

func newInspectCmd(service app.InspectionService, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "inspect",
		Short: "Analyze files without archiving them",
	}
	command.AddCommand(
		newInspectStatsCmd(service, ui),
		newInspectFormatsCmd(service, ui),
	)
	return command
}

func newInspectStatsCmd(service app.InspectionService, ui *uiOptions) *cobra.Command {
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
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			stats, err := service.Statistics(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("inspect statistics: %w", err)
			}

			entries := []summaryEntry{
				summaryItem("Files", stats.Files),
				summaryItem("Directories", stats.Directories),
				summaryItem("Symlinks", stats.Symlinks),
				summaryItem("Other entries", stats.Other),
				summaryItem("File data", fmt.Sprintf("%d (%s)", stats.Bytes, humanBytes(stats.Bytes))),
			}
			if request.Checksums {
				entries = append(entries,
					summaryItem("Hashed files", stats.HashedFiles),
					summaryItem("Duplicate files", stats.DuplicateFiles),
					summaryItem("Duplicate data", fmt.Sprintf("%d (%s)", stats.DuplicateBytes, humanBytes(stats.DuplicateBytes))),
				)
			}
			if err := writeSummary(cmd.OutOrStdout(), "Inspection summary", entries...); err != nil {
				return err
			}
			return writeExtensionGroups(cmd, stats.ByExtension)
		},
	}
	addTraversalFlags(command, &request)
	command.Flags().BoolVar(&request.Checksums, "checksums", false, "calculate SHA-256 checksums and duplicate statistics")
	return command
}

func newInspectFormatsCmd(service app.InspectionService, ui *uiOptions) *cobra.Command {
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
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			formats, err := service.Formats(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("inspect formats: %w", err)
			}

			sort.Slice(formats, func(i, j int) bool {
				if formats[i].Bytes == formats[j].Bytes {
					return formats[i].Format < formats[j].Format
				}
				return formats[i].Bytes > formats[j].Bytes
			})
			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "Detected formats\n\nFORMAT\tMEDIA TYPE\tFILES\tBYTES\tSIZE"); err != nil {
				return err
			}
			for _, group := range formats {
				if _, err := fmt.Fprintf(writer, "%s\t%s\t%d\t%d\t%s\n", group.Format, group.MediaType, group.Files, group.Bytes, humanBytes(group.Bytes)); err != nil {
					return err
				}
			}
			return writer.Flush()
		},
	}
	addTraversalFlags(command, &request)
	return command
}

func addTraversalFlags(command *cobra.Command, request *app.InspectRequest) {
	command.Flags().BoolVar(&request.FollowSymlinks, "follow-symlinks", false, "follow symbolic links")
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
	if _, err := fmt.Fprintln(writer, "\nExtensions\n\nEXTENSION\tFILES\tBYTES\tSIZE"); err != nil {
		return err
	}
	for _, extension := range extensions {
		group := groups[extension]
		if _, err := fmt.Fprintf(writer, "%s\t%d\t%d\t%s\n", extension, group.Files, group.Bytes, humanBytes(group.Bytes)); err != nil {
			return err
		}
	}
	return writer.Flush()
}

func humanBytes(value int64) string {
	const unit = int64(1024)
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}

	divisor, exponent := unit, 0
	for quotient := value / unit; quotient >= unit && exponent < 5; quotient /= unit {
		divisor *= unit
		exponent++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(divisor), "KMGTPE"[exponent])
}
