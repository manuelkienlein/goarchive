package cmd

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"

	"github.com/spf13/cobra"
)

type inventoryOptions struct {
	output           string
	types            []string
	includeTypes     []string
	excludeTypes     []string
	excludeDirs      []string
	includePaths     []string
	excludePaths     []string
	excludeNames     []string
	ignoreFiles      []string
	onError          string
	errorOutput      string
	minimumSize      string
	maximumSize      string
	duplicatesOnly   bool
	uniqueOnly       bool
	duplicateDetails bool
	followSymlinks   bool
	ignoreHidden     bool
	force            bool
}

func newInventoryCmd(service app.InventoryService, ui *uiOptions) *cobra.Command {
	command := &cobra.Command{
		Use:     "inventory",
		Aliases: []string{"inv"},
		Short:   "Create and compare file inventories",
	}
	command.AddCommand(
		newInventoryCreateCmd(service, ui),
		newInventoryCompareCmd(),
	)
	return command
}

func newInventoryCreateCmd(service app.InventoryService, ui *uiOptions) *cobra.Command {
	options := inventoryOptions{output: "inventory.csv", onError: "fail"}
	command := &cobra.Command{
		Use:   "create [path]...",
		Short: "Catalog and filter files as CSV",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, paths []string) error {
			if service == nil {
				return pendingFeature("inventory")
			}

			if len(paths) == 0 && !inventoryFlagsChanged(cmd) && ui.canPrompt(cmd) {
				var err error
				paths, err = runInventoryWizard(cmd, ui, &options)
				if err != nil {
					return err
				}
			}
			if len(paths) == 0 {
				paths = []string{"."}
			}

			minimumSize, err := parseInventoryByteSize(options.minimumSize)
			if err != nil {
				return fmt.Errorf("parse --min-size: %w", err)
			}
			maximumSize, err := parseInventoryByteSize(options.maximumSize)
			if err != nil {
				return fmt.Errorf("parse --max-size: %w", err)
			}
			if maximumSize > 0 && minimumSize > maximumSize {
				return fmt.Errorf("--min-size cannot exceed --max-size")
			}
			onError, err := parseInventoryErrorMode(options.onError)
			if err != nil {
				return err
			}
			errorOutputPath := strings.TrimSpace(options.errorOutput)
			if errorOutputPath != "" && onError != "skip" {
				return fmt.Errorf("--error-output requires --on-error=skip")
			}

			outputPath := options.output
			var excluded []string
			if outputPath != "-" {
				outputPath, err = filepath.Abs(outputPath)
				if err != nil {
					return fmt.Errorf("resolve output path: %w", err)
				}
				if err := validateInventoryDestination(outputPath, options.force); err != nil {
					return err
				}
				excluded = []string{outputPath}
			}
			if errorOutputPath == "-" {
				return fmt.Errorf("--error-output must be a file path")
			}
			if errorOutputPath != "" {
				errorOutputPath, err = filepath.Abs(errorOutputPath)
				if err != nil {
					return fmt.Errorf("resolve error output path: %w", err)
				}
				if outputPath != "-" && filepath.Clean(errorOutputPath) == filepath.Clean(outputPath) {
					return fmt.Errorf("--output and --error-output must be different files")
				}
				if err := validateInventoryDestination(errorOutputPath, options.force); err != nil {
					return fmt.Errorf("error output: %w", err)
				}
				excluded = append(excluded, errorOutputPath)
			}

			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			result, err := service.Inventory(progressRun.Context(), app.InventoryRequest{
				Paths:               paths,
				FollowSymlinks:      options.followSymlinks,
				IgnoreHidden:        options.ignoreHidden,
				ExcludePaths:        excluded,
				IncludePathPatterns: options.includePaths,
				ExcludePathPatterns: options.excludePaths,
				ExcludeNames:        options.excludeNames,
				ExcludeDirectories:  options.excludeDirs,
				IgnoreFiles:         options.ignoreFiles,
				ContinueOnError:     onError == "skip",
				Filter: app.InventoryFilter{
					Types:          inventoryIncludedTypes(&options),
					ExcludeTypes:   options.excludeTypes,
					MinimumSize:    minimumSize,
					MaximumSize:    maximumSize,
					DuplicatesOnly: options.duplicatesOnly,
					UniqueOnly:     options.uniqueOnly,
				},
				Progress: progressRun.Reporter(),
			})
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("build inventory: %w", err)
			}
			if errorOutputPath != "" {
				if err := writeInventoryErrorCSVFile(errorOutputPath, result.Errors, options.force); err != nil {
					return err
				}
			}

			if outputPath == "-" {
				if err := writeInventoryCSVWithDetails(cmd.OutOrStdout(), result.Entries, options.duplicateDetails); err != nil {
					return err
				}
				_, err = fmt.Fprintf(
					cmd.ErrOrStderr(),
					"Exported %d of %d files (%s) to stdout%s\n",
					len(result.Entries), result.ScannedFiles, humanBytes(result.ExportedBytes),
					inventoryErrorSummary(result.Errors, errorOutputPath),
				)
				return err
			}

			if err := writeInventoryCSVFile(outputPath, result.Entries, options.force, options.duplicateDetails); err != nil {
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Exported %d of %d files (%s of %s) to %s%s\n",
				len(result.Entries), result.ScannedFiles,
				humanBytes(result.ExportedBytes), humanBytes(result.ScannedBytes), outputPath,
				inventoryErrorSummary(result.Errors, errorOutputPath),
			)
			return err
		},
	}

	flags := command.Flags()
	flags.StringVarP(&options.output, "output", "o", "inventory.csv", "CSV output path, or - for stdout")
	flags.StringSliceVarP(&options.types, "type", "t", nil, "file type, format, extension, or media type to include (repeatable)")
	flags.StringSliceVar(&options.includeTypes, "include-type", nil, "file type, format, extension, or media type to include (repeatable)")
	flags.StringSliceVar(&options.excludeTypes, "exclude-type", nil, "file type, format, extension, or media type to exclude (repeatable)")
	flags.StringSliceVar(&options.excludeDirs, "exclude-dir", nil, "directory name or relative path pattern to exclude (repeatable)")
	flags.StringSliceVar(&options.includePaths, "include-path", nil, "root-relative path pattern to include (repeatable, supports **)")
	flags.StringSliceVar(&options.excludePaths, "exclude-path", nil, "root-relative path pattern to exclude (repeatable, supports **)")
	flags.StringSliceVar(&options.excludeNames, "exclude-name", nil, "file name pattern to exclude (repeatable)")
	flags.StringSliceVar(&options.ignoreFiles, "ignore-file", nil, "additional gitignore-style rule file (repeatable)")
	flags.StringVar(&options.onError, "on-error", "fail", "error handling for unreadable paths: fail or skip")
	flags.StringVar(&options.errorOutput, "error-output", "", "CSV report for skipped path errors (requires --on-error=skip)")
	flags.StringVar(&options.minimumSize, "min-size", "", "minimum file size, for example 10MiB")
	flags.StringVar(&options.maximumSize, "max-size", "", "maximum file size, for example 1GiB")
	flags.BoolVar(&options.duplicatesOnly, "duplicates", false, "export only files whose SHA-256 occurs more than once")
	flags.BoolVar(&options.uniqueOnly, "unique", false, "export only files whose SHA-256 occurs once")
	flags.BoolVar(&options.duplicateDetails, "duplicate-details", false, "add duplicate cleanup metadata and a keeper recommendation")
	flags.BoolVar(&options.followSymlinks, "follow-symlinks", false, "follow symbolic links")
	flags.BoolVar(&options.ignoreHidden, "ignore-hidden", false, "ignore hidden files, directories, and common OS metadata")
	flags.BoolVarP(&options.force, "force", "f", false, "replace an existing output file")
	command.MarkFlagsMutuallyExclusive("duplicates", "unique")
	return command
}

