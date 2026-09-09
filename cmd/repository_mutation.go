package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"
	appconfig "github.com/manuelkienlein/goarchive/internal/config"

	"github.com/spf13/cobra"
)

type repositoryAddOptions struct {
	backend          string
	path             string
	bucket           string
	prefix           string
	region           string
	endpoint         string
	pathStyle        bool
	description      string
	format           string
	compression      string
	compressionLevel int
	partSize         string
	setDefault       bool
	initialize       bool
}

func newRepositoryAddCmd(service app.RepositoryService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	options := repositoryAddOptions{}
	command := &cobra.Command{
		Use:   "add [name]",
		Short: "Add a repository to the YAML configuration",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := current()
			name := ""
			if len(args) > 0 {
				name = args[0]
			} else {
				if !ui.canPrompt(cmd) {
					return errors.New("repository name is required in non-interactive mode; pass a name or run in a terminal")
				}
				if len(cfg.Repositories) == 0 {
					options.setDefault = true
				}
				var err error
				name, err = runRepositoryWizard(cmd, &options, ui)
				if err != nil {
					return err
				}
			}
			if _, exists := cfg.Repositories[name]; exists {
				return fmt.Errorf("repository %q is already configured", name)
			}
			repository, err := options.repositoryConfig()
			if err != nil {
				return err
			}

			var initializedID, initializedLocation string
			if options.initialize {
				if service == nil {
					return pendingFeature("repository add --init")
				}
				configPath, err := appconfig.ConfigFileForWrite(cfg.ConfigFile)
				if err != nil {
					return err
				}
				pathConfig := appconfig.Config{ConfigFile: configPath, WorkingDir: cfg.WorkingDir}
				if pathConfig.WorkingDir == "" {
					pathConfig.WorkingDir = "./.goarchive-work"
				}
				workingDir, err := pathConfig.ResolveWorkingDir()
				if err != nil {
					return err
				}
				initializedLocation = repositoryDestination(repository)
				if repository.Backend == "local" {
					initializedLocation, err = pathConfig.ResolveLocalPath(repository)
					if err != nil {
						return err
					}
					containsConfig, err := pathContains(initializedLocation, configPath)
					if err != nil {
						return err
					}
					if containsConfig {
						return fmt.Errorf("repository path %q must not contain config file %q", initializedLocation, configPath)
					}
				}
				progressRun := startProgress(cmd, ui)
				defer progressRun.Stop()
				metadata, err := service.Initialize(progressRun.Context(), app.RepositoryRequest{
					Name:        name,
					Description: repository.Description,
					Backend:     repository.Backend,
					Location:    initializedLocation,
					WorkingDir:  workingDir,
					S3: app.S3Repository{
						Bucket:    repository.S3.Bucket,
						Prefix:    repository.S3.Prefix,
						Region:    repository.S3.Region,
						Endpoint:  repository.S3.Endpoint,
						PathStyle: repository.S3.PathStyle,
					},
					Progress: progressRun.Reporter(),
				})
				progressRun.Stop()
				if err != nil {
					return fmt.Errorf("initialize repository before adding configuration: %w", err)
				}
				initializedID = metadata.ID
			}

			added, err := appconfig.AddRepository(cfg.ConfigFile, name, repository, options.setDefault)
			if err != nil {
				if initializedLocation != "" {
					return fmt.Errorf("repository was initialized at %q but updating its configuration failed: %w", initializedLocation, err)
				}
				return err
			}
			entries := []summaryEntry{
				summaryItem("Config file", added.ConfigFile),
				summaryItem("Backend", repository.Backend),
				summaryItem("Destination", repositoryDestination(repository)),
				summaryItem("Default repository", yesNo(added.SetDefault)),
			}
			if initializedLocation != "" {
				entries = append(entries,
					summaryItem("Initialized", "Yes"),
					summaryItem("ID", initializedID),
					summaryItem("Location", initializedLocation),
				)
			}
			return writeSummary(cmd.OutOrStdout(), "Added repository "+name, entries...)
		},
	}

	flags := command.Flags()
	flags.StringVar(&options.backend, "backend", "local", "repository backend (local or s3)")
	flags.StringVar(&options.path, "path", "", "local repository path")
	flags.StringVar(&options.bucket, "bucket", "", "S3 bucket")
	flags.StringVar(&options.prefix, "prefix", "", "S3 object prefix")
	flags.StringVar(&options.region, "region", "", "S3 region")
	flags.StringVar(&options.endpoint, "endpoint", "", "S3-compatible endpoint")
	flags.BoolVar(&options.pathStyle, "path-style", false, "use path-style S3 addressing")
	flags.StringVar(&options.description, "description", "", "repository description")
	flags.StringVar(&options.format, "format", "zip", "archive format")
	flags.StringVar(&options.compression, "compression", "deflate", "archive compression")
	flags.IntVar(&options.compressionLevel, "compression-level", 6, "compression level")
	flags.StringVar(&options.partSize, "part-size", "1GiB", "target size per archive part")
	flags.BoolVar(&options.setDefault, "default", false, "make this the default repository")
	flags.BoolVar(&options.initialize, "init", false, "initialize the repository after validation")
	return command
}

