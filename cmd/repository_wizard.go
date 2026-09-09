package cmd

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"
)

const (
	providerLocal   = "local"
	providerAWS     = "aws"
	providerHetzner = "hetzner"
	providerCustom  = "custom"
)

func runRepositoryWizard(command *cobra.Command, options *repositoryAddOptions, ui *uiOptions) (string, error) {
	name := ""
	provider := repositoryProvider(*options)
	confirmed := true
	if provider == providerLocal && strings.TrimSpace(options.path) == "" {
		options.path = "./archive-repository"
	}
	if provider == providerHetzner && strings.TrimSpace(options.region) == "" {
		options.region = "fsn1"
	}
	if !command.Flags().Changed("init") {
		options.initialize = true
	}

	notEmpty := func(label string) func(string) error {
		return func(value string) error {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%s must not be empty", label)
			}
			return nil
		}
	}

	form := huh.NewForm(
		newPromptStep("Add repository",
			huh.NewInput().
				Title("Repository name").
				Description("Used in commands and in the YAML configuration.").
				Value(&name).
				Validate(notEmpty("repository name")),
		),
		newPromptStep("Add repository",
			huh.NewInput().
				Title("Description (optional)").
				Value(&options.description),
		),
		newPromptStep("Add repository",
			huh.NewSelect[string]().
				Title("Storage provider").
				Options(
					huh.NewOption("Local directory", providerLocal),
					huh.NewOption("Amazon S3", providerAWS),
					huh.NewOption("Hetzner Object Storage", providerHetzner),
					huh.NewOption("Custom S3-compatible storage", providerCustom),
				).
				Value(&provider),
		),
		newPromptStep("Local storage",
			huh.NewInput().
				Title("Repository path").
				Description("Relative paths are resolved from the configuration file.").
				Value(&options.path).
				Validate(notEmpty("repository path")),
		).WithHideFunc(func() bool { return provider != providerLocal }),
		newPromptStep("S3 storage",
			huh.NewInput().
				Title("Bucket").
				Description("Credentials come from the standard AWS credential chain and are never written to the config.").
				Value(&options.bucket).
				Validate(notEmpty("bucket")),
		).WithHideFunc(func() bool { return provider == providerLocal }),
		newPromptStep("S3 storage",
			huh.NewInput().
				Title("Object prefix (optional)").
				Description("Keeps GoArchive data below one bucket prefix.").
				Value(&options.prefix),
		).WithHideFunc(func() bool { return provider == providerLocal }),
		newPromptStep("Amazon S3",
			huh.NewInput().
				Title("AWS region").
				Placeholder("eu-central-1").
				Value(&options.region).
				Validate(notEmpty("AWS region")),
		).WithHideFunc(func() bool { return provider != providerAWS }),
		newPromptStep("Hetzner Object Storage",
			huh.NewSelect[string]().
				Title("Hetzner location").
				Options(
					huh.NewOption("Falkenstein (fsn1)", "fsn1"),
					huh.NewOption("Nuremberg (nbg1)", "nbg1"),
					huh.NewOption("Helsinki (hel1)", "hel1"),
				).
				Value(&options.region),
		).WithHideFunc(func() bool { return provider != providerHetzner }),
		newPromptStep("Custom S3 provider",
			huh.NewInput().
				Title("Region").
				Description("Optional for providers that do not require a region.").
				Value(&options.region),
		).WithHideFunc(func() bool { return provider != providerCustom }),
		newPromptStep("Custom S3 provider",
			huh.NewInput().
				Title("S3 endpoint").
				Placeholder("https://s3.example.com").
				Value(&options.endpoint).
				Validate(notEmpty("S3 endpoint")),
		).WithHideFunc(func() bool { return provider != providerCustom }),
		newPromptStep("Custom S3 provider",
			huh.NewConfirm().
				Title("Use path-style addressing?").
				Description("Enable this only when your provider requires bucket names in the URL path.").
				Value(&options.pathStyle),
		).WithHideFunc(func() bool { return provider != providerCustom }),
		newPromptStep("Archive settings",
			huh.NewSelect[string]().
				Title("Compression").
				Options(
					huh.NewOption("Deflate", "deflate"),
					huh.NewOption("Store without compression", "store"),
				).
				Value(&options.compression),
		),
		newPromptStep("Archive settings",
			huh.NewSelect[int]().
				Title("Compression level").
				Description("Used for Deflate compression.").
				Options(
					huh.NewOption("Fast (1)", 1),
					huh.NewOption("Balanced (6)", 6),
					huh.NewOption("Best compression (9)", 9),
					huh.NewOption("Go default (-1)", -1),
				).
				Value(&options.compressionLevel),
		),
		newPromptStep("Archive settings",
			huh.NewInput().
				Title("Target part size").
				Description("Examples: 512MiB, 1GiB, 4GiB").
				Value(&options.partSize).
				Validate(notEmpty("part size")),
		),
		newPromptStep("Archive settings",
			huh.NewConfirm().
				Title("Initialize and validate the repository now?").
				Value(&options.initialize),
		),
		newPromptStep("Archive settings",
			huh.NewConfirm().
				Title("Make this the default repository?").
				Value(&options.setDefault),
		),
		newPromptStep("Confirm",
			huh.NewConfirm().
				Title("Add this repository?").
				DescriptionFunc(func() string {
					applyRepositoryProvider(options, provider)
					return repositoryWizardSummary(name, *options)
				}, []any{&name, &provider, options}).
				Affirmative("Add repository").
				Negative("Cancel").
				Value(&confirmed),
		),
	)

	if err := runHuhForm(command, ui, form); err != nil {
		return "", fmt.Errorf("repository setup: %w", err)
	}
	if !confirmed {
		return "", errors.New("repository setup canceled")
	}
	applyRepositoryProvider(options, provider)
	return strings.TrimSpace(name), nil
}

