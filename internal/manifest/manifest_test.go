package manifest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestManifestJSONRoundTrip(t *testing.T) {
	want := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ArchiveID:     "20260826T120000Z-example",
		Repository:    "local-main",
		CreatedAt:     time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC),
		Tool:          Tool{Name: "goarchive", Version: "dev"},
		Artifacts: []Artifact{{
			Key:       "data/part-0001.zip",
			Size:      42,
			Format:    "zip",
			Checksums: map[string]string{"sha256": "abc"},
		}},
		Entries: []Entry{{
			Path:         "photos/image.jpg",
			Type:         EntryTypeFile,
			Size:         42,
			ModifiedAt:   time.Date(2026, 8, 25, 9, 0, 0, 0, time.UTC),
			Artifact:     "data/part-0001.zip",
			ArtifactPath: "photos/image.jpg",
			Checksums:    map[string]string{"sha256": "def"},
		}},
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got Manifest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if got.Entries[0].Checksums["sha256"] != "def" || got.Entries[0].Artifact != "data/part-0001.zip" {
		t.Errorf("round-tripped manifest = %#v", got)
	}
}

func TestManifestRejectsUnsafeEntryPath(t *testing.T) {
	value := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ArchiveID:     "archive-1",
		Repository:    "local-main",
		CreatedAt:     time.Now(),
		Entries:       []Entry{{Path: "../outside.txt", Type: EntryTypeFile}},
	}

	err := value.Validate()
	if err == nil || !strings.Contains(err.Error(), "unsafe archive path") {
		t.Fatalf("Validate() error = %v, want unsafe path error", err)
	}
}

func TestManifestRejectsDuplicateEntryPath(t *testing.T) {
	value := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ArchiveID:     "archive-1",
		Repository:    "local-main",
		CreatedAt:     time.Now(),
		Artifacts:     []Artifact{validTestArtifact("data/part-0001.zip")},
		Entries: []Entry{
			{Path: "file.txt", Type: EntryTypeFile, Artifact: "data/part-0001.zip", ArtifactPath: "file.txt", Checksums: map[string]string{"sha256": "one"}},
			{Path: "file.txt", Type: EntryTypeFile, Artifact: "data/part-0001.zip", ArtifactPath: "other.txt", Checksums: map[string]string{"sha256": "two"}},
		},
	}

	err := value.Validate()
	if err == nil || !strings.Contains(err.Error(), "duplicate path") {
		t.Fatalf("Validate() error = %v, want duplicate path error", err)
	}
}

func TestManifestRejectsFileAsParent(t *testing.T) {
	value := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ArchiveID:     "archive-1",
		Repository:    "local-main",
		CreatedAt:     time.Now(),
		Artifacts:     []Artifact{validTestArtifact("data/part-0001.zip")},
		Entries: []Entry{
			{Path: "parent", Type: EntryTypeFile, Artifact: "data/part-0001.zip", ArtifactPath: "parent", Checksums: map[string]string{"sha256": "one"}},
			{Path: "parent/child", Type: EntryTypeFile, Artifact: "data/part-0001.zip", ArtifactPath: "parent/child", Checksums: map[string]string{"sha256": "two"}},
		},
	}

	err := value.Validate()
	if err == nil || !strings.Contains(err.Error(), "non-directory parent") {
		t.Fatalf("Validate() error = %v, want hierarchy error", err)
	}
}

func TestManifestRequiresArtifactLocationForCurrentSchema(t *testing.T) {
	value := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ArchiveID:     "archive-1",
		Repository:    "local-main",
		CreatedAt:     time.Now(),
		Artifacts:     []Artifact{validTestArtifact("data/part-0001.zip")},
		Entries: []Entry{{
			Path:      "file.txt",
			Type:      EntryTypeFile,
			Checksums: map[string]string{"sha256": "one"},
		}},
	}

	err := value.Validate()
	if err == nil || !strings.Contains(err.Error(), "artifact") {
		t.Fatalf("Validate() error = %v, want artifact reference error", err)
	}
}

func TestManifestRejectsDuplicatePathWithinArtifact(t *testing.T) {
	value := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ArchiveID:     "archive-1",
		Repository:    "local-main",
		CreatedAt:     time.Now(),
		Artifacts:     []Artifact{validTestArtifact("data/part-0001.zip")},
		Entries: []Entry{
			{Path: "one.txt", Type: EntryTypeFile, Artifact: "data/part-0001.zip", ArtifactPath: "shared.txt", Checksums: map[string]string{"sha256": "one"}},
			{Path: "two.txt", Type: EntryTypeFile, Artifact: "data/part-0001.zip", ArtifactPath: "shared.txt", Checksums: map[string]string{"sha256": "two"}},
		},
	}

	err := value.Validate()
	if err == nil || !strings.Contains(err.Error(), "also used") {
		t.Fatalf("Validate() error = %v, want duplicate artifact path error", err)
	}
}

func TestManifestAcceptsLegacySchemaWithoutArtifactLocation(t *testing.T) {
	value := Manifest{
		SchemaVersion: LegacySchemaVersion,
		ArchiveID:     "archive-1",
		Repository:    "local-main",
		CreatedAt:     time.Now(),
		Artifacts:     []Artifact{validTestArtifact("data/part-0001.zip")},
		Entries: []Entry{{
			Path:      "file.txt",
			Type:      EntryTypeFile,
			Checksums: map[string]string{"sha256": "one"},
		}},
	}

	if err := value.Validate(); err != nil {
		t.Fatalf("Validate() error = %v for legacy schema", err)
	}
}

func validTestArtifact(key string) Artifact {
	return Artifact{
		Key:       key,
		Format:    "zip",
		Checksums: map[string]string{"sha256": "artifact"},
	}
}
