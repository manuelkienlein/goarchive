// Package manifest contains the durable, backend-independent description of
// an archive. Keep this package free of CLI, Viper, and storage dependencies.
package manifest

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

const CurrentSchemaVersion = 1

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
	Path       string            `json:"path"`
	Type       EntryType         `json:"type"`
	Size       int64             `json:"size,omitempty"`
	Mode       uint32            `json:"mode,omitempty"`
	ModifiedAt time.Time         `json:"modified_at"`
	LinkTarget string            `json:"link_target,omitempty"`
	MediaType  string            `json:"media_type,omitempty"`
	Format     string            `json:"format,omitempty"`
	Checksums  map[string]string `json:"checksums,omitempty"`
}

type Statistics struct {
	Files       int64 `json:"files"`
	Directories int64 `json:"directories"`
	Symlinks    int64 `json:"symlinks"`
	Bytes       int64 `json:"bytes"`
}

func (m Manifest) Validate() error {
	if m.SchemaVersion != CurrentSchemaVersion {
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

	for index, entry := range m.Entries {
		if err := validateArchivePath(entry.Path); err != nil {
			return fmt.Errorf("entries[%d]: %w", index, err)
		}
		switch entry.Type {
		case EntryTypeFile, EntryTypeDirectory, EntryTypeSymlink:
		default:
			return fmt.Errorf("entries[%d]: unsupported type %q", index, entry.Type)
		}
	}

	for index, artifact := range m.Artifacts {
		if err := validateArchivePath(artifact.Key); err != nil {
			return fmt.Errorf("artifacts[%d]: %w", index, err)
		}
	}

	return nil
}

func validateArchivePath(value string) error {
	if value == "" {
		return errors.New("path must not be empty")
	}
	if strings.Contains(value, "\\") {
		return fmt.Errorf("path %q must use forward slashes", value)
	}
	if strings.HasPrefix(value, "/") || path.Clean(value) != value || value == ".." || strings.HasPrefix(value, "../") {
		return fmt.Errorf("unsafe archive path %q", value)
	}
	return nil
}
