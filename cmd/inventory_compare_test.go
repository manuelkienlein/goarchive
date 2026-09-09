package cmd

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manuelkienlein/goarchive/internal/app"
)

func TestInventoryCompareCommandWritesCentralChangeCSV(t *testing.T) {
	root := t.TempDir()
	oldPath := filepath.Join(root, "old.csv")
	newPath := filepath.Join(root, "new.csv")
	writeInventoryTestCSV(t, oldPath, []app.InventoryEntry{
		inventoryTestEntry("/same.txt", "a", 10),
		inventoryTestEntry("/modified.txt", "b", 20),
		inventoryTestEntry("/removed.txt", "c", 30),
		inventoryTestEntry("/old/location.txt", "d", 40),
		inventoryTestEntry("/duplicates/a.txt", "e", 50),
		inventoryTestEntry("/duplicates/b.txt", "e", 50),
	})
	writeInventoryTestCSV(t, newPath, []app.InventoryEntry{
		inventoryTestEntry("/same.txt", "a", 10),
		inventoryTestEntry("/modified.txt", "f", 21),
		inventoryTestEntry("/added.txt", "g", 31),
		inventoryTestEntry("/new/location.txt", "d", 40),
		inventoryTestEntry("/duplicates/a.txt", "e", 50),
		inventoryTestEntry("/new-duplicates/a.txt", "h", 60),
		inventoryTestEntry("/new-duplicates/b.txt", "h", 60),
	})

	var stdout, stderr bytes.Buffer
	command := NewRootCmd(&stdout, &stderr)
	command.SetArgs([]string{"inventory", "compare", oldPath, newPath})
	if err := command.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 10 {
		t.Fatalf("comparison records = %d, want header plus 9 changes: %#v", len(records), records)
	}
	columns := csvColumns(records[0])
	counts := make(map[string]int)
	for _, record := range records[1:] {
		counts[record[columns["change"]]]++
	}
	for change, want := range map[string]int{
		"added": 3, "removed": 2, "modified": 1, "moved": 1,
		"duplicate_created": 1, "duplicate_removed": 1,
	} {
		if counts[change] != want {
			t.Errorf("count[%s] = %d, want %d", change, counts[change], want)
		}
	}
	requireSummaryValue(t, stderr.String(), "Added", "3")
	requireSummaryValue(t, stderr.String(), "Moved", "1")
	requireSummaryValue(t, stderr.String(), "Exported rows", "9")
}

func TestInventoryCompareCommandFiltersChangesAndWritesFile(t *testing.T) {
	root := t.TempDir()
	oldPath := filepath.Join(root, "old.csv")
	newPath := filepath.Join(root, "new.csv")
	outputPath := filepath.Join(root, "comparison.csv")
	writeInventoryTestCSV(t, oldPath, []app.InventoryEntry{
		inventoryTestEntry("/modified", "a", 10),
		inventoryTestEntry("/old", "b", 20),
		inventoryTestEntry("/removed", "c", 30),
	})
	writeInventoryTestCSV(t, newPath, []app.InventoryEntry{
		inventoryTestEntry("/modified", "d", 11),
		inventoryTestEntry("/new", "b", 20),
		inventoryTestEntry("/added", "e", 40),
	})

	command := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	command.SetArgs([]string{
		"inventory", "compare", oldPath, newPath,
		"--change", "modified,moved",
		"--output", outputPath,
	})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("filtered comparison = %#v", records)
	}
	columns := csvColumns(records[0])
	if records[1][columns["change"]] != "modified" || records[2][columns["change"]] != "moved" {
		t.Errorf("filtered comparison = %#v", records)
	}
}

func TestInventoryCompareRejectsMalformedCSVAndInputOverwrite(t *testing.T) {
	root := t.TempDir()
	validPath := filepath.Join(root, "valid.csv")
	invalidPath := filepath.Join(root, "invalid.csv")
	writeInventoryTestCSV(t, validPath, []app.InventoryEntry{inventoryTestEntry("/file", "a", 1)})
	if err := os.WriteFile(invalidPath, []byte("path,size_bytes\n/file,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	command := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", "compare", invalidPath, validPath})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("malformed comparison error = %v", err)
	}

	command = NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", "compare", validPath, validPath, "--output", validPath, "--force"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "must not replace") {
		t.Fatalf("overwrite comparison error = %v", err)
	}

	command = NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", "compare", validPath, validPath, "--change", "unknown"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "unknown --change") {
		t.Fatalf("change filter error = %v", err)
	}
}

func writeInventoryTestCSV(t *testing.T, fileName string, entries []app.InventoryEntry) {
	t.Helper()
	file, err := os.Create(fileName)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeInventoryCSV(file, entries); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func inventoryTestEntry(path, checksumSeed string, size int64) app.InventoryEntry {
	checksum := strings.Repeat(checksumSeed, 64)
	return app.InventoryEntry{Path: path, Size: size, Checksum: checksum, DuplicateCopies: 1}
}
