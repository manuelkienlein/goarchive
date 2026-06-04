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

func TestLoadModernizePolicyFromApplicationConfig(t *testing.T) {
	configDirectory := t.TempDir()
	configFile := filepath.Join(configDirectory, "config.yaml")
	contents := []byte(`
modernize:
  schema_version: 1
  default_policy: mac-balanced
  policies:
    archive-master:
      extends: archive
    mac-balanced:
      extends: balanced
      compression_level: 7
      video_codec: hevc
      video_container: mp4
      rules:
        wav: flac
      exclude_formats: [pdf, psd]
      pdfa_icc_profile: ./profiles/srgb.icc
      strict_pdfa: true
`)
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(configFile, nil)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	catalog := cfg.ResolveModernizePolicies()
	policy := catalog.Policies["mac-balanced"]
	if catalog.DefaultPolicy != "mac-balanced" || len(catalog.Policies) != 2 || policy.Extends != "balanced" || policy.CompressionLevel == nil || *policy.CompressionLevel != 7 ||
		policy.VideoCodec != "hevc" || policy.VideoContainer != "mp4" || policy.StrictPDFA == nil || !*policy.StrictPDFA {
		t.Fatalf("modernize policy = %#v", policy)
	}
	if policy.Rules["wav"] != "flac" || len(policy.ExcludeFormats) != 2 {
		t.Errorf("modernize collections = %#v", policy)
	}
	if want := filepath.Join(configDirectory, "profiles", "srgb.icc"); policy.PDFAICCProfile != want {
		t.Errorf("PDFAICCProfile = %q, want %q", policy.PDFAICCProfile, want)
	}
}

func TestLoadModernizePolicyFileIsStrictVersionedAndResolvesPaths(t *testing.T) {
	directory := t.TempDir()
	policyFile := filepath.Join(directory, "policy.yaml")
	contents := []byte(`
schema_version: 1
default_policy: maximum-compression
policies:
  archive-master:
    extends: archive
  maximum-compression:
    extends: compact
    compression_level: 8
    video_codec: av1
    video_container: mp4
    rules:
      wav: flac
    exclude_formats:
      - pdf
    pdfa_icc_profile: ./srgb.icc
    strict_pdfa: false
`)
	if err := os.WriteFile(policyFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	catalog, resolved, err := LoadModernizePolicyFile(policyFile)
	if err != nil {
		t.Fatalf("LoadModernizePolicyFile() error = %v", err)
	}
	policy := catalog.Policies["maximum-compression"]
	if resolved != policyFile || catalog.DefaultPolicy != "maximum-compression" || len(catalog.Policies) != 2 || policy.CompressionLevel == nil || *policy.CompressionLevel != 8 || policy.StrictPDFA == nil || *policy.StrictPDFA {
		t.Fatalf("loaded catalog = %#v, path = %q", catalog, resolved)
	}
	if want := filepath.Join(directory, "srgb.icc"); policy.PDFAICCProfile != want {
		t.Errorf("PDFAICCProfile = %q, want %q", policy.PDFAICCProfile, want)
	}

	for name, invalid := range map[string]string{
		"missing version":    "policies:\n  custom:\n    extends: compact\n",
		"unknown field":      "schema_version: 1\npolicies:\n  custom:\n    extends: compact\n    video_codecc: av1\n",
		"invalid level":      "schema_version: 1\npolicies:\n  custom:\n    extends: compact\n    compression_level: 10\n",
		"missing extends":    "schema_version: 1\npolicies:\n  custom: {}\n",
		"invalid video":      "schema_version: 1\npolicies:\n  custom:\n    extends: archive\n    video_container: mp4\n",
		"custom inheritance": "schema_version: 1\npolicies:\n  base:\n    extends: compatible\n  child:\n    extends: base\n",
		"missing default":    "schema_version: 1\ndefault_policy: missing\npolicies:\n  custom:\n    extends: compact\n",
		"reserved name":      "schema_version: 1\npolicies:\n  archive:\n    extends: archive\n",
		"multiple docs":      "schema_version: 1\npolicies:\n  custom:\n    extends: compact\n---\nschema_version: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "invalid.yaml")
			if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadModernizePolicyFile(path); err == nil {
				t.Fatal("LoadModernizePolicyFile() accepted invalid policy")
			}
		})
	}
}

func TestModernizePolicyEffectiveValuesAreResolvedAndDetached(t *testing.T) {
	level := 8
	strict := true
	policy := ModernizePolicyConfig{
		Extends:          "compact",
		CompressionLevel: &level,
		VideoContainer:   "mp4",
		Rules:            map[string]string{"wav": "flac"},
		ExcludeFormats:   []string{"pdf"},
		StrictPDFA:       &strict,
	}

	effective, err := policy.Effective()
	if err != nil {
		t.Fatalf("Effective() error = %v", err)
	}
	if effective.Extends != "compact" || effective.CompressionLevel != 8 || effective.VideoCodec != "av1" || effective.VideoContainer != "mp4" || !effective.StrictPDFA {
		t.Fatalf("effective policy = %#v", effective)
	}
	effective.Rules["wav"] = "m4a"
	effective.ExcludeFormats[0] = "psd"
	if policy.Rules["wav"] != "flac" || policy.ExcludeFormats[0] != "pdf" {
		t.Fatalf("effective collections alias input: policy = %#v, effective = %#v", policy, effective)
	}

	inherited, err := (ModernizePolicyConfig{Extends: "compatible"}).Effective()
	if err != nil {
		t.Fatalf("Effective() inherited error = %v", err)
	}
	if inherited.CompressionLevel != 5 || inherited.VideoCodec != "h264" || inherited.VideoContainer != "mp4" || inherited.StrictPDFA {
		t.Errorf("inherited effective policy = %#v", inherited)
	}
}

func TestLoadRejectsUnknownApplicationConfigFields(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configFile, []byte("modernize:\n  profile: compact\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(configFile, nil); err == nil || !strings.Contains(err.Error(), "profile") {
		t.Fatalf("Load() error = %v, want unknown-field error", err)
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
