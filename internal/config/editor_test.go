package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAddRepositoryPreservesCommentsAndSetsFirstDefault(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), ".goarchive.yaml")
	if err := os.WriteFile(configFile, []byte("# keep this comment\nlog_level: warn\n"), 0o640); err != nil {
		t.Fatal(err)
	}

	result, err := AddRepository(configFile, "local-main", testLocalRepository("./archives"), false)
	if err != nil {
		t.Fatalf("AddRepository() error = %v", err)
	}
	if result.ConfigFile != configFile || !result.SetDefault {
		t.Errorf("AddRepository() result = %#v", result)
	}
	data, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# keep this comment") {
		t.Errorf("config comment was lost:\n%s", data)
	}
	info, err := os.Stat(configFile)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if info.Mode().Perm()&0o200 == 0 {
			t.Errorf("config permissions = %o, want writable file", info.Mode().Perm())
		}
	} else if info.Mode().Perm() != 0o640 {
		t.Errorf("config permissions = %o, want 640", info.Mode().Perm())
	}

	loaded, err := Load(configFile, nil)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.DefaultRepository != "local-main" || loaded.Repositories["local-main"].Local.Path != "./archives" {
		t.Errorf("loaded config = %#v", loaded)
	}
	if loaded.Repositories["local-main"].Archive.PartSize != "1GiB" {
		t.Errorf("archive config = %#v", loaded.Repositories["local-main"].Archive)
	}
}

func TestAddRepositoryCreatesDefaultConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())

	result, err := AddRepository("", "local-main", testLocalRepository("./archives"), false)
	if err != nil {
		t.Fatalf("AddRepository() error = %v", err)
	}
	if filepath.Base(result.ConfigFile) != ".goarchive.yaml" {
		t.Errorf("ConfigFile = %q", result.ConfigFile)
	}
	if _, err := os.Stat(result.ConfigFile); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryConfigMutations(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := AddRepository(configFile, "one", testLocalRepository("./one"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := AddRepository(configFile, "two", testLocalRepository("./two"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := AddRepository(configFile, "two", testLocalRepository("./duplicate"), false); err == nil {
		t.Fatal("AddRepository() accepted a duplicate name")
	}
	if _, err := RemoveRepository(configFile, "one", false); err == nil || !strings.Contains(err.Error(), "default") {
		t.Fatalf("RemoveRepository(default) error = %v", err)
	}
	if _, err := SetDefaultRepository(configFile, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveRepository(configFile, "one", false); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(configFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DefaultRepository != "two" || len(loaded.Repositories) != 1 {
		t.Errorf("loaded config = %#v", loaded)
	}
	if _, exists := loaded.Repositories["one"]; exists {
		t.Error("removed repository is still configured")
	}

	if _, err := UnsetDefaultRepository(configFile); err != nil {
		t.Fatal(err)
	}
	loaded, err = Load(configFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DefaultRepository != "" {
		t.Errorf("DefaultRepository = %q after unset", loaded.DefaultRepository)
	}
}

func TestAddRepositoryRejectsInvalidName(t *testing.T) {
	if _, err := AddRepository(filepath.Join(t.TempDir(), "config.yaml"), "../outside", testLocalRepository("./archive"), false); err == nil {
		t.Fatal("AddRepository() accepted an unsafe name")
	}
}

func TestAddRepositoryWritesS3PathStyleConfiguration(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	repository := RepositoryConfig{
		Backend: "s3",
		S3: S3Config{
			Bucket: "bucket", Prefix: "family", Region: "eu-central-1",
			Endpoint: "http://127.0.0.1:9000", PathStyle: true,
		},
		Archive: ArchiveConfig{Format: "zip", Compression: "deflate", Level: 6, PartSize: "1GiB"},
	}
	if _, err := AddRepository(configFile, "remote", repository, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"backend: s3", "bucket: bucket", "path_style: true"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config does not contain %q:\n%s", want, data)
		}
	}
}

func TestNonAddMutationDoesNotCreateConfigFile(t *testing.T) {
	directory := t.TempDir()
	t.Chdir(directory)

	if _, err := UnsetDefaultRepository(""); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("UnsetDefaultRepository() error = %v, want missing config error", err)
	}
	if _, err := os.Stat(filepath.Join(directory, ".goarchive.yaml")); !os.IsNotExist(err) {
		t.Errorf("config file was unexpectedly created: %v", err)
	}
}

func testLocalRepository(path string) RepositoryConfig {
	return RepositoryConfig{
		Backend: "local",
		Local:   LocalConfig{Path: path},
		Archive: ArchiveConfig{
			Format:      "zip",
			Compression: "deflate",
			Level:       6,
			PartSize:    "1GiB",
		},
	}
}
