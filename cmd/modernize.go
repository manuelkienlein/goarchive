package cmd

import (
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

type modernizePolicyFlags struct {
	file  string
	name  string
	rules []string
}

func newModernizeCmd(service app.ModernizationService, currentConfig func() appconfig.Config, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "modernize",
		Short: "Analyze and migrate legacy file formats",
		Long: "Analyze files by content and migrate selected formats with validated image, FFmpeg, and PDF/A backends. " +
			"The compatible profile favors broadly playable, smaller media; use archive for decoded-lossless preservation masters.",
	}
	command.AddCommand(
		newModernizePolicyCmd(currentConfig),
		newModernizeScanCmd(service, currentConfig, ui),
		newModernizeRunCmd(service, currentConfig, ui),
	)
	return command
}

func newModernizeScanCmd(service app.ModernizationService, currentConfig func() appconfig.Config, ui *uiOptions) *cobra.Command {
	request := app.ModernizeRequest{Profile: "compatible"}
	var policyFlags modernizePolicyFlags
	command := &cobra.Command{
		Use:     "scan <path>...",
		Aliases: []string{"plan"},
		Short:   "Report obsolete formats, recommended targets, and converter readiness",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if err := validateModernizeCompressionFlag(cmd, request.CompressionLevel); err != nil {
				return err
			}
			effective, err := resolveModernizeRequest(cmd, request, policyFlags, currentConfig())
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("modernize scan")
			}
			effective.Paths = paths
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			effective.Progress = progressRun.Reporter()
			plan, err := service.Plan(progressRun.Context(), effective)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("scan modernization candidates: %w", err)
			}
			if err := writeSummary(
				cmd.OutOrStdout(),
				"Modernization scan",
				summaryItem("Policy", displayModernizePolicyName(plan.Policy.Name)),
				summaryItem("Profile", plan.Policy.Profile),
				summaryItem("Compression", plan.Policy.CompressionLevel),
				summaryItem("Video", plan.Policy.VideoCodec+"/"+plan.Policy.VideoContainer),
				summaryItem("Encoding speed", plan.Policy.EncodingSpeed),
				summaryItem("Validation", plan.Policy.ValidationLevel),
				summaryItem("OS metadata", strictMetadataLabel(plan.Policy.StrictOSMetadata)),
				summaryItem("Rules", len(plan.Policy.Rules)),
				summaryItem("Exclusions", len(plan.Policy.ExcludeFormats)),
				summaryItem("Scanned", fmt.Sprintf("%d files, %s", plan.ScannedFiles, humanBytes(plan.ScannedBytes))),
				summaryItem("Candidates", fmt.Sprintf("%d files, %s", plan.Candidates, humanBytes(plan.CandidateBytes))),
				summaryItem("Ready", plan.Ready),
				summaryItem("Unavailable", plan.Unavailable),
				summaryItem("Current", plan.Current),
				summaryItem("Unknown", plan.Unknown),
				summaryItem("Excluded", plan.Excluded),
				summaryItem("Ignored OS metadata", plan.IgnoredMetadata),
			); err != nil {
				return err
			}
			if len(plan.Recommendations) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "\nNo modernization candidates found.")
				return err
			}
			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "\nRecommendations\n\nTYPE\tSOURCE\tCODEC\tTARGET\tPRESET\tSAFETY\tFILES\tSIZE\tREADY"); err != nil {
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
				if _, err := fmt.Fprintf(
					cmd.OutOrStdout(),
					"\n%s → %s  (%s)\n\n%s\n",
					recommendation.SourceFormat,
					recommendation.TargetFormat,
					recommendation.Safety,
					recommendation.Rationale,
				); err != nil {
					return err
				}
				if !recommendation.Available {
					if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\nNot executable: %s.\n", strings.Join(recommendation.Missing, ", ")); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}
	addModernizeAnalysisFlags(command, &request, &policyFlags)
	return command
}

func newModernizeRunCmd(service app.ModernizationService, currentConfig func() appconfig.Config, ui *uiOptions) *cobra.Command {
	request := app.ModernizeRequest{
		Profile:     "compatible",
		Mode:        "directory",
		Suffix:      "_archive",
		ToolVersion: Version,
	}
	var policyFlags modernizePolicyFlags
	command := &cobra.Command{
		Use:   "run <path>...",
		Short: "Convert candidates and publish only after validation",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, paths []string) error {
			if err := validateModernizeCompressionFlag(cmd, request.CompressionLevel); err != nil {
				return err
			}
			effective, err := resolveModernizeRequest(cmd, request, policyFlags, currentConfig())
			if err != nil {
				return err
			}
			if service == nil {
				return pendingFeature("modernize run")
			}
			effective.Paths = paths
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			effective.Progress = progressRun.Reporter()
			result, err := service.Execute(progressRun.Context(), effective)
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("run modernization: %w", err)
			}
			if result.Converted == 0 && result.Copied == 0 {
				return writeSummary(
					cmd.OutOrStdout(),
					"No executable modernization candidates found",
					summaryItem("Skipped", result.Skipped),
					summaryItem("OS metadata", modernizeMetadataSummary(effective.StrictOSMetadata, result.IgnoredMetadata)),
				)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Modernization completed",
				summaryItem("Converted", result.Converted),
				summaryItem("Copied unchanged", result.Copied),
				summaryItem("Skipped", result.Skipped),
				summaryItem("OS metadata", modernizeMetadataSummary(effective.StrictOSMetadata, result.IgnoredMetadata)),
				summaryItem("Input", humanBytes(result.InputBytes)),
				summaryItem("Output", humanBytes(result.OutputBytes)),
				summaryItem("Delta", signedHumanBytes(result.BytesDelta)),
				summaryItem("Total duration", compactDuration(result.Timings.Total)),
				summaryItem("Scan", compactDuration(result.Timings.Scan)),
				summaryItem("Staging", compactDuration(result.Timings.Stage)),
				summaryItem("Verification", compactDuration(result.Timings.Verify)),
				summaryItem("Publish", compactDuration(result.Timings.Publish)),
				summaryItem("Provenance", result.ProvenancePath),
			)
		},
	}
	addModernizeAnalysisFlags(command, &request, &policyFlags)
	command.Flags().StringVar(&request.Mode, "mode", "directory", "output mode: directory, suffix, or replace (in-place alias)")
	command.Flags().StringVar(&request.TargetDir, "target", "", "empty destination directory (required for directory mode)")
	command.Flags().StringVar(&request.Suffix, "suffix", "_archive", "filename suffix used by suffix mode")
	command.Flags().StringVar(&request.ReportPath, "report", "", "path for the JSON provenance report")
	command.Flags().BoolVar(&request.Confirmed, "yes", false, "confirm removal of originals in replace mode")
	command.Flags().IntVar(&request.Jobs, "jobs", 1, "number of files processed concurrently")
	return command
}