func repositoryProvider(options repositoryAddOptions) string {
	if options.backend != "s3" {
		return providerLocal
	}
	if strings.Contains(options.endpoint, "your-objectstorage.com") {
		return providerHetzner
	}
	if strings.TrimSpace(options.endpoint) == "" {
		return providerAWS
	}
	return providerCustom
}

func applyRepositoryProvider(options *repositoryAddOptions, provider string) {
	switch provider {
	case providerLocal:
		options.backend = "local"
		options.bucket = ""
		options.prefix = ""
		options.region = ""
		options.endpoint = ""
		options.pathStyle = false
	case providerAWS:
		options.backend = "s3"
		options.path = ""
		options.endpoint = ""
		options.pathStyle = false
	case providerHetzner:
		options.backend = "s3"
		options.path = ""
		options.endpoint = fmt.Sprintf("https://%s.your-objectstorage.com", options.region)
		options.pathStyle = false
	case providerCustom:
		options.backend = "s3"
		options.path = ""
	}
}

func repositoryWizardSummary(name string, options repositoryAddOptions) string {
	destination := options.path
	if options.backend == "s3" {
		destination = "s3://" + options.bucket
		if options.prefix != "" {
			destination += "/" + options.prefix
		}
	}
	entries := []summaryEntry{
		summaryItem("Name", strings.TrimSpace(name)),
		summaryItem("Backend", options.backend),
		summaryItem("Destination", destination),
	}
	if options.endpoint != "" {
		entries = append(entries, summaryItem("Endpoint", options.endpoint))
	}
	entries = append(entries,
		summaryItem("Compression", options.compression),
		summaryItem("Compression level", options.compressionLevel),
		summaryItem("Part size", options.partSize),
		summaryItem("Initialize now", yesNo(options.initialize)),
		summaryItem("Default repository", yesNo(options.setDefault)),
	)
	return formatSummary(entries...)
}
