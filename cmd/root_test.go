package cmd

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"
	"github.com/manuelkienlein/goarchive/internal/manifest"

	"golang.org/x/image/bmp"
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

	if !strings.HasPrefix(stdout.String(), "Effective configuration\n\n") {
		t.Fatalf("output = %q", stdout.String())
	}
	requireSummaryValue(t, stdout.String(), "Config file", configFile)
	requireSummaryValue(t, stdout.String(), "Log level", "warn")
	requireSummaryValue(t, stdout.String(), "Working directory", "./work")
	requireSummaryValue(t, stdout.String(), "Modernize policy", "built-in")
	requireSummaryValue(t, stdout.String(), "Named policies", "0")
	requireSummaryValue(t, stdout.String(), "Modernize profile", "compatible")
	requireSummaryValue(t, stdout.String(), "Compression level", "5")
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
	if !strings.HasPrefix(checkOut.String(), "Repository check passed\n\n") {
		t.Fatalf("check output = %q", checkOut.String())
	}
	requireSummaryValue(t, checkOut.String(), "Name", "local-main")
	requireSummaryValue(t, checkOut.String(), "Schema version", "1")
	requireSummaryValue(t, checkOut.String(), "Objects", "0")
}

func TestRepositoryConfigurationCommands(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)

	var addOut, addErr bytes.Buffer
	root := NewRootCmd(&addOut, &addErr)
	root.SetArgs([]string{"repository", "add", "local-main", "--path", "./repository", "--init"})
	if err := root.Execute(); err != nil {
		t.Fatalf("repository add error = %v; stderr = %q", err, addErr.String())
	}
	if !strings.HasPrefix(addOut.String(), "Added repository local-main\n\n") {
		t.Fatalf("add output = %q", addOut.String())
	}
	requireSummaryValue(t, addOut.String(), "Default repository", "Yes")
	requireSummaryValue(t, addOut.String(), "Initialized", "Yes")
	configFile := filepath.Join(base, ".goarchive.yaml")
	if _, err := os.Stat(filepath.Join(base, "repository", "repository.json")); err != nil {
		t.Fatal(err)
	}

	root = NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "add", "secondary", "--path", "./secondary", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var defaultOut bytes.Buffer
	root = NewRootCmd(&defaultOut, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "default", "secondary", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(defaultOut.String(), "Default repository updated") {
		t.Errorf("default output = %q", defaultOut.String())
	}
	requireSummaryValue(t, defaultOut.String(), "Repository", "secondary")

	var removeOut bytes.Buffer
	root = NewRootCmd(&removeOut, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "remove", "secondary", "--unset-default", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(removeOut.String(), "Removed repository secondary") {
		t.Errorf("remove output = %q", removeOut.String())
	}
	requireSummaryValue(t, removeOut.String(), "Stored data", "Retained")
	loaded, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(loaded), "secondary:") {
		t.Errorf("secondary repository is still configured:\n%s", loaded)
	}
}