func addModernizeAnalysisFlags(command *cobra.Command, request *app.ModernizeRequest, policy *modernizePolicyFlags) {
	command.Flags().StringVar(&request.Profile, "profile", "compatible", "built-in base profile: compatible, archive, balanced, or compact")
	command.Flags().StringVar(&policy.name, "policy", "", "named custom policy from the active config or policy file")
	command.Flags().StringVar(&policy.file, "policy-file", "", "versioned YAML policy catalog (replaces the config catalog)")
	command.Flags().StringArrayVar(&policy.rules, "rule", nil, "override a conversion rule (repeatable source=target, e.g. wav=m4a)")
	command.Flags().StringSliceVar(&request.ExcludeFormats, "exclude-format", nil, "exclude a detected format (repeatable, e.g. pdf)")
	command.Flags().StringVar(&request.PDFICCProfile, "pdfa-icc-profile", "", "sRGB ICC profile used for PDF/A output")
	command.Flags().BoolVar(&request.StrictPDFA, "strict-pdfa", false, "require formal PDF/A-2b validation with veraPDF")
	command.Flags().IntVar(&request.CompressionLevel, "compression-level", 0, "lossy image/video compression level 1-9 (default 5; higher is smaller and more lossy)")
	command.Flags().StringVar(&request.VideoCodec, "video-codec", "", "override video codec: h264, hevc, av1, or ffv1")
	command.Flags().StringVar(&request.VideoContainer, "video-container", "", "override video container: mp4, webm, or mkv")
	command.Flags().StringVar(&request.EncodingSpeed, "encoding-speed", "balanced", "video encoding speed: fast, balanced, or slow")
	command.Flags().StringVar(&request.ValidationLevel, "validation", "full", "media validation: full or standard")
	command.Flags().BoolVar(&request.FollowSymlinks, "follow-symlinks", false, "follow symbolic links")
	command.Flags().BoolVar(&request.StrictOSMetadata, "strict-os-metadata", false, "include operating-system metadata such as .DS_Store and Thumbs.db")
}

func strictMetadataLabel(strict bool) string {
	if strict {
		return "include"
	}
	return "ignore"
}

