package inspection

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manuelkienlein/goarchive/internal/app"
)

func TestInventoryFiltersDetectedPNGDuplicatesAndExcludesOutput(t *testing.T) {
	root := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("same image payload")...)
	writeTestFile(t, filepath.Join(root, "photo.png"), png)
	writeTestFile(t, filepath.Join(root, "copy.data"), png)
	writeTestFile(t, filepath.Join(root, "notes.txt"), []byte("plain text"))
	output := filepath.Join(root, "inventory.csv")
	writeTestFile(t, output, []byte("old inventory"))

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:        []string{root},
		ExcludePaths: []string{output},
		Filter: app.InventoryFilter{
			Types:          []string{"png"},
			MinimumSize:    int64(len(png)),
			DuplicatesOnly: true,
		},
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if result.ScannedFiles != 3 || result.ScannedBytes != int64(len(png)*2+len("plain text")) {
		t.Errorf("scanned = %d files, %d bytes", result.ScannedFiles, result.ScannedBytes)
	}
	if len(result.Entries) != 2 || result.ExportedBytes != int64(len(png)*2) {
		t.Fatalf("exported = %d entries, %d bytes", len(result.Entries), result.ExportedBytes)
	}
	if result.Entries[0].Name != "copy.data" || result.Entries[1].Name != "photo.png" {
		t.Errorf("entries are not path-sorted: %#v", result.Entries)
	}
	for _, entry := range result.Entries {
		if entry.Type != "image" || entry.Format != "png" || entry.MediaType != "image/png" {
			t.Errorf("detected type for %q = %s, %s, %s", entry.Name, entry.Type, entry.Format, entry.MediaType)
		}
		if !entry.Duplicate || entry.DuplicateCopies != 2 {
			t.Errorf("duplicate data for %q = %t, %d", entry.Name, entry.Duplicate, entry.DuplicateCopies)
		}
		if entry.DuplicateGroup != "sha256:"+entry.Checksum || entry.DuplicateWastedBytes != int64(len(png)) {
			t.Errorf("duplicate group for %q = %q, %d", entry.Name, entry.DuplicateGroup, entry.DuplicateWastedBytes)
		}
		if entry.OldestCopy == "" || entry.NewestCopy == "" {
			t.Errorf("duplicate age metadata for %q = %q, %q", entry.Name, entry.OldestCopy, entry.NewestCopy)
		}
		if len(entry.Checksum) != 64 || entry.ModifiedAt == "" || entry.Mode == "" {
			t.Errorf("metadata for %q = %#v", entry.Name, entry)
		}
	}
	keeperCandidates := 0
	for _, entry := range result.Entries {
		if entry.KeeperCandidate {
			keeperCandidates++
			if entry.Path != entry.OldestCopy {
				t.Errorf("keeper candidate %q is not oldest copy %q", entry.Path, entry.OldestCopy)
			}
		}
	}
	if keeperCandidates != 1 {
		t.Errorf("keeper candidates = %d, want exactly one", keeperCandidates)
	}
}

func TestInventorySupportsCategoryMIMEAndUniqueFilters(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "document.bin"), []byte("%PDF-1.7\nunique"))
	writeTestFile(t, filepath.Join(root, "one.txt"), []byte("duplicate"))
	writeTestFile(t, filepath.Join(root, "two.txt"), []byte("duplicate"))

	for _, fileType := range []string{"application", "application/pdf", "pdf", ".bin"} {
		result, err := New().Inventory(context.Background(), app.InventoryRequest{
			Paths: []string{root},
			Filter: app.InventoryFilter{
				Types:      []string{fileType},
				UniqueOnly: true,
			},
		})
		if err != nil {
			t.Fatalf("Inventory(type=%q) error = %v", fileType, err)
		}
		if len(result.Entries) != 1 || result.Entries[0].Name != "document.bin" {
			t.Errorf("Inventory(type=%q) entries = %#v", fileType, result.Entries)
		}
	}
}

func TestInventoryAppliesIncludeAndExcludeTypes(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "photo.png"), []byte("\x89PNG\r\n\x1a\npng"))
	writeTestFile(t, filepath.Join(root, "document.pdf"), []byte("%PDF-1.7\npdf"))
	writeTestFile(t, filepath.Join(root, "notes.txt"), []byte("notes"))

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths: []string{root},
		Filter: app.InventoryFilter{
			Types:        []string{"image", "application"},
			ExcludeTypes: []string{"image/png"},
		},
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Name != "document.pdf" {
		t.Errorf("filtered entries = %#v", result.Entries)
	}
}