func TestRepositoryAddS3WritesBackendOptions(t *testing.T) {
	base := t.TempDir()
	configFile := filepath.Join(base, "config.yaml")
	if err := os.WriteFile(configFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{
		"repository", "add", "remote", "--backend", "s3",
		"--bucket", "archive-bucket", "--prefix", "family",
		"--region", "eu-central-1", "--endpoint", "http://127.0.0.1:9000",
		"--path-style", "--config", configFile,
	})
	if err := root.Execute(); err != nil {
		t.Fatalf("repository add error = %v", err)
	}
	cfg, err := appconfig.Load(configFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	repository := cfg.Repositories["remote"]
	if repository.Backend != "s3" || repository.S3.Bucket != "archive-bucket" || repository.S3.Prefix != "family" || repository.S3.Region != "eu-central-1" || repository.S3.Endpoint != "http://127.0.0.1:9000" || !repository.S3.PathStyle {
		t.Errorf("stored repository = %#v", repository)
	}
}

func TestRepositoryDeleteRequiresConfirmation(t *testing.T) {
	base := t.TempDir()
	configFile := filepath.Join(base, "config.yaml")
	contents := []byte("default_repository: local-main\nrepositories:\n  local-main:\n    backend: local\n    local:\n      path: ./repository\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "init", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	root = NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "delete", "local-main", "--config", configFile})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("repository delete error = %v, want confirmation error", err)
	}
	if _, err := os.Stat(filepath.Join(base, "repository", "repository.json")); err != nil {
		t.Fatal("repository was deleted without confirmation")
	}

	var deleteOut bytes.Buffer
	root = NewRootCmd(&deleteOut, &bytes.Buffer{})
	root.SetArgs([]string{"repository", "delete", "local-main", "--yes", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(deleteOut.String(), "Deleted repository data for local-main") {
		t.Errorf("delete output = %q", deleteOut.String())
	}
	requireSummaryValue(t, deleteOut.String(), "Configuration", "Retained; run `goarchive repository remove local-main` to remove it")
	if _, err := os.Stat(filepath.Join(base, "repository")); !os.IsNotExist(err) {
		t.Errorf("repository directory still exists: %v", err)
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

func TestArchiveCreatePassesS3ConfigurationToService(t *testing.T) {
	configDirectory := t.TempDir()
	configFile := filepath.Join(configDirectory, "config.yaml")
	contents := []byte(`
working_dir: ./work
default_repository: remote-cold
repositories:
  remote-cold:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: cold/family
      region: eu-central-1
      endpoint: http://127.0.0.1:9000
      path_style: true
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	service := &fakeArchiveService{}
	root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Archives: service})
	root.SetArgs([]string{"archive", "create", "source", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	repository := service.createRequest.Repository
	if repository.Name != "remote-cold" || repository.Backend != "s3" || repository.Location != "s3://archive-bucket/cold/family" {
		t.Errorf("repository selection = %#v", repository)
	}
	if repository.WorkingDir != filepath.Join(configDirectory, "work") {
		t.Errorf("working directory = %q", repository.WorkingDir)
	}
	if repository.S3.Bucket != "archive-bucket" || repository.S3.Prefix != "cold/family" || repository.S3.Region != "eu-central-1" || repository.S3.Endpoint != "http://127.0.0.1:9000" || !repository.S3.PathStyle {
		t.Errorf("S3 configuration = %#v", repository.S3)
	}
}

func TestArchiveCreateHonorsRepositoryOverride(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte(`
default_repository: primary
repositories:
  primary:
    backend: local
    local:
      path: ./primary
  secondary:
    backend: local
    local:
      path: ./secondary
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	service := &fakeArchiveService{}
	root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Archives: service})
	root.SetArgs([]string{"archive", "create", "source", "--repository", "secondary", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if service.createRequest.Repository.Name != "secondary" || !strings.HasSuffix(service.createRequest.Repository.Location, "secondary") {
		t.Errorf("repository override = %#v", service.createRequest.Repository)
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
	if !strings.HasPrefix(createOut.String(), "Created archive ") {
		t.Fatalf("create output = %q", createOut.String())
	}
	requireSummaryValue(t, createOut.String(), "Repository", "local-main")
	requireSummaryValue(t, createOut.String(), "Files", "1")
	requireSummaryValue(t, createOut.String(), "Directories", "1")
	requireSummaryValue(t, createOut.String(), "Symlinks", "0")
	requireSummaryValue(t, createOut.String(), "Source data", "7 (7 B)")
	requireSummaryValue(t, createOut.String(), "Artifacts", "1")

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
	if !strings.Contains(verifyOut.String(), "is valid\n\n") {
		t.Fatalf("verify output = %q", verifyOut.String())
	}
	requireSummaryValue(t, verifyOut.String(), "Artifacts", "1")
	requireSummaryValue(t, verifyOut.String(), "Files", "1")
	requireSummaryValue(t, verifyOut.String(), "File data", "7 (7 B)")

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

	root = NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"archive", "delete", archiveID, "--config", configFile})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("archive delete error = %v, want confirmation error", err)
	}
	var deleteOut bytes.Buffer
	root = NewRootCmd(&deleteOut, &bytes.Buffer{})
	root.SetArgs([]string{"archive", "delete", archiveID, "--yes", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("archive delete error = %v", err)
	}
	if !strings.Contains(deleteOut.String(), "Deleted archive") {
		t.Errorf("archive delete output = %q", deleteOut.String())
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
	requireSummaryValue(t, stdout.String(), "Files", "2")
	requireSummaryValue(t, stdout.String(), "Directories", "1")
	requireSummaryValue(t, stdout.String(), "Duplicate files", "1")
	requireSummaryValue(t, stdout.String(), "Duplicate data", "4 (4 B)")
	if !strings.Contains(stdout.String(), "\n\nExtensions\n\n") || !strings.Contains(stdout.String(), ".txt") {
		t.Errorf("output = %q", stdout.String())
	}
}

func TestModernizePlanCommandUsesPolicyService(t *testing.T) {
	// Converter readiness must not depend on tools installed on the test host.
	t.Setenv("PATH", t.TempDir())

	directory := t.TempDir()
	bmpFile, err := os.Create(filepath.Join(directory, "legacy.bmp"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bmp.Encode(bmpFile, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		bmpFile.Close()
		t.Fatal(err)
	}
	if err := bmpFile.Close(); err != nil {
		t.Fatal(err)
	}
	wav := append([]byte("RIFF"), []byte{0x04, 0x00, 0x00, 0x00}...)
	wav = append(wav, []byte("WAVEpayload")...)
	if err := os.WriteFile(filepath.Join(directory, "audio.wav"), wav, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "current.png"), []byte("\x89PNG\r\n\x1a\ncurrent"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"modernize", "scan", directory})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize scan error = %v; stderr = %q", err, stderr.String())
	}
	requireSummaryValue(t, stdout.String(), "Candidates", "2 files, 77 B")
	requireSummaryValue(t, stdout.String(), "Current", "1")
	requireSummaryValue(t, stdout.String(), "Ready", "1")
	requireSummaryValue(t, stdout.String(), "Unavailable", "1")
	for _, want := range []string{"Recommendations\n\n", "bmp", "png", "lossless", "wav", "m4a", "Not executable: ffmpeg, ffprobe."} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("plan output %q does not contain %q", stdout.String(), want)
		}
	}
}

func TestModernizeHelpListsProfilesAndManualVideoOptions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"modernize", "scan", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize help error = %v; stderr = %q", err, stderr.String())
	}
	for _, want := range []string{
		"compatible, archive, balanced, or compact",
		"--compression-level",
		"higher is smaller and more lossy",
		"--video-codec",
		"--video-container",
		"--policy",
		"--policy-file",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help output %q does not contain %q", stdout.String(), want)
		}
	}
}

func TestModernizeUsesPolicyFromApplicationConfig(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte(`
modernize:
  schema_version: 1
  default_policy: mac-compatible
  policies:
    archive-master:
      extends: archive
    mac-compatible:
      extends: balanced
      compression_level: 7
      video_codec: hevc
      video_container: mp4
      rules:
        wav: flac
      exclude_formats: [pdf]
      strict_pdfa: true
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	service := &fakeModernizationService{}
	root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{"modernize", "scan", "unused", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	request := service.planRequest
	if request.PolicyName != "mac-compatible" || request.Profile != "balanced" || request.CompressionLevel != 7 || request.VideoCodec != "hevc" ||
		request.VideoContainer != "mp4" || !request.StrictPDFA {
		t.Fatalf("policy request = %#v", request)
	}
	if request.Rules["wav"] != "flac" || len(request.Rules) != 1 || len(request.ExcludeFormats) != 1 || request.ExcludeFormats[0] != "pdf" {
		t.Errorf("policy collections = %#v", request)
	}

	service = &fakeModernizationService{}
	root = NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{"modernize", "scan", "unused", "--config", configFile, "--policy", "archive-master"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if request := service.planRequest; request.PolicyName != "archive-master" || request.Profile != "archive" || request.CompressionLevel != 0 {
		t.Fatalf("selected archive policy request = %#v", request)
	}
}

func TestModernizePolicyListAndShow(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte(`
modernize:
  schema_version: 1
  default_policy: mac-compact
  policies:
    preservation-master:
      extends: archive
    mac-compact:
      extends: compact
      compression_level: 7
      video_codec: hevc
      video_container: mp4
      rules:
        wav: flac
        avi: mp4-hevc
      exclude_formats: [pdf]
      strict_pdfa: true
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	var listOut, listErr bytes.Buffer
	root := NewRootCmd(&listOut, &listErr)
	root.SetArgs([]string{"modernize", "policy", "list", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize policy list error = %v; stderr = %q", err, listErr.String())
	}
	output := listOut.String()
	for _, want := range []string{
		"NAME",
		"DEFAULT",
		"COMPRESSION",
		"mac-compact",
		"hevc/mp4",
		"preservation-master",
		"ffv1/mkv",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("list output %q does not contain %q", output, want)
		}
	}
	if strings.Index(output, "mac-compact") > strings.Index(output, "preservation-master") {
		t.Errorf("policy list is not sorted: %q", output)
	}
	macLine := ""
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "mac-compact") {
			macLine = line
			break
		}
	}
	if fields := strings.Fields(macLine); len(fields) != 8 || fields[1] != "*" || fields[2] != "compact" || fields[3] != "7" || fields[4] != "hevc/mp4" || fields[5] != "2" || fields[6] != "1" || fields[7] != "yes" {
		t.Errorf("mac-compact row = %q", macLine)
	}

	var showOut, showErr bytes.Buffer
	root = NewRootCmd(&showOut, &showErr)
	root.SetArgs([]string{"modernize", "policy", "show", "mac-compact", "--config", configFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize policy show error = %v; stderr = %q", err, showErr.String())
	}
	output = showOut.String()
	if !strings.HasPrefix(output, "Modernization policy mac-compact\n\n") {
		t.Fatalf("show output = %q", output)
	}
	requireSummaryValue(t, output, "Source", configFile)
	requireSummaryValue(t, output, "Default policy", "Yes")
	requireSummaryValue(t, output, "Extends", "compact")
	requireSummaryValue(t, output, "Compression level", "7")
	requireSummaryValue(t, output, "Video codec", "hevc")
	requireSummaryValue(t, output, "Video container", "mp4")
	requireSummaryValue(t, output, "Strict PDF/A", "Yes")
	requireSummaryValue(t, output, "PDF/A ICC profile", "automatic")
	for _, want := range []string{"Rules (2):", "avi → mp4-hevc", "wav → flac", "Excluded formats (1):", "pdf"} {
		if !strings.Contains(output, want) {
			t.Errorf("show output %q does not contain %q", output, want)
		}
	}
	if strings.Index(output, "avi →") > strings.Index(output, "wav →") {
		t.Errorf("policy rules are not sorted: %q", output)
	}
}

func TestModernizePolicyShowUsesStandaloneCatalog(t *testing.T) {
	directory := t.TempDir()
	configFile := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(configFile, []byte("modernize:\n  policies:\n    from-config:\n      extends: compatible\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(directory, "policy.yaml")
	if err := os.WriteFile(policyFile, []byte("schema_version: 1\npolicies:\n  mac-compact:\n    extends: compact\n    video_container: mp4\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"modernize", "policy", "show", "mac-compact", "--config", configFile, "--policy-file", policyFile})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize policy show error = %v; stderr = %q", err, stderr.String())
	}
	output := stdout.String()
	requireSummaryValue(t, output, "Source", policyFile)
	requireSummaryValue(t, output, "Video codec", "av1")
	requireSummaryValue(t, output, "Video container", "mp4")
	if strings.Contains(output, "from-config") {
		t.Errorf("show output unexpectedly contains config catalog: %q", output)
	}
}

func TestModernizePolicyValidateIsStrictAndSkipsApplicationConfig(t *testing.T) {
	directory := t.TempDir()
	t.Chdir(directory)
	if err := os.WriteFile(".goarchive.yaml", []byte("unknown_application_setting: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(directory, "policy.yaml")
	if err := os.WriteFile(policyFile, []byte("schema_version: 1\ndefault_policy: mac-compact\npolicies:\n  mac-compact:\n    extends: compact\n    compression_level: 8\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"modernize", "policy", "validate", "./policy.yaml"})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize policy validate error = %v; stderr = %q", err, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "Policy catalog is valid\n\n") {
		t.Fatalf("validate output = %q", stdout.String())
	}
	requireSummaryValue(t, stdout.String(), "File", policyFile)
	requireSummaryValue(t, stdout.String(), "Schema version", "1")
	requireSummaryValue(t, stdout.String(), "Default policy", "mac-compact")
	requireSummaryValue(t, stdout.String(), "Policies", "1")

	invalidFile := filepath.Join(directory, "invalid.yaml")
	if err := os.WriteFile(invalidFile, []byte("schema_version: 1\npolicies:\n  custom:\n    extends: compact\n    video_codecc: av1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root = NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"modernize", "policy", "validate", invalidFile})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "field video_codecc not found") {
		t.Fatalf("invalid policy error = %v", err)
	}
}

func TestModernizePolicyFileReplacesConfigAndFlagsOverridePolicy(t *testing.T) {
	directory := t.TempDir()
	configFile := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(configFile, []byte(`
modernize:
  default_policy: config-archive
  policies:
    config-archive:
      extends: archive
      rules:
        bmp: png
      exclude_formats: [pdf]
      strict_pdfa: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(directory, "policy.yaml")
	if err := os.WriteFile(policyFile, []byte(`
schema_version: 1
default_policy: file-compact
policies:
  file-archive:
    extends: archive
  file-compact:
    extends: compact
    compression_level: 8
    video_codec: av1
    video_container: webm
    rules:
      wav: flac
    exclude_formats: [psd]
    strict_pdfa: true
`), 0o600); err != nil {
		t.Fatal(err)
	}

	service := &fakeModernizationService{}
	root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{
		"modernize", "scan", "unused", "--config", configFile, "--policy-file", policyFile, "--policy", "file-compact",
		"--profile", "balanced", "--compression-level", "7", "--video-codec", "hevc", "--video-container", "mp4",
		"--rule", "wav=m4a", "--rule", "avi=mp4", "--exclude-format", "jpg", "--strict-pdfa=false",
	})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	request := service.planRequest
	if request.PolicyName != "file-compact" || request.Profile != "balanced" || request.CompressionLevel != 7 || request.VideoCodec != "hevc" ||
		request.VideoContainer != "mp4" || request.StrictPDFA {
		t.Fatalf("overridden request = %#v", request)
	}
	if len(request.Rules) != 2 || request.Rules["wav"] != "m4a" || request.Rules["avi"] != "mp4" {
		t.Errorf("merged rules = %#v", request.Rules)
	}
	if len(request.ExcludeFormats) != 2 || request.ExcludeFormats[0] != "psd" || request.ExcludeFormats[1] != "jpg" {
		t.Errorf("merged exclusions = %#v", request.ExcludeFormats)
	}
}

func TestModernizeRejectsInvalidPolicyFileBeforeService(t *testing.T) {
	policyFile := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(policyFile, []byte("schema_version: 1\npolicies:\n  custom:\n    extends: compact\n    video_codecc: hevc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := &fakeModernizationService{}
	root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{"modernize", "scan", "unused", "--policy-file", policyFile})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "field video_codecc not found") {
		t.Fatalf("policy error = %v", err)
	}
	if service.planCalls != 0 {
		t.Fatal("modernization service was called for an invalid policy")
	}
}

func TestModernizeRejectsUnknownPolicyAndPolicyFileWithoutDefault(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configFile, []byte("modernize:\n  policies:\n    known:\n      extends: balanced\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := &fakeModernizationService{}
	root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{"modernize", "scan", "unused", "--config", configFile, "--policy", "missing"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "available: known") {
		t.Fatalf("unknown policy error = %v", err)
	}

	policyFile := filepath.Join(t.TempDir(), "policies.yaml")
	if err := os.WriteFile(policyFile, []byte("schema_version: 1\npolicies:\n  known:\n    extends: balanced\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root = NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{"modernize", "scan", "unused", "--policy-file", policyFile})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "no default_policy") {
		t.Fatalf("missing default policy error = %v", err)
	}
}

func TestModernizeRejectsInvalidCompressionFlags(t *testing.T) {
	for _, arguments := range [][]string{
		{"modernize", "scan", "unused", "--profile", "compact", "--compression-level", "0"},
		{"modernize", "scan", "unused", "--profile", "compact", "--compression-level", "10"},
	} {
		root := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
		root.SetArgs(arguments)
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "between 1 and 9") {
			t.Errorf("arguments %v error = %v", arguments, err)
		}
	}
}

func TestModernizeRejectsInvalidVideoOptionCombinations(t *testing.T) {
	for _, arguments := range [][]string{
		{"modernize", "scan", "unused", "--video-codec", "hevc", "--video-container", "webm"},
		{"modernize", "scan", "unused", "--video-codec", "ffv1", "--video-container", "mp4"},
		{"modernize", "scan", "unused", "--profile", "archive", "--compression-level", "7"},
	} {
		root := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
		root.SetArgs(arguments)
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "cannot be used") {
			t.Errorf("arguments %v error = %v", arguments, err)
		}
	}
}

func TestModernizeRunPassesPerformanceValidationAndMetadataOptions(t *testing.T) {
	service := &fakeModernizationService{}
	var stdout bytes.Buffer
	root := NewRootCmdWithServices(&stdout, &bytes.Buffer{}, app.Services{Modernizer: service})
	root.SetArgs([]string{
		"modernize", "run", "unused",
		"--target", "modernized",
		"--jobs", "3",
		"--encoding-speed", "slow",
		"--validation", "standard",
		"--strict-os-metadata",
	})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	request := service.executeRequest
	if service.executeCalls != 1 || request.Jobs != 3 || request.EncodingSpeed != "slow" ||
		request.ValidationLevel != "standard" || !request.StrictOSMetadata {
		t.Fatalf("run request = %#v; calls = %d", request, service.executeCalls)
	}
	if !strings.Contains(stdout.String(), "OS metadata included when present") {
		t.Fatalf("run output = %q", stdout.String())
	}
}

func TestModernizeRunCommandConvertsBMP(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.bmp")
	file, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := bmp.Encode(file, image.NewNRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "modernized")

	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetArgs([]string{"modernize", "run", source, "--target", target})
	if err := root.Execute(); err != nil {
		t.Fatalf("modernize run error = %v; stderr = %q", err, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "Modernization completed\n\n") {
		t.Fatalf("run output = %q", stdout.String())
	}
	requireSummaryValue(t, stdout.String(), "Converted", "1")
	requireSummaryValue(t, stdout.String(), "Skipped", "0")
	if !strings.Contains(stdout.String(), "Provenance:") {
		t.Errorf("run output lacks provenance: %q", stdout.String())
	}
	for _, expected := range []string{
		filepath.Join(target, "legacy.png"),
		filepath.Join(target, "modernization.json"),
	} {
		if _, err := os.Stat(expected); err != nil {
			t.Errorf("expected output %q: %v", expected, err)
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

func TestPathContains(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "nested", "config.yaml")
	outside := filepath.Join(filepath.Dir(root), "outside.yaml")

	contained, err := pathContains(root, inside)
	if err != nil || !contained {
		t.Errorf("pathContains(inside) = %t, %v", contained, err)
	}
	contained, err = pathContains(root, outside)
	if err != nil || contained {
		t.Errorf("pathContains(outside) = %t, %v", contained, err)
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

type fakeModernizationService struct {
	planCalls      int
	planRequest    app.ModernizeRequest
	executeCalls   int
	executeRequest app.ModernizeRequest
}

func (service *fakeModernizationService) Plan(_ context.Context, request app.ModernizeRequest) (app.ModernizePlan, error) {
	service.planCalls++
	service.planRequest = request
	level := request.CompressionLevel
	if level == 0 {
		level = 5
	}
	return app.ModernizePlan{Policy: app.ModernizePolicySummary{
		Name:             request.PolicyName,
		Profile:          request.Profile,
		CompressionLevel: level,
		VideoCodec:       request.VideoCodec,
		VideoContainer:   request.VideoContainer,
		Rules:            request.Rules,
		ExcludeFormats:   request.ExcludeFormats,
		PDFAICCProfile:   request.PDFICCProfile,
		StrictPDFA:       request.StrictPDFA,
	}}, nil
}

func (service *fakeModernizationService) Execute(_ context.Context, request app.ModernizeRequest) (app.ModernizeResult, error) {
	service.executeCalls++
	service.executeRequest = request
	return app.ModernizeResult{}, nil
}

type fakeArchiveService struct {
	createRequest app.CreateArchiveRequest
}

func (f *fakeArchiveService) Create(_ context.Context, request app.CreateArchiveRequest) (manifest.Manifest, error) {
	f.createRequest = request
	return manifest.Manifest{ArchiveID: "archive-123", CreatedAt: time.Now()}, nil
}

func (*fakeArchiveService) Delete(context.Context, app.DeleteArchiveRequest) (app.DeleteArchiveResult, error) {
	return app.DeleteArchiveResult{}, nil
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
