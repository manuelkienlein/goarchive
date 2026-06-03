package cmd

import (
	"fmt"

	"GoArchive/internal/app"

	"github.com/spf13/cobra"
)

func newModernizeCmd(service app.ModernizationService) *cobra.Command {
	command := &cobra.Command{
		Use:   "modernize",
		Short: "Plan or run file-format modernization",
	}
	command.AddCommand(
		newModernizePlanCmd(service),
		newModernizeRunCmd(service),
	)
	return command
}

func newModernizePlanCmd(service app.ModernizationService) *cobra.Command {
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
			plan, err := service.Plan(cmd.Context(), request)
			if err != nil {
				return fmt.Errorf("plan modernization: %w", err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "candidates: %d\nskipped: %d\ninput_bytes: %d\n", plan.Candidates, plan.Skipped, plan.InputBytes)
			return err
		},
	}
	addModernizeFlags(command, &request)
	return command
}

func newModernizeRunCmd(service app.ModernizationService) *cobra.Command {
	request := app.ModernizeRequest{KeepOriginals: true}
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
			if err := service.Execute(cmd.Context(), request); err != nil {
				return fmt.Errorf("run modernization: %w", err)
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Modernization completed.")
			return err
		},
	}
	addModernizeFlags(command, &request)
	command.Flags().BoolVar(&request.KeepOriginals, "keep-originals", true, "keep all source files")
	return command
}

func addModernizeFlags(command *cobra.Command, request *app.ModernizeRequest) {
	command.Flags().StringVar(&request.TargetDir, "target", "", "directory for converted files")
	command.Flags().StringVar(&request.TargetFormat, "target-format", "", "target format or conversion profile")
}
