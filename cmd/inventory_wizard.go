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
			huh.NewConfirm().
				Title("Follow symbolic links?").
				Value(&options.followSymlinks),
			huh.NewConfirm().
				Title("Ignore hidden files and directories?").
				Description("Skip names beginning with a dot.").
				Value(&options.ignoreHidden),
		).Title("Filters"),
		huh.NewGroup(
			huh.NewInput().
				Title("CSV output").
				Value(&options.output).
				Validate(validateInventoryOutput),
			huh.NewNote().
				Title("Review").
				DescriptionFunc(func() string {
					paths := append([]string{primarySource}, splitSourcePaths(additionalSources)...)
					return fmt.Sprintf(
						"Sources:\n  %s\nInclude types: %s\nExclude types: %s\nExclude directories: %s\nSize: %s\nDuplicates: %s\nHidden: %s\nOutput: %s%s",
						strings.Join(paths, "\n  "),
						fallback(strings.TrimSpace(includeTypeFilter), "all"),
						fallback(strings.TrimSpace(excludeTypeFilter), "none"),
						fallback(strings.TrimSpace(excludeDirectoryFilter), "none"),
						inventorySizeSummary(options.minimumSize, options.maximumSize),
						duplicateMode,
						inventoryHiddenSummary(options.ignoreHidden),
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
	options.duplicatesOnly = duplicateMode == "duplicates"
	options.uniqueOnly = duplicateMode == "unique"
	options.output = strings.TrimSpace(options.output)
	if _, err := os.Lstat(options.output); err == nil {
		options.force = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect output path %q: %w", options.output, err)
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

func inventoryHiddenSummary(ignore bool) string {
	if ignore {
		return "ignored"
	}
	return "included"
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