func (options repositoryAddOptions) repositoryConfig() (appconfig.RepositoryConfig, error) {
	if strings.TrimSpace(options.partSize) == "" {
		return appconfig.RepositoryConfig{}, errors.New("--part-size must not be empty")
	}
	if options.format != "zip" {
		return appconfig.RepositoryConfig{}, fmt.Errorf("archive format %q is not supported", options.format)
	}
	switch options.compression {
	case "deflate", "store", "none":
	default:
		return appconfig.RepositoryConfig{}, fmt.Errorf("ZIP compression %q is not supported", options.compression)
	}
	if options.compressionLevel < -2 || options.compressionLevel > 9 {
		return appconfig.RepositoryConfig{}, fmt.Errorf("compression level %d is outside the supported range -2..9", options.compressionLevel)
	}

	repository := appconfig.RepositoryConfig{
		Description: options.description,
		Backend:     options.backend,
		Archive: appconfig.ArchiveConfig{
			Format:      options.format,
			Compression: options.compression,
			Level:       options.compressionLevel,
			PartSize:    options.partSize,
		},
	}
	switch options.backend {
	case "local":
		if strings.TrimSpace(options.path) == "" {
			return appconfig.RepositoryConfig{}, errors.New("--path is required for a local repository")
		}
		if options.bucket != "" || options.prefix != "" || options.region != "" || options.endpoint != "" || options.pathStyle {
			return appconfig.RepositoryConfig{}, errors.New("S3 options cannot be used with --backend local")
		}
		repository.Local.Path = options.path
	case "s3":
		if strings.TrimSpace(options.bucket) == "" {
			return appconfig.RepositoryConfig{}, errors.New("--bucket is required for an S3 repository")
		}
		if options.path != "" {
			return appconfig.RepositoryConfig{}, errors.New("--path cannot be used with --backend s3")
		}
		repository.S3 = appconfig.S3Config{
			Bucket:    options.bucket,
			Prefix:    options.prefix,
			Region:    options.region,
			Endpoint:  options.endpoint,
			PathStyle: options.pathStyle,
		}
	default:
		return appconfig.RepositoryConfig{}, fmt.Errorf("unsupported backend %q", options.backend)
	}
	validation := appconfig.Config{
		WorkingDir:   ".",
		Repositories: map[string]appconfig.RepositoryConfig{"repository": repository},
	}
	if err := validation.Validate(); err != nil {
		return appconfig.RepositoryConfig{}, err
	}
	return repository, nil
}

func newRepositoryDefaultCmd(current func() appconfig.Config) *cobra.Command {
	var unset bool
	command := &cobra.Command{
		Use:     "default [name]",
		Aliases: []string{"use"},
		Short:   "Show or persist the default repository",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := current()
			if unset {
				if len(args) != 0 {
					return errors.New("--unset cannot be combined with a repository name")
				}
				configFile, err := appconfig.UnsetDefaultRepository(cfg.ConfigFile)
				if err != nil {
					return err
				}
				return writeSummary(
					cmd.OutOrStdout(),
					"Default repository unset",
					summaryItem("Config file", configFile),
				)
			}
			if len(args) == 0 {
				if cfg.DefaultRepository == "" {
					_, err := fmt.Fprintln(cmd.OutOrStdout(), "No default repository configured.")
					return err
				}
				_, err := fmt.Fprintln(cmd.OutOrStdout(), cfg.DefaultRepository)
				return err
			}
			name := args[0]
			if _, _, err := cfg.ResolveRepository(name); err != nil {
				return err
			}
			configFile, err := appconfig.SetDefaultRepository(cfg.ConfigFile, name)
			if err != nil {
				return err
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Default repository updated",
				summaryItem("Repository", name),
				summaryItem("Config file", configFile),
			)
		},
	}
	command.Flags().BoolVar(&unset, "unset", false, "remove the configured default repository")
	return command
}

