package cmd

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	inventorycompare "github.com/manuelkienlein/goarchive/internal/inventorycompare"

	"github.com/spf13/cobra"
)

type inventoryCompareOptions struct {
	output  string
	changes []string
	force   bool
}

func newInventoryCompareCmd() *cobra.Command {
	options := inventoryCompareOptions{output: "-"}
	command := &cobra.Command{
		Use:         "compare <old.csv> <new.csv>",
		Short:       "Compare two inventory CSV snapshots",
		Args:        cobra.ExactArgs(2),
		Annotations: map[string]string{skipConfigAnnotation: "true"},
		RunE: func(cmd *cobra.Command, arguments []string) error {
			includedChanges, err := parseInventoryChangeFilters(options.changes)
			if err != nil {
				return err
			}

			oldPath, err := filepath.Abs(arguments[0])
			if err != nil {
				return fmt.Errorf("resolve old inventory path: %w", err)
			}
			newPath, err := filepath.Abs(arguments[1])
			if err != nil {
				return fmt.Errorf("resolve new inventory path: %w", err)
			}
			oldRecords, err := readInventoryComparisonCSV(oldPath)
			if err != nil {
				return fmt.Errorf("read old inventory: %w", err)
			}
			newRecords, err := readInventoryComparisonCSV(newPath)
			if err != nil {
				return fmt.Errorf("read new inventory: %w", err)
			}

			result := inventorycompare.Compare(oldRecords, newRecords)
			differences := filterInventoryDifferences(result.Differences, includedChanges)
			outputPath := strings.TrimSpace(options.output)
			if outputPath == "" {
				return errors.New("--output cannot be empty")
			}
			if outputPath != "-" {
				outputPath, err = filepath.Abs(outputPath)
				if err != nil {
					return fmt.Errorf("resolve comparison output path: %w", err)
				}
				if sameCleanPath(outputPath, oldPath) || sameCleanPath(outputPath, newPath) {
					return errors.New("comparison output must not replace an input inventory")
				}
				if err := validateInventoryDestination(outputPath, options.force); err != nil {
					return err
				}
			}

			if outputPath == "-" {
				if err := writeInventoryComparisonCSV(cmd.OutOrStdout(), differences); err != nil {
					return err
				}
				return writeInventoryComparisonSummary(cmd.ErrOrStderr(), result, len(differences), "stdout")
			}
			if err := writeInventoryOutputFile(outputPath, options.force, func(writer io.Writer) error {
				return writeInventoryComparisonCSV(writer, differences)
			}); err != nil {
				return err
			}
			return writeInventoryComparisonSummary(cmd.OutOrStdout(), result, len(differences), outputPath)
		},
	}
	flags := command.Flags()
	flags.StringVarP(&options.output, "output", "o", "-", "comparison CSV path, or - for stdout")
	flags.StringSliceVar(
		&options.changes,
		"change",
		nil,
		"change type to include: added, removed, modified, moved, duplicate_created, duplicate_removed, duplicate_copies_added, or duplicate_copies_removed (repeatable)",
	)
	flags.BoolVarP(&options.force, "force", "f", false, "replace an existing comparison CSV")
	return command
}

func readInventoryComparisonCSV(fileName string) ([]inventorycompare.Record, error) {
	file, err := os.Open(fileName)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	columns, err := inventoryComparisonColumns(header)
	if err != nil {
		return nil, err
	}

	var records []inventorycompare.Record
	seenPaths := make(map[string]struct{})
	for line := 2; ; line++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV line %d: %w", line, err)
		}
		pathValue, err := inventoryCSVValue(record, columns["path"], line, "path")
		if err != nil {
			return nil, err
		}
		checksum, err := inventoryCSVValue(record, columns["checksum"], line, "checksum")
		if err != nil {
			return nil, err
		}
		sizeValue, err := inventoryCSVValue(record, columns["size_bytes"], line, "size_bytes")
		if err != nil {
			return nil, err
		}
		pathValue = strings.TrimSpace(pathValue)
		checksum = strings.ToLower(strings.TrimSpace(checksum))
		if pathValue == "" || checksum == "" {
			return nil, fmt.Errorf("CSV line %d requires non-empty path and checksum", line)
		}
		if _, duplicate := seenPaths[pathValue]; duplicate {
			return nil, fmt.Errorf("CSV line %d repeats path %q", line, pathValue)
		}
		seenPaths[pathValue] = struct{}{}
		size, err := strconv.ParseInt(strings.TrimSpace(sizeValue), 10, 64)
		if err != nil || size < 0 {
			return nil, fmt.Errorf("CSV line %d has invalid size_bytes %q", line, sizeValue)
		}
		if algorithmColumn, exists := columns["checksum_algorithm"]; exists {
			algorithm, err := inventoryCSVValue(record, algorithmColumn, line, "checksum_algorithm")
			if err != nil {
				return nil, err
			}
			if algorithm = strings.ToLower(strings.TrimSpace(algorithm)); algorithm != "" && algorithm != "sha256" {
				return nil, fmt.Errorf("CSV line %d uses unsupported checksum algorithm %q", line, algorithm)
			}
		}
		records = append(records, inventorycompare.Record{Path: pathValue, Checksum: checksum, Size: size})
	}
	return records, nil
}

