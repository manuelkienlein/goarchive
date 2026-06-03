package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestLoadPrecedence(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte("log_level: warn\nworking_dir: from-file\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOARCHIVE_LOG_LEVEL", "debug")

	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.String("log-level", "", "")
	flags.String("working-dir", "", "")
	if err := flags.Set("working-dir", "from-flag"); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(configFile, flags)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "debug")
	}
	if cfg.WorkingDir != "from-flag" {
		t.Errorf("WorkingDir = %q, want %q", cfg.WorkingDir, "from-flag")
	}
	if cfg.ConfigFile != configFile {
		t.Errorf("ConfigFile = %q, want %q", cfg.ConfigFile, configFile)
	}
}

func TestLoadReturnsDefaultsWithoutConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GOARCHIVE_LOG_LEVEL", "")
	t.Setenv("GOARCHIVE_WORKING_DIR", "")

	cfg, err := Load("", nil)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
	if cfg.WorkingDir != "./.goarchive-work" {
		t.Errorf("WorkingDir = %q, want %q", cfg.WorkingDir, "./.goarchive-work")
	}
}

func TestLoadFindsDefaultConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GOARCHIVE_LOG_LEVEL", "")
	t.Setenv("GOARCHIVE_WORKING_DIR", "")

	if err := os.WriteFile(".goarchive.yaml", []byte("log_level: error\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load("", nil)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.LogLevel != "error" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "error")
	}
	if filepath.Base(cfg.ConfigFile) != ".goarchive.yaml" {
		t.Errorf("ConfigFile = %q, want .goarchive.yaml", cfg.ConfigFile)
	}
}

func TestLoadRepositoriesAndResolveDefault(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte(`
default_repository: cold-storage
repositories:
  cold-storage:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: family
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(configFile, nil)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	name, repository, err := cfg.ResolveRepository("")
	if err != nil {
		t.Fatalf("ResolveRepository() error = %v", err)
	}
	if name != "cold-storage" || repository.S3.Bucket != "archive-bucket" {
		t.Fatalf("resolved repository = %q %#v", name, repository)
	}
	if repository.Archive.Format != "zip" || repository.Archive.Compression != "deflate" {
		t.Errorf("archive defaults were not applied: %#v", repository.Archive)
	}
}

func TestLoadRejectsInvalidDefaultRepository(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configFile, []byte("default_repository: missing\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(configFile, nil); err == nil {
		t.Fatal("Load() error = nil, want validation error")
	}
}

func TestResolveLocalPathRelativeToConfigFile(t *testing.T) {
	configDirectory := t.TempDir()
	cfg := Config{ConfigFile: filepath.Join(configDirectory, ".goarchive.yaml")}
	repository := RepositoryConfig{Backend: "local", Local: LocalConfig{Path: "./archives"}}

	resolved, err := cfg.ResolveLocalPath(repository)
	if err != nil {
		t.Fatalf("ResolveLocalPath() error = %v", err)
	}
	want := filepath.Join(configDirectory, "archives")
	if resolved != want {
		t.Errorf("ResolveLocalPath() = %q, want %q", resolved, want)
	}
}

func TestResolveWorkingDirRelativeToConfigFile(t *testing.T) {
	configDirectory := t.TempDir()
	cfg := Config{ConfigFile: filepath.Join(configDirectory, ".goarchive.yaml"), WorkingDir: "./work"}
	resolved, err := cfg.ResolveWorkingDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(configDirectory, "work"); resolved != want {
		t.Errorf("ResolveWorkingDir() = %q, want %q", resolved, want)
	}
}

func TestLoadS3EndpointAndPathStyle(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte(`
repositories:
  compatible:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: family
      region: eu-central-1
      endpoint: http://127.0.0.1:9000
      path_style: true
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(configFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	s3 := cfg.Repositories["compatible"].S3
	if s3.Endpoint != "http://127.0.0.1:9000" || !s3.PathStyle || s3.Region != "eu-central-1" {
		t.Errorf("S3 config = %#v", s3)
	}
}

func TestLoadRejectsUnsafeS3Configuration(t *testing.T) {
	for name, s3 := range map[string]string{
		"unsafe prefix":        "prefix: ../outside",
		"noncanonical prefix":  "prefix: /family/",
		"invalid endpoint":     "endpoint: localhost:9000",
		"whitespace in bucket": "bucket: ' bucket '",
	} {
		t.Run(name, func(t *testing.T) {
			configFile := filepath.Join(t.TempDir(), "config.yaml")
			bucket := "bucket: bucket\n      "
			if strings.HasPrefix(s3, "bucket:") {
				bucket = ""
			}
			contents := "repositories:\n  remote:\n    backend: s3\n    s3:\n      " + bucket + s3 + "\n"
			if err := os.WriteFile(configFile, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(configFile, nil); err == nil {
				t.Fatal("Load() accepted unsafe S3 configuration")
			}
		})
	}
}
