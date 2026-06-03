// Package manifest contains the durable, backend-independent description of
// an archive. Keep this package free of CLI, Viper, and storage dependencies.
package manifest

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	LegacySchemaVersion  = 1
	CurrentSchemaVersion = 2
)

type EntryType string

const (
	EntryTypeFile      EntryType = "file"
	EntryTypeDirectory EntryType = "directory"
	EntryTypeSymlink   EntryType = "symlink"
)

// Manifest is written once per archive as manifest.json. Checksums on entries
// protect restored content; checksums on artifacts protect uploaded bundles.
type Manifest struct {
	SchemaVersion int        `json:"schema_version"`
	ArchiveID     string     `json:"archive_id"`
	Name          string     `json:"name,omitempty"`
	Repository    string     `json:"repository"`
	CreatedAt     time.Time  `json:"created_at"`
	Tool          Tool       `json:"tool"`
	Sources       []Source   `json:"sources"`
	Artifacts     []Artifact `json:"artifacts"`
	Entries       []Entry    `json:"entries"`
	Statistics    Statistics `json:"statistics"`
}

type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Source struct {
	Path          string `json:"path"`
	ArchivePrefix string `json:"archive_prefix"`
}

type Artifact struct {
	Key         string            `json:"key"`
	Size        int64             `json:"size"`
	Format      string            `json:"format"`
	Compression string            `json:"compression,omitempty"`
	Checksums   map[string]string `json:"checksums"`
}

type Entry struct {
	Path         string            `json:"path"`
	Type         EntryType         `json:"type"`
	Size         int64             `json:"size,omitempty"`
	Mode         uint32            `json:"mode,omitempty"`
	ModifiedAt   time.Time         `json:"modified_at"`
	LinkTarget   string            `json:"link_target,omitempty"`
	MediaType    string            `json:"media_type,omitempty"`
	Format       string            `json:"format,omitempty"`
	Artifact     string            `json:"artifact,omitempty"`
	ArtifactPath string            `json:"artifact_path,omitempty"`
	Checksums    map[string]string `json:"checksums,omitempty"`
}

type Statistics struct {
	Files       int64 `json:"files"`
	Directories int64 `json:"directories"`
	Symlinks    int64 `json:"symlinks"`
	Bytes       int64 `json:"bytes"`
}