func inventoryFlagsChanged(command *cobra.Command) bool {
	for _, name := range []string{
		"output", "type", "include-type", "exclude-type", "exclude-dir", "include-path", "exclude-path", "exclude-name", "ignore-file", "on-error", "error-output", "min-size", "max-size", "duplicates", "unique", "duplicate-details", "follow-symlinks", "ignore-hidden", "force",
	} {
		if command.Flags().Changed(name) {
			return true
		}
	}
	return false
}

func inventoryIncludedTypes(options *inventoryOptions) []string {
	result := make([]string, 0, len(options.types)+len(options.includeTypes))
	result = append(result, options.types...)
	return append(result, options.includeTypes...)
}

func writeInventoryCSV(writer io.Writer, entries []app.InventoryEntry) error {
	return writeInventoryCSVWithDetails(writer, entries, false)
}

func writeInventoryCSVWithDetails(writer io.Writer, entries []app.InventoryEntry, duplicateDetails bool) error {
	csvWriter := csv.NewWriter(writer)
	header := []string{
		"path", "directory", "name", "extension", "size_bytes", "size_human",
		"type", "format", "media_type", "checksum_algorithm", "checksum",
		"duplicate",
	}
	if duplicateDetails {
		header = append(header,
			"duplicate_group", "duplicate_copies", "duplicate_wasted_bytes",
			"oldest_copy", "newest_copy", "keeper_candidate",
		)
	} else {
		header = append(header, "duplicate_copies")
	}
	header = append(header, "modified_at", "mode")
	if err := csvWriter.Write(header); err != nil {
		return fmt.Errorf("write CSV header: %w", err)
	}
	for _, entry := range entries {
		record := []string{
			entry.Path,
			entry.Directory,
			entry.Name,
			entry.Extension,
			strconv.FormatInt(entry.Size, 10),
			humanBytes(entry.Size),
			entry.Type,
			entry.Format,
			entry.MediaType,
			"sha256",
			entry.Checksum,
			strconv.FormatBool(entry.Duplicate),
		}
		if duplicateDetails {
			record = append(record,
				entry.DuplicateGroup,
				strconv.Itoa(entry.DuplicateCopies),
				strconv.FormatInt(entry.DuplicateWastedBytes, 10),
				entry.OldestCopy,
				entry.NewestCopy,
				strconv.FormatBool(entry.KeeperCandidate),
			)
		} else {
			record = append(record, strconv.Itoa(entry.DuplicateCopies))
		}
		record = append(record, entry.ModifiedAt, entry.Mode)
		if err := csvWriter.Write(record); err != nil {
			return fmt.Errorf("write CSV record for %q: %w", entry.Path, err)
		}
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		return fmt.Errorf("flush CSV: %w", err)
	}
	return nil
}

