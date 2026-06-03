package localrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"GoArchive/internal/app"
	"GoArchive/internal/repository"
)

func TestServiceInitializeAndCheck(t *testing.T) {
	location := filepath.Join(t.TempDir(), "repository")
	request := app.RepositoryRequest{
		Name:        "local-main",
		Description: "Test repository",
		Backend:     "local",
		Location:    location,
	}
	service := NewService()

	metadata, err := service.Initialize(context.Background(), request)
	if err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if metadata.Name != request.Name || metadata.ID == "" || metadata.SchemaVersion != repository.CurrentMetadataVersion {
		t.Errorf("metadata = %#v", metadata)
	}
	if _, err := os.Stat(filepath.Join(location, metadataKey)); err != nil {
		t.Fatalf("repository.json was not created: %v", err)
	}

	store, err := NewStore(location)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key:  "archives/2026/data.bin",
		Body: strings.NewReader("payload"),
		Size: 7,
	}); err != nil {
		t.Fatal(err)
	}

	status, err := service.Check(context.Background(), request)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if status.Metadata.ID != metadata.ID || status.Objects != 1 || status.Bytes != 7 {
		t.Errorf("status = %#v", status)
	}
}

func TestServiceInitializeRequiresEmptyDirectory(t *testing.T) {
	location := t.TempDir()
	if err := os.WriteFile(filepath.Join(location, "existing.txt"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := app.RepositoryRequest{Name: "local-main", Backend: "local", Location: location}

	if _, err := NewService().Initialize(context.Background(), request); err == nil {
		t.Fatal("Initialize() error = nil for non-empty directory")
	}
}

func TestServiceInitializeIsNotRepeatable(t *testing.T) {
	request := app.RepositoryRequest{Name: "local-main", Backend: "local", Location: filepath.Join(t.TempDir(), "repo")}
	service := NewService()
	if _, err := service.Initialize(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Initialize(context.Background(), request); err == nil {
		t.Fatal("second Initialize() error = nil")
	}
}

func TestServiceCheckRejectsConfiguredNameMismatch(t *testing.T) {
	request := app.RepositoryRequest{Name: "original", Backend: "local", Location: filepath.Join(t.TempDir(), "repo")}
	service := NewService()
	if _, err := service.Initialize(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	request.Name = "renamed"

	if _, err := service.Check(context.Background(), request); err == nil {
		t.Fatal("Check() error = nil for name mismatch")
	}
}

func TestServiceRejectsS3UntilImplemented(t *testing.T) {
	request := app.RepositoryRequest{Name: "remote", Backend: "s3", Location: "s3://bucket/prefix"}
	_, err := NewService().Initialize(context.Background(), request)
	if !errors.Is(err, app.ErrNotImplemented) {
		t.Fatalf("Initialize() error = %v, want ErrNotImplemented", err)
	}
}
