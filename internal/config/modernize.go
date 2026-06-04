package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const ModernizePolicySchemaVersion = 1

var modernizePolicyNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ModernizeConfig contains named policy overlays for the built-in modernize
// profiles. It is used below modernize in the application config and as the
// root object of a dedicated policy file.
type ModernizeConfig struct {
	SchemaVersion int                              `mapstructure:"schema_version" yaml:"schema_version,omitempty"`
	DefaultPolicy string                           `mapstructure:"default_policy" yaml:"default_policy,omitempty"`
	Policies      map[string]ModernizePolicyConfig `mapstructure:"policies" yaml:"policies,omitempty"`
}

// ModernizePolicyConfig defines one named policy. Extends always references a
// built-in profile; custom-policy inheritance is deliberately not supported so
// resolution remains flat, deterministic, and free of inheritance cycles.
type ModernizePolicyConfig struct {
	Extends          string            `mapstructure:"extends" yaml:"extends"`
	CompressionLevel *int              `mapstructure:"compression_level" yaml:"compression_level,omitempty"`
	VideoCodec       string            `mapstructure:"video_codec" yaml:"video_codec,omitempty"`
	VideoContainer   string            `mapstructure:"video_container" yaml:"video_container,omitempty"`
	Rules            map[string]string `mapstructure:"rules" yaml:"rules,omitempty"`
	ExcludeFormats   []string          `mapstructure:"exclude_formats" yaml:"exclude_formats,omitempty"`
	PDFAICCProfile   string            `mapstructure:"pdfa_icc_profile" yaml:"pdfa_icc_profile,omitempty"`
	StrictPDFA       *bool             `mapstructure:"strict_pdfa" yaml:"strict_pdfa,omitempty"`
}

// EffectiveModernizePolicy contains the values of a named policy after its
// built-in base profile and scalar defaults have been applied. Rules and
// exclusions remain the custom overlays declared by the named policy.
type EffectiveModernizePolicy struct {
	Extends          string
	CompressionLevel int
	VideoCodec       string
	VideoContainer   string
	Rules            map[string]string
	ExcludeFormats   []string
	PDFAICCProfile   string
	StrictPDFA       bool
}

// Effective validates and resolves a policy for display and inspection.
func (policy ModernizePolicyConfig) Effective() (EffectiveModernizePolicy, error) {
	if err := policy.validate(); err != nil {
		return EffectiveModernizePolicy{}, err
	}
	codec, container, err := effectivePolicyVideoTarget(policy)
	if err != nil {
		return EffectiveModernizePolicy{}, err
	}
	level := 5
	if policy.CompressionLevel != nil {
		level = *policy.CompressionLevel
	}
	strictPDFA := false
	if policy.StrictPDFA != nil {
		strictPDFA = *policy.StrictPDFA
	}
	return EffectiveModernizePolicy{
		Extends:          policy.Extends,
		CompressionLevel: level,
		VideoCodec:       codec,
		VideoContainer:   container,
		Rules:            cloneStringMap(policy.Rules),
		ExcludeFormats:   append([]string(nil), policy.ExcludeFormats...),
		PDFAICCProfile:   policy.PDFAICCProfile,
		StrictPDFA:       strictPDFA,
	}, nil
}

// LoadModernizePolicyFile reads a strict, versioned YAML catalog. Unknown
// fields and multiple YAML documents are rejected so misspelled settings never
// silently fall back to a built-in default.
func LoadModernizePolicyFile(path string) (ModernizeConfig, string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return ModernizeConfig{}, "", errors.New("policy file path must not be empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ModernizeConfig{}, "", fmt.Errorf("resolve policy file %q: %w", path, err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return ModernizeConfig{}, "", fmt.Errorf("inspect policy file %q: %w", absolute, err)
	}
	if !info.Mode().IsRegular() {
		return ModernizeConfig{}, "", fmt.Errorf("policy file %q is not a regular file", absolute)
	}
	contents, err := os.ReadFile(absolute)
	if err != nil {
		return ModernizeConfig{}, "", fmt.Errorf("read policy file %q: %w", absolute, err)
	}

	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	var catalog ModernizeConfig
	if err := decoder.Decode(&catalog); err != nil {
		return ModernizeConfig{}, "", fmt.Errorf("decode policy file %q: %w", absolute, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("multiple YAML documents are not supported")
		}
		return ModernizeConfig{}, "", fmt.Errorf("decode policy file %q: %w", absolute, err)
	}
	if err := catalog.validate(true); err != nil {
		return ModernizeConfig{}, "", fmt.Errorf("validate policy file %q: %w", absolute, err)
	}
	resolveModernizePolicyPaths(&catalog, absolute)
	return catalog, absolute, nil
}

// ResolveModernizePolicies returns the policy catalog from the application
// config with relative file references anchored to the config file rather than
// the current process directory.
func (c Config) ResolveModernizePolicies() ModernizeConfig {
	catalog := cloneModernizeConfig(c.Modernize)
	resolveModernizePolicyPaths(&catalog, c.ConfigFile)
	return catalog
}