func inventoryComparisonColumns(header []string) (map[string]int, error) {
	columns := make(map[string]int, len(header))
	for index, value := range header {
		value = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, "\ufeff")))
		if value == "" {
			continue
		}
		if _, exists := columns[value]; exists {
			return nil, fmt.Errorf("inventory CSV contains duplicate column %q", value)
		}
		columns[value] = index
	}
	for _, required := range []string{"path", "size_bytes", "checksum"} {
		if _, exists := columns[required]; !exists {
			return nil, fmt.Errorf("inventory CSV lacks required column %q", required)
		}
	}
	return columns, nil
}

func inventoryCSVValue(record []string, index, line int, column string) (string, error) {
	if index >= len(record) {
		return "", fmt.Errorf("CSV line %d lacks value for %q", line, column)
	}
	return record[index], nil
}

func writeInventoryComparisonCSV(writer io.Writer, differences []inventorycompare.Difference) error {
	csvWriter := csv.NewWriter(writer)
	if err := csvWriter.Write([]string{
		"change", "old_path", "new_path", "checksum", "old_checksum", "new_checksum",
		"old_size_bytes", "new_size_bytes", "old_duplicate_copies", "new_duplicate_copies",
	}); err != nil {
		return fmt.Errorf("write comparison CSV header: %w", err)
	}
	for _, difference := range differences {
		if err := csvWriter.Write([]string{
			string(difference.Change), difference.OldPath, difference.NewPath, difference.Checksum,
			difference.OldChecksum, difference.NewChecksum,
			optionalInventoryInt64(difference.OldSize, difference.OldPath != ""),
			optionalInventoryInt64(difference.NewSize, difference.NewPath != ""),
			strconv.Itoa(difference.OldDuplicateCopies), strconv.Itoa(difference.NewDuplicateCopies),
		}); err != nil {
			return fmt.Errorf("write comparison CSV record: %w", err)
		}
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		return fmt.Errorf("flush comparison CSV: %w", err)
	}
	return nil
}

func optionalInventoryInt64(value int64, present bool) string {
	if !present {
		return ""
	}
	return strconv.FormatInt(value, 10)
}

func parseInventoryChangeFilters(values []string) (map[inventorycompare.ChangeType]struct{}, error) {
	valid := make(map[inventorycompare.ChangeType]struct{}, len(inventorycompare.ChangeTypes))
	for _, change := range inventorycompare.ChangeTypes {
		valid[change] = struct{}{}
	}
	included := make(map[inventorycompare.ChangeType]struct{})
	for _, raw := range values {
		for _, value := range strings.Split(raw, ",") {
			change := inventorycompare.ChangeType(strings.ToLower(strings.TrimSpace(value)))
			if change == "" {
				continue
			}
			if _, exists := valid[change]; !exists {
				return nil, fmt.Errorf("unknown --change value %q", value)
			}
			included[change] = struct{}{}
		}
	}
	return included, nil
}

func filterInventoryDifferences(
	differences []inventorycompare.Difference,
	included map[inventorycompare.ChangeType]struct{},
) []inventorycompare.Difference {
	if len(included) == 0 {
		return differences
	}
	result := make([]inventorycompare.Difference, 0, len(differences))
	for _, difference := range differences {
		if _, exists := included[difference.Change]; exists {
			result = append(result, difference)
		}
	}
	return result
}

func writeInventoryComparisonSummary(
	writer io.Writer,
	result inventorycompare.Result,
	exported int,
	destination string,
) error {
	duplicateChanges := result.Counts[inventorycompare.ChangeDuplicateCreated] +
		result.Counts[inventorycompare.ChangeDuplicateRemoved] +
		result.Counts[inventorycompare.ChangeDuplicateCopiesAdded] +
		result.Counts[inventorycompare.ChangeDuplicateCopiesRemoved]
	return writeSummary(
		writer,
		"Inventories compared",
		summaryItem("Added", result.Counts[inventorycompare.ChangeAdded]),
		summaryItem("Removed", result.Counts[inventorycompare.ChangeRemoved]),
		summaryItem("Modified", result.Counts[inventorycompare.ChangeModified]),
		summaryItem("Moved", result.Counts[inventorycompare.ChangeMoved]),
		summaryItem("Duplicate changes", duplicateChanges),
		summaryItem("Exported rows", exported),
		summaryItem("Destination", destination),
	)
}

func sameCleanPath(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}
