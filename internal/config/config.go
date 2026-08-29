package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	repositorypkg "github.com/manuelkienlein/goarchive/internal/repository"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const envPrefix = "GOARCHIVE"

// Config contains the application settings after Viper has merged defaults,
// a config file, environment variables, and command-line flags.
type Config struct {
	LogLevel           string                      `mapstructure:"log_level" yaml:"log_level,omitempty"`
	WorkingDir         string                      `mapstructure:"working_dir" yaml:"working_dir,omitempty"`
	SelectedRepository string                      `mapstructure:"repository" yaml:"-"`
	DefaultRepository  string                      `mapstructure:"default_repository" yaml:"default_repository,omitempty"`
	Modernize          ModernizeConfig             `mapstructure:"modernize" yaml:"modernize,omitempty"`
	Repositories       map[string]RepositoryConfig `mapstructure:"repositories" yaml:"repositories,omitempty"`

	// ConfigFile is the file Viper actually read. It is empty when no file was
	// found and the application is running with defaults/environment values.
	ConfigFile string `mapstructure:"-" yaml:"-"`
}

// RepositoryConfig describes one logical archive repository. The backend
// decides where objects are stored; Archive decides how data is packaged.
type RepositoryConfig struct {
	Description string        `mapstructure:"description" yaml:"description,omitempty"`
	Backend     string        `mapstructure:"backend" yaml:"backend"`
	Local       LocalConfig   `mapstructure:"local" yaml:"local,omitempty"`
	S3          S3Config      `mapstructure:"s3" yaml:"s3,omitempty"`
	Archive     ArchiveConfig `mapstructure:"archive" yaml:"archive,omitempty"`
}

type LocalConfig struct {
	Path string `mapstructure:"path" yaml:"path,omitempty"`
}

type S3Config struct {
	Bucket    string `mapstructure:"bucket" yaml:"bucket,omitempty"`
	Prefix    string `mapstructure:"prefix" yaml:"prefix,omitempty"`
	Region    string `mapstructure:"region" yaml:"region,omitempty"`
	Endpoint  string `mapstructure:"endpoint" yaml:"endpoint,omitempty"`
	PathStyle bool   `mapstructure:"path_style" yaml:"path_style,omitempty"`
}

type ArchiveConfig struct {
	Format      string `mapstructure:"format" yaml:"format,omitempty"`
	Compression string `mapstructure:"compression" yaml:"compression,omitempty"`
	Level       int    `mapstructure:"level" yaml:"level,omitempty"`
	PartSize    string `mapstructure:"part_size" yaml:"part_size,omitempty"`
}

// Load reads configuration with the following precedence (highest first):
// flags, environment variables, config file, defaults.
func Load(configFile string, flags *pflag.FlagSet) (Config, error) {
	v := viper.New()
	v.SetDefault("log_level", "info")
	v.SetDefault("working_dir", "./.goarchive-work")
	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()

	if err := bindFlags(v, flags); err != nil {
		return Config{}, err
	}

	if configFile != "" {
		v.SetConfigFile(configFile)
		if err := v.ReadInConfig(); err != nil {
			return Config{}, fmt.Errorf("read config %q: %w", configFile, err)
		}
	} else {
		v.SetConfigName(".goarchive")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")

		if userConfigDir, err := os.UserConfigDir(); err == nil {
			v.AddConfigPath(filepath.Join(userConfigDir, "goarchive"))
		}

		if err := v.ReadInConfig(); err != nil {
			var notFound viper.ConfigFileNotFoundError
			if !errors.As(err, &notFound) {
				return Config{}, fmt.Errorf("read config: %w", err)
			}
		}
	}

	var cfg Config
	if err := v.UnmarshalExact(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	cfg.applyDefaults()
	cfg.ConfigFile = v.ConfigFileUsed()
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate config: %w", err)
	}

	return cfg, nil
}

func (c *Config) applyDefaults() {
	for name, repository := range c.Repositories {
		if repository.Archive.Format == "" {
			repository.Archive.Format = "zip"
		}
		if repository.Archive.Compression == "" {
			repository.Archive.Compression = "deflate"
		}
		if repository.Archive.Level == 0 {
			repository.Archive.Level = 6
		}
		if repository.Archive.PartSize == "" {
			repository.Archive.PartSize = "1GiB"
		}
		c.Repositories[name] = repository
	}
}

