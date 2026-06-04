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
		huh.NewGroup(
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
			huh.NewText().
				Title("Additional sources (optional)").
				Description("Enter one path per line.").
				Lines(3).
				Value(&additionalSources).
				Validate(validateAdditionalSources),
		).Title("Inventory sources"),
		huh.NewGroup(
			huh.NewInput().
				Title("Include file types (optional)").
				Description("Comma-separated, for example png, image/jpeg, pdf.").
				Value(&includeTypeFilter),
			huh.NewInput().
				Title("Exclude file types (optional)").
				Description("Exclusions override included types.").
				Value(&excludeTypeFilter),
			huh.NewInput().
				Title("Exclude directories (optional)").
				Description("Comma-separated names or relative path patterns, for example node_modules, cache/*.").
				Value(&excludeDirectoryFilter),
			huh.NewInput().
				Title("Include paths (optional)").
				Description("Root-relative globs; ** crosses directories, for example photos/**/*.png.").
				Value(&includePathFilter),
			huh.NewInput().
				Title("Exclude paths (optional)").
				Description("Root-relative globs; exclusions override inclusions.").
				Value(&excludePathFilter),
			huh.NewInput().
				Title("Exclude file names (optional)").
				Description("Comma-separated name globs, for example *.tmp, .DS_Store.").
				Value(&excludeNameFilter),
			huh.NewConfirm().
				Title("Respect .gitignore files?").
				Value(&options.respectGitIgnore),
			huh.NewInput().
				Title("Additional ignore files (optional)").
				Description("Comma-separated paths to gitignore-style rule files.").
				Value(&ignoreFileFilter),
			huh.NewInput().
				Title("Minimum size (optional)").
				Description("Examples: 10MB, 10MiB.").
				Value(&options.minimumSize).
				Validate(validateInventorySize),
			huh.NewInput().
				Title("Maximum size (optional)").
				Value(&options.maximumSize).
				Validate(validateInventorySize),
			huh.NewSelect[string]().
				Title("Duplicate filter").
				Options(
					huh.NewOption("All files", "all"),
					huh.NewOption("Duplicates only", "duplicates"),
					huh.NewOption("Unique files only", "unique"),
				).
				Value(&duplicateMode),
			huh.NewMultiSelect[string]().
				Title("Traversal options").
				Description("Space toggles an option; both options may be combined.").
				Options(
					huh.NewOption("Follow symbolic links", inventoryTraversalFollowSymlinks),
					huh.NewOption("Ignore hidden files and directories", inventoryTraversalIgnoreHidden),
				).
				Value(&traversalOptions).
				Filterable(false).
				Height(4),
			huh.NewSelect[string]().
				Title("Unreadable paths").
				Description("Fail stops immediately; skip continues and records each error.").
				Options(
					huh.NewOption("Stop on first error", "fail"),
					huh.NewOption("Skip and continue", "skip"),
				).
				Value(&errorMode),
		).Title("Filters"),
		huh.NewGroup(
			huh.NewInput().
				Title("CSV output").
				Value(&options.output).
				Validate(validateInventoryOutput),
			huh.NewInput().
				Title("Skipped-error CSV (optional)").
				Description("Used with 'Skip and continue'; contains path, operation, and error.").
				Value(&options.errorOutput).
				Validate(validateInventoryOptionalOutput),
			huh.NewNote().
				Title("Review").
				DescriptionFunc(func() string {
					paths := append([]string{primarySource}, splitSourcePaths(additionalSources)...)
					return fmt.Sprintf(
						"Sources:\n  %s\nInclude types: %s\nExclude types: %s\nExclude directories: %s\nInclude paths: %s\nExclude paths: %s\nExclude names: %s\nIgnore rules: %s\nSize: %s\nDuplicates: %s\nTraversal: %s\nErrors: %s\nOutput: %s%s",
						strings.Join(paths, "\n  "),
						fallback(strings.TrimSpace(includeTypeFilter), "all"),
						fallback(strings.TrimSpace(excludeTypeFilter), "none"),
						fallback(strings.TrimSpace(excludeDirectoryFilter), "none"),
						fallback(strings.TrimSpace(includePathFilter), "all"),
						fallback(strings.TrimSpace(excludePathFilter), "none"),
						fallback(strings.TrimSpace(excludeNameFilter), "none"),
						inventoryIgnoreSummary(options.respectGitIgnore, ignoreFileFilter),
						inventorySizeSummary(options.minimumSize, options.maximumSize),
						duplicateMode,
						inventoryTraversalSummary(traversalOptions),
						inventoryWizardErrorSummary(errorMode, options.errorOutput),
						options.output,
						inventoryOverwriteNote(options.output),
					)
				}, &primarySource),
			huh.NewConfirm().
				Title("Create this inventory?").
				Affirmative("Create CSV").
				Negative("Cancel").
				Value(&confirmed),
		).Title("Export"),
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
		return "default"
	}
	return strings.Join(labels, ", ")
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
		return "all"
	}
}

func inventoryOverwriteNote(path string) string {
	if _, err := os.Lstat(path); err == nil {
		return " (will be replaced)"
	}
	return ""
}

func inventoryIgnoreSummary(respectGitIgnore bool, ignoreFiles string) string {
	var values []string
	if respectGitIgnore {
		values = append(values, ".gitignore")
	}
	if ignoreFiles = strings.TrimSpace(ignoreFiles); ignoreFiles != "" {
		values = append(values, ignoreFiles)
	}
	if len(values) == 0 {
		return "none"
	}
	return strings.Join(values, ", ")
}

func inventoryWizardErrorSummary(mode, output string) string {
	if mode != "skip" {
		return "stop on first error"
	}
	if output = strings.TrimSpace(output); output != "" {
		return "skip; report " + output
	}
	return "skip; no report file"
}
