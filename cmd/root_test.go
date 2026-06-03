package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"GoArchive/internal/app"
	"GoArchive/internal/manifest"
)

func TestConfigCommand(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configFile, []byte("log_level: warn\nworking_dir: ./work\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"config", "--config", configFile})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}

	for _, want := range []string{
		"config_file: " + configFile,
		"log_level: warn",
		"working_dir: ./work",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output %q does not contain %q", stdout.String(), want)
		}
	}
}

func TestRepositoryListCommand(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte(`
default_repository: local-main
repositories:
  local-main:
    backend: local
    local:
      path: ./archives
  remote-cold:
    backend: s3
    s3:
      bucket: example-bucket
      prefix: cold
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"repository", "list", "--config", configFile})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	for _, want := range []string{"local-main", "./archives", "remote-cold", "s3://example-bucket/cold"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output %q does not contain %q", stdout.String(), want)
		}
	}
}

func TestArchiveCreateDelegatesToService(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte("default_repository: local-main\nrepositories:\n  local-main:\n    backend: local\n    local:\n      path: ./archives\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	service := &fakeArchiveService{}
	var stdout, stderr bytes.Buffer
	root := NewRootCmdWithServices(&stdout, &stderr, app.Services{Archives: service})
	root.SetArgs([]string{"archive", "create", "photos", "documents", "--name", "snapshot", "--config", configFile})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	if service.createRequest.Repository != "local-main" || service.createRequest.Name != "snapshot" {
		t.Errorf("create request = %#v", service.createRequest)
	}
	if len(service.createRequest.Paths) != 2 {
		t.Errorf("create paths = %v", service.createRequest.Paths)
	}
	if !strings.Contains(stdout.String(), "archive-123") {
		t.Errorf("output = %q, want archive id", stdout.String())
	}
}

func TestInspectStatsCommandUsesLocalService(t *testing.T) {
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "one.txt"), []byte("same"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "two.txt"), []byte("same"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"inspect", "stats", rootDir, "--checksums"})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}
	for _, want := range []string{
		"files: 2",
		"directories: 1",
		"duplicate_files: 1",
		"duplicate_bytes: 4",
		".txt",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output %q does not contain %q", stdout.String(), want)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	for input, want := range map[int64]string{
		0:                      "0 B",
		1023:                   "1023 B",
		1024:                   "1.0 KiB",
		5 * 1024 * 1024:        "5.0 MiB",
		3 * 1024 * 1024 * 1024: "3.0 GiB",
	} {
		if got := humanBytes(input); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", input, got, want)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"version"})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; stderr = %q", err, stderr.String())
	}

	if !strings.HasPrefix(stdout.String(), "goarchive dev") {
		t.Errorf("output = %q, want version prefix", stdout.String())
	}
}

type fakeArchiveService struct {
	createRequest app.CreateArchiveRequest
}

func (f *fakeArchiveService) Create(_ context.Context, request app.CreateArchiveRequest) (manifest.Manifest, error) {
	f.createRequest = request
	return manifest.Manifest{ArchiveID: "archive-123", CreatedAt: time.Now()}, nil
}

func (*fakeArchiveService) List(context.Context, string) ([]manifest.Manifest, error) {
	return nil, nil
}

func (*fakeArchiveService) Verify(context.Context, string, string) error {
	return nil
}

func (*fakeArchiveService) Restore(context.Context, app.RestoreArchiveRequest) error {
	return nil
}
