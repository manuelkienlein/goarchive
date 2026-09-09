package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"
	"github.com/spf13/cobra"
)

const (
	inventoryTraversalFollowSymlinks = "follow-symlinks"
	inventoryTraversalIgnoreHidden   = "ignore-hidden"
)

func runInventoryWizard(command *cobra.Command, ui *uiOptions, options *inventoryOptions) ([]string, error) {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("resolve current directory: %w", err)
	}

	primarySource := ""
	additionalSources := ""
	includeTypeFilter := strings.Join(inventoryIncludedTypes(options), ", ")
	excludeTypeFilter := strings.Join(options.excludeTypes, ", ")
	excludeDirectoryFilter := strings.Join(options.excludeDirs, ", ")
	includePathFilter := strings.Join(options.includePaths, ", ")
	excludePathFilter := strings.Join(options.excludePaths, ", ")
	excludeNameFilter := strings.Join(options.excludeNames, ", ")
	ignoreFileFilter := strings.Join(options.ignoreFiles, ", ")
	errorMode := options.onError
	if errorMode == "" {
		errorMode = "fail"
	}
	traversalOptions := inventoryTraversalSelections(options)
	duplicateMode := "all"
	if options.duplicatesOnly {
		duplicateMode = "duplicates"
	} else if options.uniqueOnly {
		duplicateMode = "unique"
	}
	if options.output == "inventory.csv" {
		options.output = filepath.Join(workingDirectory, options.output)
	}
	confirmed := true

	form := huh.NewForm(
		newPromptStep("Inventory sources",
			huh.NewFilePicker().
				Title("Source").
				Description("Enter/right: open · Backspace/left: parent · Space: select file or directory.").
				CurrentDirectory(workingDirectory).
				DirAllowed(true).
				FileAllowed(true).
				ShowSize(true).
				Picking(true).
				Value(&primarySource).
				Validate(validateExistingSource),
		),
		newPromptStep("Inventory sources",
			huh.NewText().
				Title("Additional sources (optional)").
				Description("Enter one path per line.").
				Lines(3).
				Value(&additionalSources).
				Validate(validateAdditionalSources),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Include file types (optional)").
				Description("Comma-separated, for example png, image/jpeg, pdf.").
				Value(&includeTypeFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Exclude file types (optional)").
				Description("Exclusions override included types.").
				Value(&excludeTypeFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Exclude directories (optional)").
				Description("Comma-separated names or relative path patterns, for example node_modules, cache/*.").
				Value(&excludeDirectoryFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Include paths (optional)").
				Description("Root-relative globs; ** crosses directories, for example photos/**/*.png.").
				Value(&includePathFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Exclude paths (optional)").
				Description("Root-relative globs; exclusions override inclusions.").
				Value(&excludePathFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Exclude file names (optional)").
				Description("Comma-separated name globs, for example *.tmp, .DS_Store.").
				Value(&excludeNameFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Additional ignore files (optional)").
				Description("Comma-separated paths, for example .gitignore, .archiveignore.").
				Value(&ignoreFileFilter),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Minimum size (optional)").
				Description("Examples: 10MB, 10MiB.").
				Value(&options.minimumSize).
				Validate(validateInventorySize),
		),
		newPromptStep("Filters",
			huh.NewInput().
				Title("Maximum size (optional)").
				Value(&options.maximumSize).
				Validate(validateInventorySize),
		),
		newPromptStep("Filters",
			huh.NewSelect[string]().
				Title("Duplicate filter").
				Options(
					huh.NewOption("All files", "all"),
					huh.NewOption("Duplicates only", "duplicates"),
					huh.NewOption("Unique files only", "unique"),
				).
				Value(&duplicateMode),
		),
		newPromptStep("Filters",
			huh.NewConfirm().
				Title("Add duplicate cleanup details?").
				Description("Adds group, wasted bytes, oldest/newest copy, and a keeper recommendation.").
				Value(&options.duplicateDetails),
		),
		newPromptStep("Filters",
			huh.NewMultiSelect[string]().
				Title("Traversal options").
				Description("Space toggles an option; both options may be combined.").
				Options(
					huh.NewOption("Follow symbolic links", inventoryTraversalFollowSymlinks),
					huh.NewOption("Ignore hidden entries and OS metadata", inventoryTraversalIgnoreHidden),
				).
				Value(&traversalOptions).
				Filterable(false).
				Height(4),
		),
		newPromptStep("Filters",
			huh.NewSelect[string]().
				Title("Unreadable paths").
				Description("Fail stops immediately; skip continues and records each error.").
				Options(
					huh.NewOption("Stop on first error", "fail"),
					huh.NewOption("Skip and continue", "skip"),
				).
				Value(&errorMode),
		),
		newPromptStep("Export",
			huh.NewInput().
				Title("CSV output").
				Value(&options.output).
				Validate(validateInventoryOutput),
		),
		newPromptStep("Export",
			huh.NewInput().
				Title("Skipped-error CSV (optional)").
				Description("Used with 'Skip and continue'; contains path, operation, and error.").
				Value(&options.errorOutput).
				Validate(validateInventoryOptionalOutput),
		),
		newPromptStep("Export",
			huh.NewConfirm().
				Title("Create this inventory?").
				DescriptionFunc(func() string {
					paths := append([]string{primarySource}, splitSourcePaths(additionalSources)...)
					return formatSummary(
						summaryItem("Sources", strings.Join(paths, "\n")),
						summaryItem("Include types", fallback(strings.TrimSpace(includeTypeFilter), "All")),
						summaryItem("Exclude types", fallback(strings.TrimSpace(excludeTypeFilter), "None")),
						summaryItem("Exclude directories", fallback(strings.TrimSpace(excludeDirectoryFilter), "None")),
						summaryItem("Include paths", fallback(strings.TrimSpace(includePathFilter), "All")),
						summaryItem("Exclude paths", fallback(strings.TrimSpace(excludePathFilter), "None")),
						summaryItem("Exclude names", fallback(strings.TrimSpace(excludeNameFilter), "None")),
						summaryItem("Ignore rules", inventoryIgnoreSummary(ignoreFileFilter)),
						summaryItem("Size", inventorySizeSummary(options.minimumSize, options.maximumSize)),
						summaryItem("Duplicates", inventoryDuplicateSummary(duplicateMode)),
						summaryItem("Duplicate details", yesNo(options.duplicateDetails)),
						summaryItem("Traversal", inventoryTraversalSummary(traversalOptions)),
						summaryItem("Unreadable paths", inventoryWizardErrorSummary(errorMode, options.errorOutput)),
						summaryItem("Output", options.output+inventoryOverwriteNote(options.output)),
					)
				}, []any{
					&primarySource, &additionalSources,
					&includeTypeFilter, &excludeTypeFilter, &excludeDirectoryFilter,
					&includePathFilter, &excludePathFilter, &excludeNameFilter, &ignoreFileFilter,
					&duplicateMode, &traversalOptions, &errorMode, options,
				}).
				Affirmative("Create CSV").
				Negative("Cancel").
				Value(&confirmed),
		),
	).WithKeyMap(inventoryFilePickerKeyMap())
	if err := runHuhForm(command, ui, form); err != nil {
		return nil, fmt.Errorf("inventory setup: %w", err)
	}
	if !confirmed {
		return nil, errors.New("inventory creation canceled")
	}

	options.types = nil
	options.includeTypes = splitInventoryTypes(includeTypeFilter)
	options.excludeTypes = splitInventoryTypes(excludeTypeFilter)
	options.excludeDirs = splitInventoryTypes(excludeDirectoryFilter)
	options.includePaths = splitInventoryTypes(includePathFilter)
	options.excludePaths = splitInventoryTypes(excludePathFilter)
	options.excludeNames = splitInventoryTypes(excludeNameFilter)
	options.ignoreFiles = splitInventoryTypes(ignoreFileFilter)
	options.duplicatesOnly = duplicateMode == "duplicates"
	options.uniqueOnly = duplicateMode == "unique"
	options.onError = errorMode
	options.errorOutput = strings.TrimSpace(options.errorOutput)
	applyInventoryTraversalSelections(options, traversalOptions)
	options.output = strings.TrimSpace(options.output)
	if _, err := os.Lstat(options.output); err == nil {
		options.force = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect output path %q: %w", options.output, err)
	}
	if options.errorOutput != "" {
		if options.onError != "skip" {
			return nil, errors.New("an error CSV requires 'Skip and continue'")
		}
		if _, err := os.Lstat(options.errorOutput); err == nil {
			options.force = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("inspect error output path %q: %w", options.errorOutput, err)
		}
	}
	return append([]string{strings.TrimSpace(primarySource)}, splitSourcePaths(additionalSources)...), nil
}

func inventoryFilePickerKeyMap() *huh.KeyMap {
	keyMap := huh.NewDefaultKeyMap()
	keyMap.FilePicker.Open = key.NewBinding(
		key.WithKeys("enter", "l", "right", "space"),
		key.WithHelp("enter", "open"),
	)
	keyMap.FilePicker.Select = key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "select"),
	)
	return keyMap
}

func inventoryTraversalSelections(options *inventoryOptions) []string {
	var selected []string
	if options.followSymlinks {
		selected = append(selected, inventoryTraversalFollowSymlinks)
	}
	if options.ignoreHidden {
		selected = append(selected, inventoryTraversalIgnoreHidden)
	}
	return selected
}

func applyInventoryTraversalSelections(options *inventoryOptions, selected []string) {
	options.followSymlinks = false
	options.ignoreHidden = false
	for _, value := range selected {
		switch value {
		case inventoryTraversalFollowSymlinks:
			options.followSymlinks = true
		case inventoryTraversalIgnoreHidden:
			options.ignoreHidden = true
		}
	}
}

func inventoryTraversalSummary(selected []string) string {
	var labels []string
	for _, value := range selected {
		switch value {
		case inventoryTraversalFollowSymlinks:
			labels = append(labels, "follow symlinks")
		case inventoryTraversalIgnoreHidden:
			labels = append(labels, "ignore hidden")
		}
	}
	if len(labels) == 0 {
		return "Default"
	}
	return strings.Join(labels, ", ")
}

func inventoryDuplicateSummary(mode string) string {
	switch mode {
	case "duplicates":
		return "Duplicates only"
	case "unique":
		return "Unique files only"
	default:
		return "All files"
	}
}

func validateInventorySize(value string) error {
	_, err := parseInventoryByteSize(value)
	return err
}

func validateInventoryOutput(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("an output path is required")
	}
	if value == "-" {
		return nil
	}
	return validateInventoryDestination(value, true)
}

func validateInventoryOptionalOutput(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	if strings.TrimSpace(value) == "-" {
		return errors.New("the error report must be written to a file")
	}
	return validateInventoryDestination(strings.TrimSpace(value), true)
}

func splitInventoryTypes(value string) []string {
	var result []string
	for _, candidate := range strings.Split(value, ",") {
		if candidate = strings.TrimSpace(candidate); candidate != "" {
			result = append(result, candidate)
		}
	}
	return result
}

func inventorySizeSummary(minimum, maximum string) string {
	minimum = strings.TrimSpace(minimum)
	maximum = strings.TrimSpace(maximum)
	switch {
	case minimum != "" && maximum != "":
		return minimum + " to " + maximum
	case minimum != "":
		return "at least " + minimum
	case maximum != "":
		return "at most " + maximum
	default:
		return "All"
	}
}

func inventoryOverwriteNote(path string) string {
	if _, err := os.Lstat(path); err == nil {
		return " (will be replaced)"
	}
	return ""
}

func inventoryIgnoreSummary(ignoreFiles string) string {
	if ignoreFiles = strings.TrimSpace(ignoreFiles); ignoreFiles == "" {
		return "None"
	}
	return ignoreFiles
}

func inventoryWizardErrorSummary(mode, output string) string {
	if mode != "skip" {
		return "Stop on first error"
	}
	if output = strings.TrimSpace(output); output != "" {
		return "Skip; report " + output
	}
	return "Skip; no report file"
}
