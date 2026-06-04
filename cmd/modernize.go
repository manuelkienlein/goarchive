package cmd

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"GoArchive/internal/app"

	"github.com/spf13/cobra"
)

func newModernizeCmd(service app.ModernizationService, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "modernize",
		Short: "Analyze and migrate legacy file formats",
		Long: "Analyze files by content and migrate selected formats with validated image, FFmpeg, and PDF/A backends. " +
			"The compatible profile favors broadly playable, smaller media; use archive for decoded-lossless preservation masters.",
	}
	command.AddCommand(
		newModernizeScanCmd(service, ui),
		newModernizeRunCmd(service, ui),
	)
	return command
}

func newModernizeScanCmd(service app.ModernizationService, ui *uiOptions) *cobra.Command {
	request := app.ModernizeRequest{Profile: "compatible"}
	command := &cobra.Command{
		Use:     "scan <path>...",
		Aliases: []string{"plan"},
		Short:   "Report obsolete formats, recommended targets, and converter readiness",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if err := validateModernizeCompressionFlag(cmd, request.CompressionLevel); err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("modernize scan")
			}
			request.Paths = paths
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			plan, err := service.Plan(progressRun.Context(), request)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("scan modernization candidates: %w", err)
			}
			if _, err := fmt.Fprintf(
				cmd.OutOrStdout(),
				"scanned: %d files, %s\ncandidates: %d files, %s\nready: %d\nunavailable: %d\ncurrent: %d\nunknown: %d\nexcluded: %d\n",
				plan.ScannedFiles,
				humanBytes(plan.ScannedBytes),
				plan.Candidates,
				humanBytes(plan.CandidateBytes),
				plan.Ready,
				plan.Unavailable,
				plan.Current,
				plan.Unknown,
				plan.Excluded,
			); err != nil {
				return err
			}
			if len(plan.Recommendations) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No modernization candidates found.")
				return err
			}
			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "\nTYPE\tSOURCE\tCODEC\tTARGET\tPRESET\tSAFETY\tFILES\tSIZE\tREADY"); err != nil {
				return err
			}
			for _, recommendation := range plan.Recommendations {
				readiness := "yes"
				if !recommendation.Available {
					readiness = "no"
				}
				codecs := "-"
				if len(recommendation.SourceCodecs) != 0 {
					codecs = strings.Join(recommendation.SourceCodecs, ",")
				}
				if _, err := fmt.Fprintf(
					writer,
					"%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
					recommendation.Category,
					recommendation.SourceFormat,
					codecs,
					recommendation.TargetFormat,
					recommendation.TargetProfile,
					recommendation.Safety,
					recommendation.Files,
					humanBytes(recommendation.Bytes),
					readiness,
				); err != nil {
					return err
				}
			}
			if err := writer.Flush(); err != nil {
				return err
			}
			for _, recommendation := range plan.Recommendations {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\n%s -> %s (%s): %s\n", recommendation.SourceFormat, recommendation.TargetFormat, recommendation.Safety, recommendation.Rationale); err != nil {
					return err
				}
				if !recommendation.Available {
					if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  Not executable: %s.\n", strings.Join(recommendation.Missing, ", ")); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}
	addModernizeAnalysisFlags(command, &request)
	return command
}

func newModernizeRunCmd(service app.ModernizationService, ui *uiOptions) *cobra.Command {
	request := app.ModernizeRequest{
		Profile:     "compatible",
		Mode:        "directory",
		Suffix:      "_archive",
		ToolVersion: Version,
	}
	command := &cobra.Command{
		Use:   "run <path>...",
		Short: "Convert candidates and publish only after validation",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if err := validateModernizeCompressionFlag(cmd, request.CompressionLevel); err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("modernize run")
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
			if result.Converted == 0 && result.Copied == 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "No executable modernization candidates found (skipped: %d).\n", result.Skipped)
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Modernization completed: %d converted, %d copied unchanged, %d skipped.\nInput: %s; output: %s; delta: %s.\nProvenance: %s\n",
				result.Converted,
				result.Copied,
				result.Skipped,
				humanBytes(result.InputBytes),
				humanBytes(result.OutputBytes),
				signedHumanBytes(result.BytesDelta),
				result.ProvenancePath,
			)
			return err
		},
	}
	addModernizeAnalysisFlags(command, &request)
	command.Flags().StringVar(&request.Mode, "mode", "directory", "output mode: directory, suffix, or replace (in-place alias)")
	command.Flags().StringVar(&request.TargetDir, "target", "", "empty destination directory (required for directory mode)")
	command.Flags().StringVar(&request.Suffix, "suffix", "_archive", "filename suffix used by suffix mode")
	command.Flags().StringVar(&request.ReportPath, "report", "", "path for the JSON provenance report")
	command.Flags().BoolVar(&request.Confirmed, "yes", false, "confirm removal of originals in replace mode")
	return command
}

func addModernizeAnalysisFlags(command *cobra.Command, request *app.ModernizeRequest) {
	command.Flags().StringVar(&request.Profile, "profile", "compatible", "conversion profile: compatible, archive, balanced, or compact")
	command.Flags().StringSliceVar(&request.Rules, "rule", nil, "override a conversion rule (repeatable source=target, e.g. wav=m4a)")
	command.Flags().StringSliceVar(&request.ExcludeFormats, "exclude-format", nil, "exclude a detected format (repeatable, e.g. pdf)")
	command.Flags().StringVar(&request.PDFICCProfile, "pdfa-icc-profile", "", "sRGB ICC profile used for PDF/A output")
	command.Flags().BoolVar(&request.StrictPDFA, "strict-pdfa", false, "require formal PDF/A-2b validation with veraPDF")
	command.Flags().IntVar(&request.CompressionLevel, "compression-level", 0, "lossy image/video compression level 1-9 (default 5; higher is smaller and more lossy)")
	command.Flags().StringVar(&request.VideoCodec, "video-codec", "", "override video codec: h264, hevc, av1, or ffv1")
	command.Flags().StringVar(&request.VideoContainer, "video-container", "", "override video container: mp4, webm, or mkv")
	command.Flags().BoolVar(&request.FollowSymlinks, "follow-symlinks", false, "follow symbolic links")
}

func validateModernizeCompressionFlag(command *cobra.Command, level int) error {
	if command.Flags().Changed("compression-level") && (level < 1 || level > 9) {
		return fmt.Errorf("--compression-level must be between 1 and 9")
	}
	return nil
}

func signedHumanBytes(value int64) string {
	if value > 0 {
		return "+" + humanBytes(value)
	}
	if value < 0 {
		return "-" + humanBytes(-value)
	}
	return humanBytes(0)
}