func modernizeMetadataSummary(strict bool, ignored int64) string {
	if strict {
		return "OS metadata included when present"
	}
	return fmt.Sprintf("%d OS metadata entries ignored", ignored)
}

func resolveModernizeRequest(
	command *cobra.Command,
	request app.ModernizeRequest,
	flags modernizePolicyFlags,
	configuration appconfig.Config,
) (app.ModernizeRequest, error) {
	catalog := configuration.ResolveModernizePolicies()
	policyFileSelected := strings.TrimSpace(flags.file) != ""
	if policyFileSelected {
		loaded, _, err := appconfig.LoadModernizePolicyFile(flags.file)
		if err != nil {
			return app.ModernizeRequest{}, err
		}
		catalog = loaded
	}
	policyName := strings.TrimSpace(flags.name)
	if policyName == "" {
		policyName = catalog.DefaultPolicy
	}
	if policyFileSelected && policyName == "" {
		return app.ModernizeRequest{}, fmt.Errorf("policy file has no default_policy; select one with --policy")
	}
	var policy appconfig.ModernizePolicyConfig
	if policyName != "" {
		var found bool
		policy, found = catalog.Policies[policyName]
		if !found {
			return app.ModernizeRequest{}, unknownModernizePolicyError(policyName, catalog.Policies)
		}
		request.PolicyName = policyName
	}

	if !command.Flags().Changed("profile") && policy.Extends != "" {
		request.Profile = policy.Extends
	}
	if !command.Flags().Changed("compression-level") && policy.CompressionLevel != nil {
		request.CompressionLevel = *policy.CompressionLevel
	}
	if !command.Flags().Changed("video-codec") && policy.VideoCodec != "" {
		request.VideoCodec = policy.VideoCodec
	}
	if !command.Flags().Changed("video-container") && policy.VideoContainer != "" {
		request.VideoContainer = policy.VideoContainer
	}
	if !command.Flags().Changed("pdfa-icc-profile") && policy.PDFAICCProfile != "" {
		request.PDFICCProfile = policy.PDFAICCProfile
	}
	if !command.Flags().Changed("strict-pdfa") && policy.StrictPDFA != nil {
		request.StrictPDFA = *policy.StrictPDFA
	}

	rules, err := normalizeConfiguredRules(policy.Rules)
	if err != nil {
		return app.ModernizeRequest{}, err
	}
	flagRules, err := parseModernizeRuleFlags(flags.rules)
	if err != nil {
		return app.ModernizeRequest{}, err
	}
	for source, target := range flagRules {
		rules[source] = target
	}
	request.Rules = rules
	cliExclusions := append([]string(nil), request.ExcludeFormats...)
	request.ExcludeFormats = append([]string(nil), policy.ExcludeFormats...)
	if command.Flags().Changed("exclude-format") {
		request.ExcludeFormats = append(request.ExcludeFormats, cliExclusions...)
	}
	return request, nil
}

func unknownModernizePolicyError(name string, policies map[string]appconfig.ModernizePolicyConfig) error {
	names := make([]string, 0, len(policies))
	for candidate := range policies {
		names = append(names, candidate)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("unknown modernization policy %q (no custom policies are configured)", name)
	}
	return fmt.Errorf("unknown modernization policy %q (available: %s)", name, strings.Join(names, ", "))
}

func displayModernizePolicyName(name string) string {
	if name == "" {
		return "built-in"
	}
	return name
}

func normalizeConfiguredRules(values map[string]string) (map[string]string, error) {
	result := make(map[string]string, len(values))
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		source := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(key), "."))
		target := strings.ToLower(strings.TrimSpace(values[key]))
		if source == "" || target == "" {
			return nil, fmt.Errorf("invalid configured modernization rule %q=%q", key, values[key])
		}
		if _, exists := result[source]; exists {
			return nil, fmt.Errorf("duplicate configured modernization rule for %q", source)
		}
		result[source] = target
	}
	return result, nil
}

func parseModernizeRuleFlags(values []string) (map[string]string, error) {
	result := make(map[string]string, len(values))
	for _, value := range values {
		source, target, found := strings.Cut(value, "=")
		source = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(source), "."))
		target = strings.ToLower(strings.TrimSpace(target))
		if !found || source == "" || target == "" {
			return nil, fmt.Errorf("invalid modernization rule %q (expected source=target, for example wav=flac)", value)
		}
		if _, duplicate := result[source]; duplicate {
			return nil, fmt.Errorf("duplicate --rule for %q", source)
		}
		result[source] = target
	}
	return result, nil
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