func TestInventoryRejectsConflictingFilters(t *testing.T) {
	_, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths: []string{t.TempDir()},
		Filter: app.InventoryFilter{
			DuplicatesOnly: true,
			UniqueOnly:     true,
		},
	})
	if err == nil {
		t.Fatal("Inventory() error = nil, want conflicting-filter error")
	}
}

func TestInventoryIgnoresHiddenFilesAndPrunesHiddenDirectories(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "visible.txt"), []byte("visible"))
	writeTestFile(t, filepath.Join(root, ".hidden.txt"), []byte("hidden"))
	writeTestFile(t, filepath.Join(root, ".DS_Store"), []byte("finder metadata"))
	writeTestFile(t, filepath.Join(root, "Thumbs.db"), []byte("windows metadata"))
	hiddenDirectory := filepath.Join(root, ".cache")
	if err := os.Mkdir(hiddenDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(hiddenDirectory, "nested.txt"), []byte("nested"))

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:        []string{root},
		IgnoreHidden: true,
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if result.ScannedFiles != 1 || len(result.Entries) != 1 || result.Entries[0].Name != "visible.txt" {
		t.Errorf("visible inventory = %#v; scanned files = %d", result.Entries, result.ScannedFiles)
	}
}

func TestInventoryExcludesDirectoryNamesAndRelativePatterns(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{"keep", "node_modules", filepath.Join("cache", "thumbs"), filepath.Join("cache", "keep")} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, directory, "file.txt"), []byte(directory))
	}

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:              []string{root},
		ExcludeDirectories: []string{"node_modules", "cache/thumbs"},
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %#v", result.Entries)
	}
	for _, entry := range result.Entries {
		if strings.Contains(entry.Path, "node_modules") || strings.Contains(entry.Path, filepath.Join("cache", "thumbs")) {
			t.Errorf("excluded directory was traversed: %q", entry.Path)
		}
	}
}

func TestInventoryRejectsInvalidDirectoryPattern(t *testing.T) {
	_, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:              []string{t.TempDir()},
		ExcludeDirectories: []string{"[invalid"},
	})
	if err == nil {
		t.Fatal("Inventory() error = nil, want invalid-pattern error")
	}
}

func TestInventoryAppliesPathAndNamePatternsBeforeInspection(t *testing.T) {
	root := t.TempDir()
	for fileName, contents := range map[string]string{
		filepath.Join("photos", "original.png"):     "original",
		filepath.Join("photos", "preview.tmp"):      "preview",
		filepath.Join("photos", "draft", "raw.png"): "raw",
		filepath.Join("documents", "scan.png"):      "scan",
	} {
		filePath := filepath.Join(root, fileName)
		if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filePath, []byte(contents))
	}

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:               []string{root},
		IncludePathPatterns: []string{"photos/**"},
		ExcludePathPatterns: []string{"photos/draft/**"},
		ExcludeNames:        []string{"*.tmp"},
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if result.ScannedFiles != 1 || len(result.Entries) != 1 || result.Entries[0].Name != "original.png" {
		t.Errorf("filtered inventory = %#v; scanned files = %d", result.Entries, result.ScannedFiles)
	}
}

func TestInventoryAppliesExplicitGitIgnoreFilesWithNestedNegation(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{"build", "nested"} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(root, ".gitignore"), []byte("*.tmp\nbuild/\n"))
	writeTestFile(t, filepath.Join(root, "drop.tmp"), []byte("drop"))
	writeTestFile(t, filepath.Join(root, "keep.txt"), []byte("keep"))
	writeTestFile(t, filepath.Join(root, "build", "generated.txt"), []byte("generated"))
	writeTestFile(t, filepath.Join(root, "nested", ".gitignore"), []byte("!keep.tmp\n"))
	writeTestFile(t, filepath.Join(root, "nested", "keep.tmp"), []byte("keep nested"))
	writeTestFile(t, filepath.Join(root, "nested", "drop.tmp"), []byte("drop nested"))

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths: []string{root},
		IgnoreFiles: []string{
			filepath.Join(root, ".gitignore"),
			filepath.Join(root, "nested", ".gitignore"),
		},
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	var names []string
	for _, entry := range result.Entries {
		relative, err := filepath.Rel(root, entry.Path)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.ToSlash(relative))
	}
	joined := strings.Join(names, ",")
	for _, expected := range []string{".gitignore", "keep.txt", "nested/.gitignore", "nested/keep.tmp"} {
		if !strings.Contains(joined, expected) {
			t.Errorf("inventory %q does not contain %q", joined, expected)
		}
	}
	for _, excluded := range []string{"drop.tmp", "build/generated.txt", "nested/drop.tmp"} {
		if strings.Contains(joined, excluded) {
			t.Errorf("inventory %q contains ignored path %q", joined, excluded)
		}
	}
}

