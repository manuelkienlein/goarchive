package inspection

import (
	"context"
	"path/filepath"
	"testing"

	"GoArchive/internal/app"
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
		if len(entry.Checksum) != 64 || entry.ModifiedAt == "" || entry.Mode == "" {
			t.Errorf("metadata for %q = %#v", entry.Name, entry)
		}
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