func newRepositoryRemoveCmd(current func() appconfig.Config) *cobra.Command {
	var unsetDefault bool
	command := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a repository from the YAML configuration without deleting data",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := current()
			name := args[0]
			if _, _, err := cfg.ResolveRepository(name); err != nil {
				return err
			}
			configFile, err := appconfig.RemoveRepository(cfg.ConfigFile, name, unsetDefault)
			if err != nil {
				return err
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Removed repository "+name,
				summaryItem("Config file", configFile),
				summaryItem("Stored data", "Retained"),
			)
		},
	}
	command.Flags().BoolVar(&unsetDefault, "unset-default", false, "unset the default when removing that repository")
	return command
}

func newRepositoryDeleteCmd(service app.RepositoryService, current func() appconfig.Config, ui *uiOptions) *cobra.Command {
	var confirmed, force bool
	command := &cobra.Command{
		Use:   "delete <name>",
		Short: "Permanently delete an initialized repository and its data",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if !confirmed {
				return fmt.Errorf("refusing to delete repository %q without --yes", name)
			}
			cfg := current()
			request, err := repositoryRequest(cfg, name)
			if err != nil {
				return err
			}
			if cfg.ConfigFile != "" && request.Backend == "local" {
				configPath, err := appconfig.ConfigFileForWrite(cfg.ConfigFile)
				if err != nil {
					return err
				}
				containsConfig, err := pathContains(request.Location, configPath)
				if err != nil {
					return err
				}
				if containsConfig {
					return fmt.Errorf("refusing to delete repository %q because it contains config file %q", name, configPath)
				}
			}
			if service == nil {
				return pendingFeature("repository delete")
			}
			progressRun := startProgress(cmd, ui)
			defer progressRun.Stop()
			request.Progress = progressRun.Reporter()
			deleted, err := service.Delete(progressRun.Context(), app.DeleteRepositoryRequest{
				Repository: request,
				Force:      force,
			})
			progressRun.Stop()
			if err != nil {
				return fmt.Errorf("delete repository: %w", err)
			}
			return writeSummary(
				cmd.OutOrStdout(),
				"Deleted repository data for "+name,
				summaryItem("Location", request.Location),
				summaryItem("Objects", deleted.Objects),
				summaryItem("Deleted data", fmt.Sprintf("%d (%s)", deleted.Bytes, humanBytes(deleted.Bytes))),
				summaryItem("Configuration", "Retained; run `goarchive repository remove "+name+"` to remove it"),
			)
		},
	}
	command.Flags().BoolVar(&confirmed, "yes", false, "confirm permanent repository deletion")
	command.Flags().BoolVar(&force, "force", false, "delete a repository that still contains archived data")
	return command
}

func pathContains(root, candidate string) (bool, error) {
	rootPath, err := resolvePathThroughExistingAncestor(root)
	if err != nil {
		return false, fmt.Errorf("resolve path %q: %w", root, err)
	}
	candidatePath, err := resolvePathThroughExistingAncestor(candidate)
	if err != nil {
		return false, fmt.Errorf("resolve path %q: %w", candidate, err)
	}
	relative, err := filepath.Rel(filepath.Clean(rootPath), filepath.Clean(candidatePath))
	if err != nil {
		return false, fmt.Errorf("compare paths %q and %q: %w", root, candidate, err)
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))), nil
}

func resolvePathThroughExistingAncestor(value string) (string, error) {
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	current := filepath.Clean(absolute)
	var missing []string
	for {
		if _, err := os.Lstat(current); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("path %q has no existing ancestor", value)
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", err
	}
	for index := len(missing) - 1; index >= 0; index-- {
		resolved = filepath.Join(resolved, missing[index])
	}
	return filepath.Clean(resolved), nil
}
