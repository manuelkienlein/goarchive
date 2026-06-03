// Package repository defines the storage boundary used by archive services.
// Local filesystems and S3 will implement the same Store interface.
package repository

import (
	"context"
	"io"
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

type ObjectInfo struct {
	Key        string
	Size       int64
	ModifiedAt time.Time
	Checksums  map[string]string
}

type PutObject struct {
	Key         string
	Body        io.Reader
	Size        int64
	ContentType string
	Checksums   map[string]string
}

// Store deliberately has no delete operation yet. Retention and destructive
// operations should be designed explicitly once immutable archives work.
type Store interface {
	Put(context.Context, PutObject) (ObjectInfo, error)
	Open(context.Context, string) (io.ReadCloser, ObjectInfo, error)
	List(context.Context, string) ([]ObjectInfo, error)
}