func (catalog ModernizeConfig) validate(requireVersion bool) error {
	if requireVersion && catalog.SchemaVersion != ModernizePolicySchemaVersion {
		return fmt.Errorf("schema_version must be %d", ModernizePolicySchemaVersion)
	}
	if !requireVersion && catalog.SchemaVersion != 0 && catalog.SchemaVersion != ModernizePolicySchemaVersion {
		return fmt.Errorf("unsupported schema_version %d", catalog.SchemaVersion)
	}
	if requireVersion && len(catalog.Policies) == 0 {
		return errors.New("policies must define at least one named policy")
	}
	if catalog.DefaultPolicy != strings.TrimSpace(catalog.DefaultPolicy) {
		return errors.New("default_policy must not have surrounding whitespace")
	}
	if catalog.DefaultPolicy != "" {
		if _, found := catalog.Policies[catalog.DefaultPolicy]; !found {
			return fmt.Errorf("default_policy %q is not defined in policies", catalog.DefaultPolicy)
		}
	}

	for _, name := range sortedPolicyNames(catalog.Policies) {
		if !modernizePolicyNamePattern.MatchString(name) {
			return fmt.Errorf("policy name %q must match %s", name, modernizePolicyNamePattern)
		}
		if isBuiltInModernizeProfile(name) {
			return fmt.Errorf("policy name %q is reserved for a built-in profile", name)
		}
		if err := catalog.Policies[name].validate(); err != nil {
			return fmt.Errorf("policy %q: %w", name, err)
		}
	}
	return nil
}

func (policy ModernizePolicyConfig) validate() error {
	if !isBuiltInModernizeProfile(policy.Extends) {
		return fmt.Errorf("extends must be compatible, archive, balanced, or compact (got %q)", policy.Extends)
	}
	if policy.CompressionLevel != nil && (*policy.CompressionLevel < 1 || *policy.CompressionLevel > 9) {
		return errors.New("compression_level must be between 1 and 9")
	}
	if strings.TrimSpace(policy.VideoCodec) != policy.VideoCodec {
		return errors.New("video_codec must not have surrounding whitespace")
	}
	if strings.TrimSpace(policy.VideoContainer) != policy.VideoContainer {
		return errors.New("video_container must not have surrounding whitespace")
	}
	codec, container, err := effectivePolicyVideoTarget(policy)
	if err != nil {
		return err
	}
	if policy.CompressionLevel != nil && codec == "ffv1" {
		return errors.New("compression_level cannot be used with lossless video codec ffv1")
	}
	if !validPolicyVideoCombination(codec, container) {
		return fmt.Errorf("video codec %q cannot be used with container %q", codec, container)
	}
	for _, source := range sortedMapKeys(policy.Rules) {
		target := policy.Rules[source]
		if strings.TrimSpace(source) == "" || strings.TrimSpace(target) == "" {
			return errors.New("rules must use non-empty source and target names")
		}
	}
	for index, format := range policy.ExcludeFormats {
		if strings.TrimSpace(strings.TrimPrefix(format, ".")) == "" {
			return fmt.Errorf("exclude_formats[%d] must not be empty", index)
		}
	}
	return nil
}

func effectivePolicyVideoTarget(policy ModernizePolicyConfig) (string, string, error) {
	codec, container := builtInPolicyVideoTarget(policy.Extends)
	if policy.VideoCodec != "" {
		codec = strings.ToLower(policy.VideoCodec)
		if codec != "h264" && codec != "hevc" && codec != "av1" && codec != "ffv1" {
			return "", "", fmt.Errorf("unknown video_codec %q", policy.VideoCodec)
		}
	}
	if policy.VideoContainer != "" {
		container = strings.ToLower(strings.TrimPrefix(policy.VideoContainer, "."))
		if container != "mp4" && container != "webm" && container != "mkv" {
			return "", "", fmt.Errorf("unknown video_container %q", policy.VideoContainer)
		}
	} else if policy.VideoCodec != "" {
		container = defaultPolicyVideoContainer(codec)
	}
	return codec, container, nil
}

func builtInPolicyVideoTarget(profile string) (string, string) {
	switch profile {
	case "archive":
		return "ffv1", "mkv"
	case "balanced":
		return "hevc", "mp4"
	case "compact":
		return "av1", "webm"
	default:
		return "h264", "mp4"
	}
}

func defaultPolicyVideoContainer(codec string) string {
	switch codec {
	case "h264", "hevc":
		return "mp4"
	case "av1":
		return "webm"
	default:
		return "mkv"
	}
}

func validPolicyVideoCombination(codec, container string) bool {
	switch container {
	case "mp4":
		return codec == "h264" || codec == "hevc" || codec == "av1"
	case "webm":
		return codec == "av1"
	case "mkv":
		return codec == "ffv1"
	default:
		return false
	}
}

func isBuiltInModernizeProfile(value string) bool {
	switch value {
	case "compatible", "archive", "balanced", "compact":
		return true
	default:
		return false
	}
}

func cloneModernizeConfig(catalog ModernizeConfig) ModernizeConfig {
	clone := catalog
	clone.Policies = make(map[string]ModernizePolicyConfig, len(catalog.Policies))
	for name, policy := range catalog.Policies {
		if policy.CompressionLevel != nil {
			level := *policy.CompressionLevel
			policy.CompressionLevel = &level
		}
		if policy.StrictPDFA != nil {
			strict := *policy.StrictPDFA
			policy.StrictPDFA = &strict
		}
		policy.Rules = cloneStringMap(policy.Rules)
		policy.ExcludeFormats = append([]string(nil), policy.ExcludeFormats...)
		clone.Policies[name] = policy
	}
	return clone
}

func resolveModernizePolicyPaths(catalog *ModernizeConfig, ownerFile string) {
	for name, policy := range catalog.Policies {
		policy.PDFAICCProfile = resolveRelativePolicyPath(policy.PDFAICCProfile, ownerFile)
		catalog.Policies[name] = policy
	}
}

func resolveRelativePolicyPath(value, ownerFile string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	base, err := os.Getwd()
	if err != nil {
		return filepath.Clean(value)
	}
	if ownerFile != "" {
		base = filepath.Dir(ownerFile)
	}
	return filepath.Clean(filepath.Join(base, value))
}

func sortedPolicyNames(values map[string]ModernizePolicyConfig) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneStringMap(values map[string]string) map[string]string {
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}