func (m Manifest) Validate() error {
	if m.SchemaVersion != LegacySchemaVersion && m.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema_version %d", m.SchemaVersion)
	}
	if strings.TrimSpace(m.ArchiveID) == "" {
		return errors.New("archive_id must not be empty")
	}
	if strings.TrimSpace(m.Repository) == "" {
		return errors.New("repository must not be empty")
	}
	if m.CreatedAt.IsZero() {
		return errors.New("created_at must not be empty")
	}

	seenSources := make(map[string]struct{}, len(m.Sources))
	for index, source := range m.Sources {
		if !utf8.ValidString(source.Path) {
			return fmt.Errorf("sources[%d]: path is not valid UTF-8", index)
		}
		if err := validateArchivePath(source.ArchivePrefix); err != nil {
			return fmt.Errorf("sources[%d]: archive_prefix: %w", index, err)
		}
		if _, exists := seenSources[source.ArchivePrefix]; exists {
			return fmt.Errorf("sources[%d]: duplicate archive_prefix %q", index, source.ArchivePrefix)
		}
		seenSources[source.ArchivePrefix] = struct{}{}
	}

	seenArtifacts := make(map[string]struct{}, len(m.Artifacts))
	for index, artifact := range m.Artifacts {
		if err := validateArchivePath(artifact.Key); err != nil {
			return fmt.Errorf("artifacts[%d]: %w", index, err)
		}
		if _, exists := seenArtifacts[artifact.Key]; exists {
			return fmt.Errorf("artifacts[%d]: duplicate key %q", index, artifact.Key)
		}
		seenArtifacts[artifact.Key] = struct{}{}
		if artifact.Size < 0 {
			return fmt.Errorf("artifacts[%d]: size must not be negative", index)
		}
		if artifact.Checksums["sha256"] == "" {
			return fmt.Errorf("artifacts[%d]: sha256 checksum must not be empty", index)
		}
	}

	seenEntries := make(map[string]struct{}, len(m.Entries))
	entryTypes := make(map[string]EntryType, len(m.Entries))
	seenArtifactPaths := make(map[string]string)
	referencedArtifacts := make(map[string]struct{}, len(m.Artifacts))
	for index, entry := range m.Entries {
		if err := validateArchivePath(entry.Path); err != nil {
			return fmt.Errorf("entries[%d]: %w", index, err)
		}
		if _, exists := seenEntries[entry.Path]; exists {
			return fmt.Errorf("entries[%d]: duplicate path %q", index, entry.Path)
		}
		seenEntries[entry.Path] = struct{}{}
		entryTypes[entry.Path] = entry.Type
		switch entry.Type {
		case EntryTypeFile:
			if entry.Size < 0 {
				return fmt.Errorf("entries[%d]: size must not be negative", index)
			}
			if entry.Checksums["sha256"] == "" {
				return fmt.Errorf("entries[%d]: sha256 checksum must not be empty", index)
			}
			if m.SchemaVersion >= CurrentSchemaVersion {
				if _, exists := seenArtifacts[entry.Artifact]; !exists {
					return fmt.Errorf("entries[%d]: artifact %q does not exist", index, entry.Artifact)
				}
				if err := validateArchivePath(entry.ArtifactPath); err != nil {
					return fmt.Errorf("entries[%d]: artifact_path: %w", index, err)
				}
				location := entry.Artifact + "\x00" + entry.ArtifactPath
				if other, exists := seenArtifactPaths[location]; exists {
					return fmt.Errorf("entries[%d]: artifact path %q in %q is also used by %q", index, entry.ArtifactPath, entry.Artifact, other)
				}
				seenArtifactPaths[location] = entry.Path
				referencedArtifacts[entry.Artifact] = struct{}{}
			}
		case EntryTypeDirectory:
			if entry.Artifact != "" || entry.ArtifactPath != "" {
				return fmt.Errorf("entries[%d]: directory must not reference an artifact", index)
			}
		case EntryTypeSymlink:
			if entry.LinkTarget == "" {
				return fmt.Errorf("entries[%d]: link_target must not be empty", index)
			}
			if !utf8.ValidString(entry.LinkTarget) {
				return fmt.Errorf("entries[%d]: link_target is not valid UTF-8", index)
			}
			if entry.Artifact != "" || entry.ArtifactPath != "" {
				return fmt.Errorf("entries[%d]: symlink must not reference an artifact", index)
			}
		default:
			return fmt.Errorf("entries[%d]: unsupported type %q", index, entry.Type)
		}
	}
	for entryPath := range entryTypes {
		for parent := path.Dir(entryPath); parent != "."; parent = path.Dir(parent) {
			if entryType, exists := entryTypes[parent]; exists && entryType != EntryTypeDirectory {
				return fmt.Errorf("entry %q has non-directory parent %q", entryPath, parent)
			}
		}
	}
	if m.SchemaVersion >= CurrentSchemaVersion {
		for _, artifact := range m.Artifacts {
			if _, exists := referencedArtifacts[artifact.Key]; !exists {
				return fmt.Errorf("artifact %q is not referenced by a file entry", artifact.Key)
			}
		}
	}

	return nil
}

func validateArchivePath(value string) error {
	if value == "" {
		return errors.New("path must not be empty")
	}
	if !utf8.ValidString(value) {
		return errors.New("path is not valid UTF-8")
	}
	if strings.Contains(value, "\\") {
		return fmt.Errorf("path %q must use forward slashes", value)
	}
	if strings.HasPrefix(value, "/") || path.Clean(value) != value || value == ".." || strings.HasPrefix(value, "../") {
		return fmt.Errorf("unsafe archive path %q", value)
	}
	return nil
}
