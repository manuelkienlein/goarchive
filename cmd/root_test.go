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

func TestRepositoryInitAndCheckCommands(t *testing.T) {
	configDirectory := t.TempDir()
	configFile := filepath.Join(configDirectory, "config.yaml")
	contents := []byte("default_repository: local-main\nrepositories:\n  local-main:\n    description: Test repository\n    backend: local\n    local:\n      path: ./repository-data\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	var initOut, initErr bytes.Buffer
	root := NewRootCmd(&initOut, &initErr)
	root.SetArgs([]string{"repository", "init", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("repository init error = %v; stderr = %q", err, initErr.String())
	}
	if !strings.Contains(initOut.String(), "Initialized repository local-main") {
		t.Errorf("init output = %q", initOut.String())
	}
	if _, err := os.Stat(filepath.Join(configDirectory, "repository-data", "repository.json")); err != nil {
		t.Fatalf("repository.json was not created relative to config: %v", err)
	}

	var checkOut, checkErr bytes.Buffer
	root = NewRootCmd(&checkOut, &checkErr)
	root.SetArgs([]string{"repository", "check", "local-main", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("repository check error = %v; stderr = %q", err, checkErr.String())
	}
	for _, want := range []string{"status: ok", "name: local-main", "schema_version: 1", "objects: 0"} {
		if !strings.Contains(checkOut.String(), want) {
			t.Errorf("check output %q does not contain %q", checkOut.String(), want)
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
	if service.createRequest.Repository.Name != "local-main" || service.createRequest.Name != "snapshot" {
		t.Errorf("create request = %#v", service.createRequest)
	}
	if len(service.createRequest.Paths) != 2 {
		t.Errorf("create paths = %v", service.createRequest.Paths)
	}
	if !strings.Contains(stdout.String(), "archive-123") {
		t.Errorf("output = %q, want archive id", stdout.String())
	}
}

func TestArchiveCreateAndListCommandsUseLocalService(t *testing.T) {
	base := t.TempDir()
	configFile := filepath.Join(base, "config.yaml")
	contents := []byte("default_repository: local-main\nrepositories:\n  local-main:\n    backend: local\n    local:\n      path: ./repository\n    archive:\n      format: zip\n      compression: deflate\n      level: 6\n      part_size: 4B\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(base, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "file.txt"), []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "init", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	var createOut, createErr bytes.Buffer
	root = NewRootCmd(&createOut, &createErr)
	root.SetArgs([]string{"archive", "create", source, "--name", "snapshot", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("archive create error = %v; stderr = %q", err, createErr.String())
	}
	for _, want := range []string{"Created archive", "files: 1", "artifacts: 1"} {
		if !strings.Contains(createOut.String(), want) {
			t.Errorf("create output %q does not contain %q", createOut.String(), want)
		}
	}

	var listOut, listErr bytes.Buffer
	root = NewRootCmd(&listOut, &listErr)
	root.SetArgs([]string{"archive", "list", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("archive list error = %v; stderr = %q", err, listErr.String())
	}
	for _, want := range []string{"snapshot", "FILES", "7", "7 B"} {
		if !strings.Contains(listOut.String(), want) {
			t.Errorf("list output %q does not contain %q", listOut.String(), want)
		}
	}

	archiveID := strings.Fields(createOut.String())[2]
	var verifyOut, verifyErr bytes.Buffer
	root = NewRootCmd(&verifyOut, &verifyErr)
	root.SetArgs([]string{"archive", "verify", archiveID, "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("archive verify error = %v; stderr = %q", err, verifyErr.String())
	}
	for _, want := range []string{"is valid", "artifacts: 1", "files: 1", "file_bytes: 7"} {
		if !strings.Contains(verifyOut.String(), want) {
			t.Errorf("verify output %q does not contain %q", verifyOut.String(), want)
		}
	}

	restoreTarget := filepath.Join(base, "restored")
	var restoreOut, restoreErr bytes.Buffer
	root = NewRootCmd(&restoreOut, &restoreErr)
	root.SetArgs([]string{"restore", archiveID, "--target", restoreTarget, "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("restore error = %v; stderr = %q", err, restoreErr.String())
	}
	restored, err := os.ReadFile(filepath.Join(restoreTarget, filepath.Base(source), "file.txt"))
	if err != nil || string(restored) != "payload" {
		t.Errorf("restored file = %q, error = %v", restored, err)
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

func (*fakeArchiveService) List(context.Context, app.ArchiveRepository) ([]manifest.Manifest, error) {
	return nil, nil
}

func (*fakeArchiveService) Verify(context.Context, app.VerifyArchiveRequest) (app.VerifyArchiveResult, error) {
	return app.VerifyArchiveResult{}, nil
}

func (*fakeArchiveService) Restore(context.Context, app.RestoreArchiveRequest) error {
	return nil
}
