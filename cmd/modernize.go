package cmd

import (
	"fmt"
	"text/tabwriter"

	"GoArchive/internal/app"

	"github.com/spf13/cobra"
)

func newModernizeCmd(service app.ModernizationService, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "modernize",
		Short: "Plan or run file-format modernization",
	}
	command.AddCommand(
		newModernizePlanCmd(service, ui),
		newModernizeRunCmd(service, ui),
	)
	return command
}

func newModernizePlanCmd(service app.ModernizationService, ui *uiOptions) *cobra.Command {
	request := app.ModernizeRequest{DryRun: true, KeepOriginals: true}
	command := &cobra.Command{
		Use:   "plan <path>...",
		Short: "Plan conversions without changing files",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if service == nil {
				return pendingFeature("modernize plan")
			}
			request.Paths = paths
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			plan, err := service.Plan(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("plan modernization: %w", err)
			}
			if _, err := fmt.Fprintf(
				cmd.OutOrStdout(),
				"candidates: %d\nskipped: %d\ninput_bytes: %d (%s)\n",
				plan.Candidates,
				plan.Skipped,
				plan.InputBytes,
				humanBytes(plan.InputBytes),
			); err != nil {
				return err
			}
			if len(plan.Recommendations) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No modernization candidates found.")
				return err
			}
			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "\nSOURCE\tTARGET\tSAFETY\tFILES\tBYTES\tSIZE\tPROFILE"); err != nil {
				return err
			}
			for _, recommendation := range plan.Recommendations {
				if _, err := fmt.Fprintf(
					writer,
					"%s\t%s\t%s\t%d\t%d\t%s\t%s\n",
					recommendation.SourceFormat,
					recommendation.TargetFormat,
					recommendation.Safety,
					recommendation.Files,
					recommendation.Bytes,
					humanBytes(recommendation.Bytes),
					recommendation.Profile,
				); err != nil {
					return err
				}
			}
			if err := writer.Flush(); err != nil {
				return err
			}
			for _, recommendation := range plan.Recommendations {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\n%s -> %s: %s\n", recommendation.SourceFormat, recommendation.TargetFormat, recommendation.Rationale); err != nil {
					return err
				}
			}
			return nil
		},
	}
	addModernizeFlags(command, &request)
	return command
}

func newModernizeRunCmd(service app.ModernizationService, ui *uiOptions) *cobra.Command {
	request := app.ModernizeRequest{KeepOriginals: true, ToolVersion: Version}
	command := &cobra.Command{
		Use:   "run <path>...",
		Short: "Convert supported files into a separate target directory",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if service == nil {
				return pendingFeature("modernize run")
			}
			if request.TargetDir == "" {
				return fmt.Errorf("--target is required")
			}
			request.Paths = paths
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			result, err := service.Execute(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("run modernization: %w", err)
			}
			if result.Converted == 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "No supported modernization candidates found (skipped: %d).\n", result.Skipped)
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Modernization completed: %d converted, %d skipped, %d input bytes, %d output bytes.\nProvenance: %s\n",
				result.Converted,
				result.Skipped,
				result.InputBytes,
				result.OutputBytes,
				result.ProvenancePath,
			)
			return err
		},
	}
	addModernizeFlags(command, &request)
	command.Flags().BoolVar(&request.KeepOriginals, "keep-originals", true, "keep source files (must remain enabled)")
	return command
}

func addModernizeFlags(command *cobra.Command, request *app.ModernizeRequest) {
	command.Flags().StringVar(&request.TargetDir, "target", "", "directory for converted files")
	command.Flags().StringVar(&request.TargetFormat, "target-format", "", "override the recommended target format")
	command.Flags().BoolVar(&request.FollowSymlinks, "follow-symlinks", false, "follow symbolic links")
}
