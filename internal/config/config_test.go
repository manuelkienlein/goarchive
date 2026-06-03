package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
)

func TestLoadPrecedence(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte("log_level: warn\noutput_dir: from-file\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOARCHIVE_LOG_LEVEL", "debug")

	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.String("log-level", "", "")
	flags.String("output-dir", "", "")
	if err := flags.Set("output-dir", "from-flag"); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(configFile, flags)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "debug")
	}
	if cfg.OutputDir != "from-flag" {
		t.Errorf("OutputDir = %q, want %q", cfg.OutputDir, "from-flag")
	}
	if cfg.ConfigFile != configFile {
		t.Errorf("ConfigFile = %q, want %q", cfg.ConfigFile, configFile)
	}
}

func TestLoadReturnsDefaultsWithoutConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GOARCHIVE_LOG_LEVEL", "")
	t.Setenv("GOARCHIVE_OUTPUT_DIR", "")

	cfg, err := Load("", nil)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
	if cfg.OutputDir != "./archives" {
		t.Errorf("OutputDir = %q, want %q", cfg.OutputDir, "./archives")
	}
}

func TestLoadFindsDefaultConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GOARCHIVE_LOG_LEVEL", "")
	t.Setenv("GOARCHIVE_OUTPUT_DIR", "")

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
