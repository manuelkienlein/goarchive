package cmd

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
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
		"inventory", "create", root,
		"--type", "png",
		"--min-size", "10B",
		"--duplicates",
		"--output", output,
		"--force",
	})
	if err := command.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	requireSummaryValue(t, stdout.String(), "Files", "2 of 3")
	requireSummaryValue(t, stdout.String(), "Destination", output)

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
	wantHeader := "path,directory,name,extension,size_bytes,size_human,type,format,media_type,checksum_algorithm,checksum,duplicate,duplicate_copies,modified_at,mode"
	if got := strings.Join(records[0], ","); got != wantHeader {
		t.Errorf("default CSV header = %q, want unchanged header %q", got, wantHeader)
	}
	for _, name := range []string{"path", "name", "size_bytes", "type", "format", "media_type", "checksum", "duplicate", "duplicate_copies"} {
		if _, exists := columns[name]; !exists {
			t.Errorf("CSV header lacks %q: %#v", name, records[0])
		}
	}
	for _, name := range []string{"duplicate_group", "duplicate_wasted_bytes", "oldest_copy", "newest_copy", "keeper_candidate"} {
		if _, exists := columns[name]; exists {
			t.Errorf("default CSV unexpectedly contains opt-in column %q: %#v", name, records[0])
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

func TestInventoryCommandCanAddDuplicateDetails(t *testing.T) {
	root := t.TempDir()
	payload := []byte("duplicate payload")
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stdout bytes.Buffer
	command := NewRootCmd(&stdout, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", "create", root, "--duplicate-details", "--output", "-"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	columns := csvColumns(records[0])
	for _, name := range []string{"duplicate_group", "duplicate_wasted_bytes", "oldest_copy", "newest_copy", "keeper_candidate"} {
		if _, exists := columns[name]; !exists {
			t.Fatalf("detailed CSV lacks %q: %#v", name, records[0])
		}
	}
	keeperCandidates := 0
	for _, record := range records[1:] {
		if record[columns["duplicate_group"]] == "" || record[columns["duplicate_wasted_bytes"]] != strconv.Itoa(len(payload)) {
			t.Errorf("duplicate details = %#v", record)
		}
		if record[columns["keeper_candidate"]] == "true" {
			keeperCandidates++
		}
	}
	if keeperCandidates != 1 {
		t.Errorf("keeper candidates = %d, want one", keeperCandidates)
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
	command.SetArgs([]string{"inventory", "create", root, "--output", output})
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
	command.SetArgs([]string{"inventory", "create", root, "--output", "-"})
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
	requireSummaryValue(t, stderr.String(), "Files", "1 of 1")
	requireSummaryValue(t, stderr.String(), "Destination", "stdout")
}

func TestInventoryCommandCanIgnoreHiddenEntries(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "visible.txt"), []byte("visible"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hidden.txt"), []byte("hidden"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("finder metadata"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Thumbs.db"), []byte("windows metadata"), 0o600); err != nil {
		t.Fatal(err)
	}
	hiddenDirectory := filepath.Join(root, ".private")
	if err := os.Mkdir(hiddenDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hiddenDirectory, "nested.txt"), []byte("nested"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	command := NewRootCmd(&stdout, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", "create", root, "--ignore-hidden", "--output", "-"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1][csvColumns(records[0])["name"]] != "visible.txt" {
		t.Errorf("CSV records = %#v", records)
	}
}

func TestInventoryCommandSupportsIncludeExcludeAndDirectoryFilters(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "photo.png"), []byte("\x89PNG\r\n\x1a\npng"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.jpg"), []byte("\xff\xd8\xffjpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	excludedDirectory := filepath.Join(root, "vendor")
	if err := os.Mkdir(excludedDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(excludedDirectory, "copy.png"), []byte("\x89PNG\r\n\x1a\npng"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	command := NewRootCmd(&stdout, &bytes.Buffer{})
	command.SetArgs([]string{
		"inventory", "create", root,
		"--include-type", "image",
		"--exclude-type", "jpg",
		"--exclude-dir", "vendor",
		"--output", "-",
	})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1][csvColumns(records[0])["name"]] != "photo.png" {
		t.Errorf("CSV records = %#v", records)
	}
}

func TestInventoryCommandSupportsPathNameAndIgnoreFilters(t *testing.T) {
	root := t.TempDir()
	for fileName, contents := range map[string]string{
		filepath.Join("photos", "keep.png"): "keep",
		filepath.Join("photos", "drop.tmp"): "drop",
		filepath.Join("docs", "other.png"):  "other",
	} {
		path := filepath.Join(root, fileName)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ignoreFile := filepath.Join(root, ".archiveignore")
	if err := os.WriteFile(ignoreFile, []byte(".archiveignore\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	command := NewRootCmd(&stdout, &bytes.Buffer{})
	command.SetArgs([]string{
		"inventory", "create", root,
		"--include-path", "photos/**",
		"--exclude-name", "*.tmp",
		"--ignore-file", ignoreFile,
		"--output", "-",
	})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1][csvColumns(records[0])["name"]] != "keep.png" {
		t.Errorf("CSV records = %#v", records)
	}
}

func TestInventoryCommandNoLongerExposesRespectGitIgnoreFlag(t *testing.T) {
	command := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	command.SetArgs([]string{"inventory", "create", t.TempDir(), "--respect-gitignore", "--output", "-"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("Execute() error = %v, want removed-flag error", err)
	}
}

func TestInventoryCommandCanSkipErrorsAndWriteErrorCSV(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "readable.txt"), []byte("readable"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(root, "broken-link")
	if err := os.Symlink(filepath.Join(root, "missing-target"), broken); err != nil {
		t.Skipf("create symlink: %v", err)
	}
	errorOutput := filepath.Join(root, "inventory-errors.csv")

	var stdout, stderr bytes.Buffer
	command := NewRootCmd(&stdout, &stderr)
	command.SetArgs([]string{
		"inventory", "create", root,
		"--follow-symlinks",
		"--on-error", "skip",
		"--error-output", errorOutput,
		"--output", "-",
	})
	if err := command.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	requireSummaryValue(t, stderr.String(), "Skipped path errors", "1")
	requireSummaryValue(t, stderr.String(), "Error report", errorOutput)

	mainRecords, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(mainRecords) != 2 || mainRecords[1][csvColumns(mainRecords[0])["name"]] != "readable.txt" {
		t.Errorf("inventory CSV = %#v", mainRecords)
	}
	errorFile, err := os.Open(errorOutput)
	if err != nil {
		t.Fatal(err)
	}
	defer errorFile.Close()
	errorRecords, err := csv.NewReader(errorFile).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(errorRecords) != 2 {
		t.Fatalf("error CSV = %#v", errorRecords)
	}
	columns := csvColumns(errorRecords[0])
	if errorRecords[1][columns["path"]] != broken || errorRecords[1][columns["operation"]] != "follow-symlink" || errorRecords[1][columns["error"]] == "" {
		t.Errorf("error CSV record = %#v", errorRecords[1])
	}
}

func TestInventoryCommandRejectsInvalidErrorOptions(t *testing.T) {
	for name, arguments := range map[string][]string{
		"mode":          {"inventory", "create", t.TempDir(), "--on-error", "continue", "--output", "-"},
		"report mode":   {"inventory", "create", t.TempDir(), "--error-output", filepath.Join(t.TempDir(), "errors.csv"), "--output", "-"},
		"report stdout": {"inventory", "create", t.TempDir(), "--on-error", "skip", "--error-output", "-", "--output", "-"},
	} {
		t.Run(name, func(t *testing.T) {
			command := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
			command.SetArgs(arguments)
			if err := command.Execute(); err == nil {
				t.Fatal("Execute() error = nil, want invalid-option error")
			}
		})
	}
}

func TestWriteInventoryErrorCSVWritesHeaderWithoutErrors(t *testing.T) {
	var output bytes.Buffer
	if err := writeInventoryErrorCSV(&output, nil); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&output).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || strings.Join(records[0], ",") != "path,operation,error" {
		t.Errorf("error CSV = %#v", records)
	}
}

func TestInventoryFilePickerUsesSeparateNavigationAndSelectionKeys(t *testing.T) {
	keyMap := inventoryFilePickerKeyMap()
	openKeys := strings.Join(keyMap.FilePicker.Open.Keys(), ",")
	selectKeys := strings.Join(keyMap.FilePicker.Select.Keys(), ",")
	if !strings.Contains(openKeys, "enter") || !strings.Contains(openKeys, "right") {
		t.Errorf("open keys = %q", openKeys)
	}
	if strings.Contains(selectKeys, "enter") || selectKeys != "space" {
		t.Errorf("select keys = %q", selectKeys)
	}
}

func TestInventoryFilePickerNavigatesIntoDirectoryBeforeSelection(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(child, "nested.txt")
	if err := os.WriteFile(nested, []byte("nested"), 0o600); err != nil {
		t.Fatal(err)
	}

	selected := ""
	picker := huh.NewFilePicker().
		CurrentDirectory(root).
		DirAllowed(true).
		FileAllowed(true).
		Picking(true).
		Value(&selected)
	picker.WithKeyMap(inventoryFilePickerKeyMap())
	update := func(message tea.Msg) tea.Cmd {
		model, command := picker.Update(message)
		picker = model.(*huh.FilePicker)
		return command
	}

	loadChild := update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if loadChild == nil {
		t.Fatal("enter did not open the selected directory")
	}
	update(loadChild())
	update(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace}))
	if selected != nested {
		t.Errorf("selected = %q, want nested file %q", selected, nested)
	}
}

func TestInventoryFilePickerCanSelectDirectory(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}

	selected := ""
	picker := huh.NewFilePicker().
		CurrentDirectory(root).
		DirAllowed(true).
		FileAllowed(true).
		Picking(true).
		Value(&selected)
	picker.WithKeyMap(inventoryFilePickerKeyMap())
	model, _ := picker.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace}))
	picker = model.(*huh.FilePicker)
	if selected != child {
		t.Errorf("selected = %q, want directory %q", selected, child)
	}
}

func TestInventoryTraversalSelectionsRoundTrip(t *testing.T) {
	options := inventoryOptions{followSymlinks: true, ignoreHidden: true}
	selected := inventoryTraversalSelections(&options)
	if got := strings.Join(selected, ","); got != "follow-symlinks,ignore-hidden" {
		t.Fatalf("selected traversal options = %q", got)
	}

	applyInventoryTraversalSelections(&options, []string{inventoryTraversalIgnoreHidden})
	if options.followSymlinks || !options.ignoreHidden {
		t.Errorf("applied traversal options = follow:%t hidden:%t", options.followSymlinks, options.ignoreHidden)
	}
	if summary := inventoryTraversalSummary(nil); summary != "Default" {
		t.Errorf("empty traversal summary = %q", summary)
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