func TestInventoryDoesNotLoadGitIgnoreAutomatically(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gitignore"), []byte("ignored.txt\n"))
	writeTestFile(t, filepath.Join(root, "ignored.txt"), []byte("still cataloged"))

	result, err := New().Inventory(context.Background(), app.InventoryRequest{Paths: []string{root}})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %#v; .gitignore must be opt-in", result.Entries)
	}
}

func TestInventoryAppliesAdditionalIgnoreFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "generated"), 0o700); err != nil {
		t.Fatal(err)
	}
	ignoreFile := filepath.Join(root, ".archiveignore")
	writeTestFile(t, ignoreFile, []byte("generated/**\n*.bak\n"))
	writeTestFile(t, filepath.Join(root, "generated", "result.txt"), []byte("generated"))
	writeTestFile(t, filepath.Join(root, "document.bak"), []byte("backup"))
	writeTestFile(t, filepath.Join(root, "document.txt"), []byte("document"))

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:       []string{root},
		IgnoreFiles: []string{ignoreFile},
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %#v", result.Entries)
	}
	if result.Entries[0].Name != ".archiveignore" || result.Entries[1].Name != "document.txt" {
		t.Errorf("entries = %#v", result.Entries)
	}
}

func TestInventoryRejectsInvalidPathAndIgnorePatterns(t *testing.T) {
	root := t.TempDir()
	for name, request := range map[string]app.InventoryRequest{
		"path": {Paths: []string{root}, IncludePathPatterns: []string{"[invalid"}},
		"name": {Paths: []string{root}, ExcludeNames: []string{"directory/file"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New().Inventory(context.Background(), request); err == nil {
				t.Fatal("Inventory() error = nil, want invalid-pattern error")
			}
		})
	}

	ignoreFile := filepath.Join(root, ".archiveignore")
	writeTestFile(t, ignoreFile, []byte("[invalid\n"))
	if _, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths: []string{root}, IgnoreFiles: []string{ignoreFile},
	}); err == nil || !strings.Contains(err.Error(), ".archiveignore:1") {
		t.Fatalf("Inventory() error = %v, want ignore file and line", err)
	}
}

func TestInventoryCanSkipAndReportBrokenSymlink(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "readable.txt"), []byte("readable"))
	broken := filepath.Join(root, "broken-link")
	if err := os.Symlink(filepath.Join(root, "missing-target"), broken); err != nil {
		t.Skipf("create symlink: %v", err)
	}

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:           []string{root},
		FollowSymlinks:  true,
		ContinueOnError: true,
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Name != "readable.txt" {
		t.Errorf("entries = %#v", result.Entries)
	}
	if len(result.Errors) != 1 {
		t.Fatalf("errors = %#v", result.Errors)
	}
	if result.Errors[0].Path != broken || result.Errors[0].Operation != "follow-symlink" || result.Errors[0].Message == "" {
		t.Errorf("reported error = %#v", result.Errors[0])
	}
}

func TestInventoryFailsOnBrokenSymlinkByDefault(t *testing.T) {
	root := t.TempDir()
	broken := filepath.Join(root, "broken-link")
	if err := os.Symlink(filepath.Join(root, "missing-target"), broken); err != nil {
		t.Skipf("create symlink: %v", err)
	}

	_, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:          []string{root},
		FollowSymlinks: true,
	})
	if err == nil || !strings.Contains(err.Error(), "follow symlink") {
		t.Fatalf("Inventory() error = %v, want broken-symlink error", err)
	}
}

func TestInventorySkipModeContinuesWithAnotherSource(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "readable.txt"), []byte("readable"))
	missing := filepath.Join(root, "missing")

	result, err := New().Inventory(context.Background(), app.InventoryRequest{
		Paths:           []string{missing, root},
		ContinueOnError: true,
	})
	if err != nil {
		t.Fatalf("Inventory() error = %v", err)
	}
	if len(result.Entries) != 1 || len(result.Errors) != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Errors[0].Path != missing || result.Errors[0].Operation != "inspect" {
		t.Errorf("reported error = %#v", result.Errors[0])
	}
}

func TestInventorySkipModeDoesNotSwallowCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := New().Inventory(ctx, app.InventoryRequest{
		Paths:           []string{t.TempDir()},
		ContinueOnError: true,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Inventory() error = %v, want context cancellation", err)
	}
}
