package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"
)

var repositoryNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type AddRepositoryResult struct {
	ConfigFile string
	SetDefault bool
}

// ConfigFileForWrite returns the loaded config file or the default file in the
// current directory when no file exists yet. Existing symlinks are resolved so
// an atomic update changes their target instead of replacing the symlink.
func ConfigFileForWrite(configFile string) (string, error) {
	if configFile == "" {
		workingDirectory, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve working directory: %w", err)
		}
		return filepath.Join(workingDirectory, ".goarchive.yaml"), nil
	}

	absolute, err := filepath.Abs(configFile)
	if err != nil {
		return "", fmt.Errorf("resolve config file %q: %w", configFile, err)
	}
	info, err := os.Lstat(absolute)
	if errors.Is(err, os.ErrNotExist) {
		return filepath.Clean(absolute), nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect config file %q: %w", absolute, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("config file %q is not a regular file", absolute)
		}
		return filepath.Clean(absolute), nil
	}

	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve config file symlink %q: %w", absolute, err)
	}
	resolvedInfo, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("inspect config file %q: %w", resolved, err)
	}
	if !resolvedInfo.Mode().IsRegular() {
		return "", fmt.Errorf("config file %q is not a regular file", resolved)
	}
	return filepath.Clean(resolved), nil
}

func AddRepository(configFile, name string, repository RepositoryConfig, setDefault bool) (AddRepositoryResult, error) {
	if !repositoryNamePattern.MatchString(name) {
		return AddRepositoryResult{}, fmt.Errorf("repository name %q must match %s", name, repositoryNamePattern)
	}
	validation := Config{
		WorkingDir:   ".",
		Repositories: map[string]RepositoryConfig{name: repository},
	}
	if err := validation.Validate(); err != nil {
		return AddRepositoryResult{}, err
	}

	result := AddRepositoryResult{}
	configPath, err := updateConfigFile(configFile, true, func(root *yaml.Node) error {
		repositories, err := ensureMappingValue(root, "repositories")
		if err != nil {
			return err
		}
		if _, _, exists := findMappingValue(repositories, name); exists {
			return fmt.Errorf("repository %q is already configured", name)
		}
		wasEmpty := len(repositories.Content) == 0
		repositories.Content = append(
			repositories.Content,
			stringNode(name),
			repositoryNode(repository),
		)

		configuredDefault, _, defaultExists := findMappingValue(root, "default_repository")
		hasDefault := defaultExists && configuredDefault.Value != ""
		result.SetDefault = setDefault || (wasEmpty && !hasDefault)
		if result.SetDefault {
			setScalarMappingValue(root, "default_repository", name)
		}
		return nil
	})
	if err != nil {
		return AddRepositoryResult{}, err
	}
	result.ConfigFile = configPath
	return result, nil
}

func RemoveRepository(configFile, name string, unsetDefault bool) (string, error) {
	return updateConfigFile(configFile, false, func(root *yaml.Node) error {
		repositories, _, exists := findMappingValue(root, "repositories")
		if !exists || repositories.Kind != yaml.MappingNode {
			return fmt.Errorf("repository %q is not configured", name)
		}
		_, repositoryIndex, exists := findMappingValue(repositories, name)
		if !exists {
			return fmt.Errorf("repository %q is not configured", name)
		}

		if configuredDefault, defaultIndex, exists := findMappingValue(root, "default_repository"); exists && configuredDefault.Value == name {
			if !unsetDefault {
				return fmt.Errorf("repository %q is the default; select another default or use --unset-default", name)
			}
			removeMappingValue(root, defaultIndex)
		}
		removeMappingValue(repositories, repositoryIndex)
		return nil
	})
}

func SetDefaultRepository(configFile, name string) (string, error) {
	return updateConfigFile(configFile, false, func(root *yaml.Node) error {
		repositories, _, exists := findMappingValue(root, "repositories")
		if !exists || repositories.Kind != yaml.MappingNode {
			return fmt.Errorf("repository %q is not configured", name)
		}
		if _, _, exists := findMappingValue(repositories, name); !exists {
			return fmt.Errorf("repository %q is not configured", name)
		}
		setScalarMappingValue(root, "default_repository", name)
		return nil
	})
}

func UnsetDefaultRepository(configFile string) (string, error) {
	return updateConfigFile(configFile, false, func(root *yaml.Node) error {
		_, index, exists := findMappingValue(root, "default_repository")
		if exists {
			removeMappingValue(root, index)
		}
		return nil
	})
}

func updateConfigFile(configFile string, create bool, update func(*yaml.Node) error) (string, error) {
	configPath, err := ConfigFileForWrite(configFile)
	if err != nil {
		return "", err
	}
	document, mode, err := readConfigDocument(configPath, create)
	if err != nil {
		return "", err
	}
	root := document.Content[0]
	if err := update(root); err != nil {
		return "", err
	}
	if err := writeConfigDocument(configPath, document, mode); err != nil {
		return "", err
	}
	return configPath, nil
}

