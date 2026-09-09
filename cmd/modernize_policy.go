package cmd

import (
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

func newModernizePolicyCmd(currentConfig func() appconfig.Config) *cobra.Command {
	command := &cobra.Command{
		Use:   "policy",
		Short: "Inspect and validate modernization policies",
	}
	command.AddCommand(
		newModernizePolicyListCmd(currentConfig),
		newModernizePolicyShowCmd(currentConfig),
		newModernizePolicyValidateCmd(),
	)
	return command
}

func newModernizePolicyListCmd(currentConfig func() appconfig.Config) *cobra.Command {
	var policyFile string
	command := &cobra.Command{
		Use:   "list",
		Short: "List named policies in the active catalog",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			catalog, _, err := loadModernizePolicyCatalog(currentConfig, policyFile)
			if err != nil {
				return err
			}
			if len(catalog.Policies) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No custom modernization policies configured.")
				return err
			}

			writer := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "Modernization policies\n\nNAME\tDEFAULT\tEXTENDS\tCOMPRESSION\tVIDEO\tRULES\tEXCLUSIONS\tSTRICT PDF/A"); err != nil {
				return err
			}
			for _, name := range sortedModernizePolicyNames(catalog.Policies) {
				policy, err := catalog.Policies[name].Effective()
				if err != nil {
					return fmt.Errorf("resolve modernization policy %q: %w", name, err)
				}
				isDefault := ""
				if name == catalog.DefaultPolicy {
					isDefault = "*"
				}
				strictPDFA := "no"
				if policy.StrictPDFA {
					strictPDFA = "yes"
				}
				if _, err := fmt.Fprintf(
					writer,
					"%s\t%s\t%s\t%d\t%s/%s\t%d\t%d\t%s\n",
					name,
					isDefault,
					policy.Extends,
					policy.CompressionLevel,
					policy.VideoCodec,
					policy.VideoContainer,
					len(policy.Rules),
					len(policy.ExcludeFormats),
					strictPDFA,
				); err != nil {
					return err
				}
			}
			return writer.Flush()
		},
	}
	command.Flags().StringVar(&policyFile, "policy-file", "", "versioned YAML policy catalog instead of the application config")
	return command
}

func newModernizePolicyShowCmd(currentConfig func() appconfig.Config) *cobra.Command {
	var policyFile string
	command := &cobra.Command{
		Use:   "show <name>",
		Short: "Show the effective values of one named policy",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			catalog, source, err := loadModernizePolicyCatalog(currentConfig, policyFile)
			if err != nil {
				return err
			}
			name := args[0]
			configured, found := catalog.Policies[name]
			if !found {
				return unknownModernizePolicyError(name, catalog.Policies)
			}
			policy, err := configured.Effective()
			if err != nil {
				return fmt.Errorf("resolve modernization policy %q: %w", name, err)
			}
			iccProfile := policy.PDFAICCProfile
			if iccProfile == "" {
				iccProfile = "automatic"
			}
			entries := []summaryEntry{
				summaryItem("Source", source),
				summaryItem("Default policy", yesNo(name == catalog.DefaultPolicy)),
				summaryItem("Extends", policy.Extends),
				summaryItem("Compression level", policy.CompressionLevel),
				summaryItem("Video codec", policy.VideoCodec),
				summaryItem("Video container", policy.VideoContainer),
				summaryItem("Strict PDF/A", yesNo(policy.StrictPDFA)),
				summaryItem("PDF/A ICC profile", iccProfile),
			}
			var rules []string
			for _, rule := range sortedModernizeRules(policy.Rules) {
				rules = append(rules, rule+" → "+policy.Rules[rule])
			}
			exclusions := append([]string(nil), policy.ExcludeFormats...)
			sort.Strings(exclusions)
			entries = append(entries,
				summaryItem(fmt.Sprintf("Rules (%d)", len(rules)), fallback(strings.Join(rules, "\n"), "None")),
				summaryItem(fmt.Sprintf("Excluded formats (%d)", len(exclusions)), fallback(strings.Join(exclusions, "\n"), "None")),
			)
			return writeSummary(cmd.OutOrStdout(), "Modernization policy "+name, entries...)
		},
	}
	command.Flags().StringVar(&policyFile, "policy-file", "", "versioned YAML policy catalog instead of the application config")
	return command
}

func newModernizePolicyValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "validate <policy.yaml>",
		Short:       "Strictly validate a standalone policy catalog",
		Args:        cobra.ExactArgs(1),
		Annotations: map[string]string{skipConfigAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			catalog, resolvedPath, err := appconfig.LoadModernizePolicyFile(args[0])
			if err != nil {
				return err
			}
			defaultPolicy := catalog.DefaultPolicy
			if defaultPolicy == "" {
				defaultPolicy = "none"
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Policy catalog is valid",
				summaryItem("File", resolvedPath),
				summaryItem("Schema version", catalog.SchemaVersion),
				summaryItem("Default policy", defaultPolicy),
				summaryItem("Policies", len(catalog.Policies)),
			)
		},
	}
}

func loadModernizePolicyCatalog(
	currentConfig func() appconfig.Config,
	policyFile string,
) (appconfig.ModernizeConfig, string, error) {
	if strings.TrimSpace(policyFile) != "" {
		return appconfig.LoadModernizePolicyFile(policyFile)
	}
	configuration := currentConfig()
	source := configuration.ConfigFile
	if source == "" {
		source = "application config"
	}
	return configuration.ResolveModernizePolicies(), source, nil
}

func sortedModernizePolicyNames(policies map[string]appconfig.ModernizePolicyConfig) []string {
	names := make([]string, 0, len(policies))
	for name := range policies {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedModernizeRules(rules map[string]string) []string {
	names := make([]string, 0, len(rules))
	for name := range rules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