func writeInventoryErrorCSV(writer io.Writer, inventoryErrors []app.InventoryError) error {
	csvWriter := csv.NewWriter(writer)
	if err := csvWriter.Write([]string{"path", "operation", "error"}); err != nil {
		return fmt.Errorf("write error CSV header: %w", err)
	}
	for _, inventoryError := range inventoryErrors {
		if err := csvWriter.Write([]string{inventoryError.Path, inventoryError.Operation, inventoryError.Message}); err != nil {
			return fmt.Errorf("write error CSV record for %q: %w", inventoryError.Path, err)
		}
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		return fmt.Errorf("flush error CSV: %w", err)
	}
	return nil
}

func writeInventoryCSVFile(path string, entries []app.InventoryEntry, force, duplicateDetails bool) (returnErr error) {
	return writeInventoryOutputFile(path, force, func(writer io.Writer) error {
		return writeInventoryCSVWithDetails(writer, entries, duplicateDetails)
	})
}

func writeInventoryErrorCSVFile(path string, inventoryErrors []app.InventoryError, force bool) error {
	return writeInventoryOutputFile(path, force, func(writer io.Writer) error {
		return writeInventoryErrorCSV(writer, inventoryErrors)
	})
}

func writeInventoryOutputFile(path string, force bool, write func(io.Writer) error) (returnErr error) {
	if err := validateInventoryDestination(path, force); err != nil {
		return err
	}
	existed := false
	if _, err := os.Lstat(path); err == nil {
		existed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect output file %q: %w", path, err)
	}

	flags := os.O_WRONLY | os.O_CREATE
	if force {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("output file %q already exists; use --force to replace it", path)
		}
		return fmt.Errorf("create output file %q: %w", path, err)
	}
	created := !existed
	defer func() {
		if err := file.Close(); returnErr == nil && err != nil {
			returnErr = fmt.Errorf("close output file %q: %w", path, err)
		}
		if returnErr != nil && created {
			_ = os.Remove(path)
		}
	}()
	if err := write(file); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync output file %q: %w", path, err)
	}
	return nil
}

func parseInventoryErrorMode(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "fail", "skip":
		return value, nil
	default:
		return "", fmt.Errorf("invalid --on-error value %q: expected fail or skip", value)
	}
}

func inventoryErrorSummary(inventoryErrors []app.InventoryError, outputPath string) string {
	if len(inventoryErrors) == 0 {
		return ""
	}
	if outputPath == "" {
		return fmt.Sprintf("; skipped %d path errors", len(inventoryErrors))
	}
	return fmt.Sprintf("; skipped %d path errors (report: %s)", len(inventoryErrors), outputPath)
}

func validateInventoryDestination(path string, force bool) error {
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("inspect output directory for %q: %w", path, err)
	}
	if !parent.IsDir() {
		return fmt.Errorf("output parent for %q is not a directory", path)
	}

	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect output file %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("output path %q is not a regular file", path)
	}
	if !force {
		return fmt.Errorf("output file %q already exists; use --force to replace it", path)
	}
	return nil
}

var inventoryByteSizePattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([kmgtpe]?i?b)?$`)

func parseInventoryByteSize(value string) (int64, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return 0, nil
	}
	matches := inventoryByteSizePattern.FindStringSubmatch(value)
	if matches == nil {
		return 0, fmt.Errorf("invalid byte size %q", value)
	}
	number, err := strconv.ParseFloat(matches[1], 64)
	if err != nil {
		return 0, fmt.Errorf("invalid byte size %q: %w", value, err)
	}
	multipliers := map[string]float64{
		"": 1, "b": 1,
		"kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12, "pb": 1e15, "eb": 1e18,
		"kib": 1 << 10, "mib": 1 << 20, "gib": 1 << 30, "tib": 1 << 40, "pib": 1 << 50, "eib": 1 << 60,
	}
	bytes := number * multipliers[matches[2]]
	if bytes < 0 || bytes > math.MaxInt64 {
		return 0, fmt.Errorf("byte size %q is outside the supported range", value)
	}
	return int64(bytes), nil
}