// Validate checks configuration that can be verified without connecting to a
// repository.
func (c Config) Validate() error {
	if c.WorkingDir == "" {
		return errors.New("working_dir must not be empty")
	}
	if c.DefaultRepository != "" {
		if _, ok := c.Repositories[c.DefaultRepository]; !ok {
			return fmt.Errorf("default_repository %q is not defined", c.DefaultRepository)
		}
	}
	if err := c.Modernize.validate(false); err != nil {
		return fmt.Errorf("modernize: %w", err)
	}

	for name, repository := range c.Repositories {
		if strings.TrimSpace(name) == "" {
			return errors.New("repository name must not be empty")
		}

		switch repository.Backend {
		case "local":
			if repository.Local.Path == "" {
				return fmt.Errorf("repository %q: local.path must not be empty", name)
			}
		case "s3":
			if strings.TrimSpace(repository.S3.Bucket) == "" {
				return fmt.Errorf("repository %q: s3.bucket must not be empty", name)
			}
			if strings.TrimSpace(repository.S3.Bucket) != repository.S3.Bucket {
				return fmt.Errorf("repository %q: s3.bucket must not have surrounding whitespace", name)
			}
			normalized, err := repositorypkg.NormalizePrefix(repository.S3.Prefix)
			if err != nil {
				return fmt.Errorf("repository %q: %w", name, err)
			}
			if normalized != repository.S3.Prefix {
				return fmt.Errorf("repository %q: s3.prefix must be canonical without surrounding slashes", name)
			}
			if repository.S3.Endpoint != "" {
				parsed, err := url.Parse(repository.S3.Endpoint)
				if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
					return fmt.Errorf("repository %q: s3.endpoint must be an absolute HTTP(S) URL", name)
				}
			}
		case "":
			return fmt.Errorf("repository %q: backend must not be empty", name)
		default:
			return fmt.Errorf("repository %q: unsupported backend %q", name, repository.Backend)
		}
	}

	return nil
}

// ResolveRepository returns an explicitly selected repository, or the default
// repository when name is empty.
func (c Config) ResolveRepository(name string) (string, RepositoryConfig, error) {
	if name == "" {
		name = c.SelectedRepository
	}
	if name == "" {
		name = c.DefaultRepository
	}
	if name == "" {
		return "", RepositoryConfig{}, errors.New("no repository selected; use --repository or set default_repository")
	}

	repository, ok := c.Repositories[name]
	if !ok {
		return "", RepositoryConfig{}, fmt.Errorf("repository %q is not defined", name)
	}
	return name, repository, nil
}

// ResolveLocalPath resolves a local repository path relative to the config
// file. This keeps repository locations stable when the CLI is called from a
// different working directory.
func (c Config) ResolveLocalPath(repository RepositoryConfig) (string, error) {
	if repository.Backend != "local" {
		return "", fmt.Errorf("backend %q is not local", repository.Backend)
	}
	if filepath.IsAbs(repository.Local.Path) {
		return filepath.Clean(repository.Local.Path), nil
	}

	baseDirectory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve working directory: %w", err)
	}
	if c.ConfigFile != "" {
		configFile, err := filepath.Abs(c.ConfigFile)
		if err != nil {
			return "", fmt.Errorf("resolve config path %q: %w", c.ConfigFile, err)
		}
		baseDirectory = filepath.Dir(configFile)
	}
	return filepath.Clean(filepath.Join(baseDirectory, repository.Local.Path)), nil
}

// ResolveWorkingDir resolves the global working directory relative to the
// loaded configuration file, matching local repository path semantics.
func (c Config) ResolveWorkingDir() (string, error) {
	if filepath.IsAbs(c.WorkingDir) {
		return filepath.Clean(c.WorkingDir), nil
	}
	baseDirectory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve working directory: %w", err)
	}
	if c.ConfigFile != "" {
		configFile, err := filepath.Abs(c.ConfigFile)
		if err != nil {
			return "", fmt.Errorf("resolve config path %q: %w", c.ConfigFile, err)
		}
		baseDirectory = filepath.Dir(configFile)
	}
	return filepath.Clean(filepath.Join(baseDirectory, c.WorkingDir)), nil
}

func bindFlags(v *viper.Viper, flags *pflag.FlagSet) error {
	if flags == nil {
		return nil
	}

	bindings := map[string]string{
		"log_level":   "log-level",
		"working_dir": "working-dir",
		"repository":  "repository",
	}

	for key, flagName := range bindings {
		flag := flags.Lookup(flagName)
		if flag == nil {
			continue
		}
		if err := v.BindPFlag(key, flag); err != nil {
			return fmt.Errorf("bind flag %q: %w", flagName, err)
		}
	}

	return nil
}
