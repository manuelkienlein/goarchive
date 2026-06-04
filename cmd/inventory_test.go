package cmd

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInventoryCommandWritesFilteredCSV(t *testing.T) {
	root := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("duplicate image")...)
	if err := os.WriteFile(filepath.Join(root, "a.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.data"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(root, "inventory.csv")
	if err := os.WriteFile(output, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	command := NewRootCmd(&stdout, &stderr)
	command.SetArgs([]string{
		"inventory", root,
		"--type", "png",
		"--min-size", "10B",
		"--duplicates",
		"--output", output,
		"--force",
	})
	if err := command.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Exported 2 of 3 files") {
		t.Errorf("stdout = %q", stdout.String())
	}

	file, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("CSV records = %d, want header plus two files: %#v", len(records), records)
	}
	columns := csvColumns(records[0])
	for _, name := range []string{"path", "name", "size_bytes", "type", "format", "media_type", "checksum", "duplicate", "duplicate_copies"} {
		if _, exists := columns[name]; !exists {
			t.Errorf("CSV header lacks %q: %#v", name, records[0])
		}
	}
	for _, record := range records[1:] {
		if record[columns["format"]] != "png" || record[columns["type"]] != "image" {
			t.Errorf("format columns = %#v", record)
		}
		if record[columns["duplicate"]] != "true" || record[columns["duplicate_copies"]] != "2" {
			t.Errorf("duplicate columns = %#v", record)
		}
		if len(record[columns["checksum"]]) != 64 {
			t.Errorf("checksum = %q", record[columns["checksum"]])
		}
	}
}

func TestInventoryCommandDoesNotReplaceOutputWithoutForce(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(root, "inventory.csv")
	if err := os.WriteFile(output, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}

	command := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", root, "--output", output})
	err := command.Execute()
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("Execute() error = %v, want --force hint", err)
	}
	contents, readErr := os.ReadFile(output)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(contents) != "keep me" {
		t.Errorf("existing output was changed to %q", contents)
	}
}

func TestInventoryCommandCanWriteCSVToStdout(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	command := NewRootCmd(&stdout, &stderr)
	command.SetArgs([]string{"inventory", root, "--output", "-"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatalf("stdout is not pure CSV: %v; output = %q", err, stdout.String())
	}
	if len(records) != 2 || records[1][csvColumns(records[0])["name"]] != "source.txt" {
		t.Errorf("stdout records = %#v", records)
	}
	if !strings.Contains(stderr.String(), "Exported 1 of 1 files") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestParseInventoryByteSize(t *testing.T) {
	for input, want := range map[string]int64{
		"":      0,
		"10MB":  10_000_000,
		"10MiB": 10 * 1024 * 1024,
		"1.5GB": 1_500_000_000,
	} {
		got, err := parseInventoryByteSize(input)
		if err != nil || got != want {
			t.Errorf("parseInventoryByteSize(%q) = %d, %v; want %d", input, got, err, want)
		}
	}
	for _, input := range []string{"-1MB", "many", "12XB"} {
		if _, err := parseInventoryByteSize(input); err == nil {
			t.Errorf("parseInventoryByteSize(%q) succeeded", input)
		}
	}
}

func csvColumns(header []string) map[string]int {
	result := make(map[string]int, len(header))
	for index, name := range header {
		result[name] = index
	}
	return result
}