func readConfigDocument(configPath string, create bool) (*yaml.Node, os.FileMode, error) {
	data, err := os.ReadFile(configPath)
	mode := os.FileMode(0o600)
	if err == nil {
		info, statErr := os.Stat(configPath)
		if statErr != nil {
			return nil, 0, fmt.Errorf("inspect config file %q: %w", configPath, statErr)
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, 0, fmt.Errorf("read config file %q: %w", configPath, err)
	} else if !create {
		return nil, 0, fmt.Errorf("config file %q does not exist", configPath)
	}

	document := &yaml.Node{Kind: yaml.DocumentNode}
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	document.Content = []*yaml.Node{root}
	if len(bytes.TrimSpace(data)) == 0 {
		return document, mode, nil
	}
	if err := yaml.Unmarshal(data, document); err != nil {
		return nil, 0, fmt.Errorf("decode config file %q: %w", configPath, err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, 0, fmt.Errorf("config file %q must contain a YAML mapping", configPath)
	}
	return document, mode, nil
}

func writeConfigDocument(configPath string, document *yaml.Node, mode os.FileMode) error {
	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return fmt.Errorf("encode config file %q: %w", configPath, err)
	}
	if err := encoder.Close(); err != nil {
		return fmt.Errorf("encode config file %q: %w", configPath, err)
	}

	parent := filepath.Dir(configPath)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return fmt.Errorf("create config directory %q: %w", parent, err)
	}
	temporary, err := os.CreateTemp(parent, ".goarchive-config-*")
	if err != nil {
		return fmt.Errorf("create temporary config file: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	defer temporary.Close()
	if err := temporary.Chmod(mode.Perm()); err != nil {
		return fmt.Errorf("set temporary config permissions: %w", err)
	}
	if _, err := temporary.Write(encoded.Bytes()); err != nil {
		return fmt.Errorf("write temporary config file: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync temporary config file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary config file: %w", err)
	}
	if err := os.Rename(temporaryName, configPath); err != nil {
		return fmt.Errorf("publish config file %q: %w", configPath, err)
	}
	return nil
}

func repositoryNode(repository RepositoryConfig) *yaml.Node {
	result := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if repository.Description != "" {
		appendScalarMapping(result, "description", repository.Description)
	}
	appendScalarMapping(result, "backend", repository.Backend)
	switch repository.Backend {
	case "local":
		local := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		appendScalarMapping(local, "path", repository.Local.Path)
		appendMapping(result, "local", local)
	case "s3":
		s3 := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		appendScalarMapping(s3, "bucket", repository.S3.Bucket)
		if repository.S3.Prefix != "" {
			appendScalarMapping(s3, "prefix", repository.S3.Prefix)
		}
		if repository.S3.Region != "" {
			appendScalarMapping(s3, "region", repository.S3.Region)
		}
		if repository.S3.Endpoint != "" {
			appendScalarMapping(s3, "endpoint", repository.S3.Endpoint)
		}
		if repository.S3.PathStyle {
			appendBoolMapping(s3, "path_style", true)
		}
		appendMapping(result, "s3", s3)
	}
	archive := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendScalarMapping(archive, "format", repository.Archive.Format)
	appendScalarMapping(archive, "compression", repository.Archive.Compression)
	appendIntMapping(archive, "level", repository.Archive.Level)
	appendScalarMapping(archive, "part_size", repository.Archive.PartSize)
	appendMapping(result, "archive", archive)
	return result
}

func ensureMappingValue(mapping *yaml.Node, key string) (*yaml.Node, error) {
	if value, _, exists := findMappingValue(mapping, key); exists {
		if value.Tag == "!!null" {
			value.Kind = yaml.MappingNode
			value.Tag = "!!map"
			value.Value = ""
			value.Content = nil
			return value, nil
		}
		if value.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("config value %q must be a YAML mapping", key)
		}
		return value, nil
	}
	value := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendMapping(mapping, key, value)
	return value, nil
}

func findMappingValue(mapping *yaml.Node, key string) (*yaml.Node, int, bool) {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1], index, true
		}
	}
	return nil, 0, false
}

func setScalarMappingValue(mapping *yaml.Node, key, value string) {
	if existing, _, found := findMappingValue(mapping, key); found {
		existing.Kind = yaml.ScalarNode
		existing.Tag = "!!str"
		existing.Value = value
		existing.Content = nil
		return
	}
	appendScalarMapping(mapping, key, value)
}

func removeMappingValue(mapping *yaml.Node, keyIndex int) {
	mapping.Content = append(mapping.Content[:keyIndex], mapping.Content[keyIndex+2:]...)
}

func appendMapping(mapping *yaml.Node, key string, value *yaml.Node) {
	mapping.Content = append(mapping.Content, stringNode(key), value)
}

func appendScalarMapping(mapping *yaml.Node, key, value string) {
	appendMapping(mapping, key, stringNode(value))
}

func appendIntMapping(mapping *yaml.Node, key string, value int) {
	appendMapping(mapping, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("%d", value)})
}

func appendBoolMapping(mapping *yaml.Node, key string, value bool) {
	appendMapping(mapping, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprintf("%t", value)})
}

func stringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
