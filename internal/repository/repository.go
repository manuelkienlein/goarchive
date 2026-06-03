// Package repository defines the storage boundary used by archive services.
// Local filesystems and S3 will implement the same Store interface.
package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const CurrentMetadataVersion = 1

// Metadata is stored as repository.json at the root of a repository.
type Metadata struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func (m Metadata) Validate() error {
	if m.SchemaVersion != CurrentMetadataVersion {
		return fmt.Errorf("unsupported schema_version %d", m.SchemaVersion)
	}
	if strings.TrimSpace(m.ID) == "" {
		return errors.New("id must not be empty")
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("name must not be empty")
	}
	if m.CreatedAt.IsZero() {
		return errors.New("created_at must not be empty")
	}
	return nil
}

type ObjectInfo struct {
	Key        string
	Size       int64
	ModifiedAt time.Time
	Checksums  map[string]string
}

type PutObject struct {
	Key  string
	Body io.Reader
	// Size must match the streamed byte count. A negative value means unknown.
	Size        int64
	ContentType string
	Checksums   map[string]string
}

// Store exposes exact object deletion for explicit destructive workflows.
// Callers remain responsible for confirmation, identity checks, and retention
// policy; storage adapters only delete the validated key they receive.
type Store interface {
	Put(context.Context, PutObject) (ObjectInfo, error)
	Open(context.Context, string) (io.ReadCloser, ObjectInfo, error)
	List(context.Context, string) ([]ObjectInfo, error)
	Delete(context.Context, string) error
}
