package inspection

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"GoArchive/internal/app"
)

type inventoryPathFilter struct {
	roots        []string
	includes     []pathPattern
	excludes     []pathPattern
	excludeNames []string
	ignore       *ignoreMatcher
}

type pathPattern struct {
	raw          string
	value        string
	absolute     bool
	basenameOnly bool
}

func newInventoryPathFilter(request app.InventoryRequest) (*inventoryPathFilter, error) {
	roots := make([]string, 0, len(request.Paths))
	for _, source := range request.Paths {
		absolute, err := filepath.Abs(source)
		if err != nil {
			return nil, fmt.Errorf("resolve source path %q for path filters: %w", source, err)
		}
		roots = append(roots, filepath.Clean(absolute))
	}
	sort.SliceStable(roots, func(i, j int) bool { return len(roots[i]) > len(roots[j]) })

	includes, err := compilePathPatterns(request.IncludePathPatterns, "included path")
	if err != nil {
		return nil, err
	}
	excludes, err := compilePathPatterns(request.ExcludePathPatterns, "excluded path")
	if err != nil {
		return nil, err
	}
	excludeNames, err := compileNamePatterns(request.ExcludeNames)
	if err != nil {
		return nil, err
	}
	ignore, err := newIgnoreMatcher(roots, request.RespectGitIgnore, request.IgnoreFiles)
	if err != nil {
		return nil, err
	}
	return &inventoryPathFilter{
		roots: roots, includes: includes, excludes: excludes,
		excludeNames: excludeNames, ignore: ignore,
	}, nil
}

func (filter *inventoryPathFilter) skipEntry(filePath string, info os.FileInfo) bool {
	if !info.IsDir() {
		return false
	}
	return matchesAnyPathPattern(filter.excludes, filter.roots, filePath)
}

func (filter *inventoryPathFilter) includeFile(filePath string) (bool, error) {
	if matchesAnyPathPattern(filter.excludes, filter.roots, filePath) ||
		matchesAnyNamePattern(filter.excludeNames, filepath.Base(filePath)) {
		return false, nil
	}
	ignored, err := filter.ignore.matches(filePath, false)
	if err != nil {
		return false, err
	}
	if ignored {
		return false, nil
	}
	return len(filter.includes) == 0 || matchesAnyPathPattern(filter.includes, filter.roots, filePath), nil
}

func compilePathPatterns(values []string, label string) ([]pathPattern, error) {
	var patterns []pathPattern
	for _, raw := range splitPatternValues(values) {
		absolute := filepath.IsAbs(filepath.FromSlash(raw))
		value := filepath.ToSlash(filepath.Clean(filepath.FromSlash(raw)))
		value = strings.TrimSuffix(value, "/")
		if value == "." || value == "" {
			return nil, fmt.Errorf("invalid %s pattern %q", label, raw)
		}
		if absolute {
			value = filepath.ToSlash(filepath.Clean(filepath.FromSlash(raw)))
		}
		if err := validateGlob(value); err != nil {
			return nil, fmt.Errorf("invalid %s pattern %q: %w", label, raw, err)
		}
		patterns = append(patterns, pathPattern{
			raw: raw, value: value, absolute: absolute,
			basenameOnly: !absolute && !strings.Contains(value, "/"),
		})
	}
	return patterns, nil
}

func compileNamePatterns(values []string) ([]string, error) {
	patterns := splitPatternValues(values)
	for _, pattern := range patterns {
		if strings.ContainsAny(pattern, `/\\`) {
			return nil, fmt.Errorf("invalid excluded name pattern %q: names cannot contain path separators", pattern)
		}
		if _, err := path.Match(pattern, ""); err != nil {
			return nil, fmt.Errorf("invalid excluded name pattern %q: %w", pattern, err)
		}
	}
	return patterns, nil
}

func splitPatternValues(values []string) []string {
	var result []string
	for _, raw := range values {
		for _, value := range strings.Split(raw, ",") {
			if value = strings.TrimSpace(value); value != "" {
				result = append(result, value)
			}
		}
	}
	return result
}

func matchesAnyNamePattern(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if matched, _ := path.Match(pattern, name); matched {
			return true
		}
	}
	return false
}

func matchesAnyPathPattern(patterns []pathPattern, roots []string, filePath string) bool {
	filePath = filepath.Clean(filePath)
	for _, pattern := range patterns {
		if pattern.absolute {
			if matchPathGlob(pattern.value, filepath.ToSlash(filePath)) {
				return true
			}
			continue
		}
		if pattern.basenameOnly {
			if matched, _ := path.Match(pattern.value, filepath.Base(filePath)); matched {
				return true
			}
			continue
		}
		for _, root := range roots {
			relative, ok := relativeWithin(root, filePath)
			if ok && matchPathGlob(pattern.value, filepath.ToSlash(relative)) {
				return true
			}
		}
	}
	return false
}

func relativeWithin(base, candidate string) (string, bool) {
	relative, err := filepath.Rel(base, candidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	if relative == "." {
		return filepath.Base(candidate), true
	}
	return relative, true
}

func validateGlob(pattern string) error {
	for _, segment := range strings.Split(pattern, "/") {
		if segment == "**" {
			continue
		}
		if _, err := path.Match(segment, ""); err != nil {
			return err
		}
	}
	return nil
}

func matchPathGlob(pattern, candidate string) bool {
	pattern = strings.TrimPrefix(filepath.ToSlash(pattern), "./")
	candidate = strings.TrimPrefix(filepath.ToSlash(candidate), "./")
	return matchPathSegments(strings.Split(pattern, "/"), strings.Split(candidate, "/"))
}

func matchPathSegments(pattern, candidate []string) bool {
	if len(pattern) == 0 {
		return len(candidate) == 0
	}
	if pattern[0] == "**" {
		return matchPathSegments(pattern[1:], candidate) ||
			len(candidate) > 0 && matchPathSegments(pattern, candidate[1:])
	}
	if len(candidate) == 0 {
		return false
	}
	matched, err := path.Match(pattern[0], candidate[0])
	return err == nil && matched && matchPathSegments(pattern[1:], candidate[1:])
}

type ignoreMatcher struct {
	roots            []string
	respectGitIgnore bool
	explicitRules    []ignoreRule
	gitIgnoreCache   map[string]ignoreFile
}

type ignoreFile struct {
	rules []ignoreRule
	err   error
}

type ignoreRule struct {
	source    string
	line      int
	base      string
	pattern   string
	negated   bool
	directory bool
	anchored  bool
	pathScope bool
}

func newIgnoreMatcher(roots []string, respectGitIgnore bool, ignoreFiles []string) (*ignoreMatcher, error) {
	matcher := &ignoreMatcher{
		roots: roots, respectGitIgnore: respectGitIgnore,
		gitIgnoreCache: make(map[string]ignoreFile),
	}
	for _, fileName := range splitPatternValues(ignoreFiles) {
		absolute, err := filepath.Abs(fileName)
		if err != nil {
			return nil, fmt.Errorf("resolve ignore file %q: %w", fileName, err)
		}
		rules, err := readIgnoreRules(absolute)
		if err != nil {
			return nil, err
		}
		matcher.explicitRules = append(matcher.explicitRules, rules...)
	}
	return matcher, nil
}

func (matcher *ignoreMatcher) matches(filePath string, isDirectory bool) (bool, error) {
	ignored := false
	if matcher.respectGitIgnore {
		root, ok := matchingRoot(matcher.roots, filePath)
		if ok {
			for _, directory := range directoriesBetween(root, filepath.Dir(filePath)) {
				ignorePath := filepath.Join(directory, ".gitignore")
				ignoreFile := matcher.cachedGitIgnore(ignorePath)
				if ignoreFile.err != nil {
					return false, ignoreFile.err
				}
				ignored = applyIgnoreRules(ignoreFile.rules, filePath, isDirectory, ignored)
			}
		}
	}
	ignored = applyIgnoreRules(matcher.explicitRules, filePath, isDirectory, ignored)
	return ignored, nil
}

func matchingRoot(roots []string, filePath string) (string, bool) {
	for _, root := range roots {
		if _, ok := relativeWithin(root, filePath); ok {
			return root, true
		}
	}
	return "", false
}

func directoriesBetween(root, target string) []string {
	if relative, ok := relativeWithin(root, target); !ok {
		return nil
	} else if relative == filepath.Base(target) && filepath.Clean(root) == filepath.Clean(target) {
		return []string{root}
	}

	directories := []string{root}
	relative, _ := filepath.Rel(root, target)
	if relative == "." {
		return directories
	}
	current := root
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		directories = append(directories, current)
	}
	return directories
}

func (matcher *ignoreMatcher) cachedGitIgnore(fileName string) ignoreFile {
	fileName = filepath.Clean(fileName)
	if cached, ok := matcher.gitIgnoreCache[fileName]; ok {
		return cached
	}
	rules, err := readIgnoreRules(fileName)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	result := ignoreFile{rules: rules, err: err}
	matcher.gitIgnoreCache[fileName] = result
	return result
}

func readIgnoreRules(fileName string) ([]ignoreRule, error) {
	file, err := os.Open(fileName)
	if err != nil {
		return nil, fmt.Errorf("read ignore file %q: %w", fileName, err)
	}
	defer file.Close()

	var rules []ignoreRule
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		rule, ok, err := parseIgnoreRule(fileName, lineNumber, scanner.Text())
		if err != nil {
			return nil, err
		}
		if ok {
			rules = append(rules, rule)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read ignore file %q: %w", fileName, err)
	}
	return rules, nil
}

func parseIgnoreRule(fileName string, lineNumber int, value string) (ignoreRule, bool, error) {
	value = strings.TrimSuffix(value, "\r")
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "#") {
		return ignoreRule{}, false, nil
	}
	if strings.HasPrefix(value, `\#`) || strings.HasPrefix(value, `\!`) {
		value = value[1:]
	}

	rule := ignoreRule{source: fileName, line: lineNumber, base: filepath.Dir(fileName)}
	if strings.HasPrefix(value, "!") {
		rule.negated = true
		value = strings.TrimPrefix(value, "!")
	}
	rule.directory = strings.HasSuffix(value, "/")
	value = strings.TrimSuffix(value, "/")
	rule.anchored = strings.HasPrefix(value, "/")
	value = strings.TrimPrefix(value, "/")
	value = filepath.ToSlash(filepath.Clean(filepath.FromSlash(value)))
	if value == "." || value == "" {
		return ignoreRule{}, false, fmt.Errorf("invalid ignore rule in %s:%d", fileName, lineNumber)
	}
	if err := validateGlob(value); err != nil {
		return ignoreRule{}, false, fmt.Errorf("invalid ignore rule in %s:%d: %w", fileName, lineNumber, err)
	}
	rule.pattern = value
	rule.pathScope = rule.anchored || strings.Contains(value, "/")
	return rule, true, nil
}

func applyIgnoreRules(rules []ignoreRule, filePath string, isDirectory, ignored bool) bool {
	for _, rule := range rules {
		if rule.matches(filePath, isDirectory) {
			ignored = !rule.negated
		}
	}
	return ignored
}

func (rule ignoreRule) matches(filePath string, isDirectory bool) bool {
	relative, ok := relativeWithin(rule.base, filePath)
	if !ok {
		return false
	}
	components := strings.Split(filepath.ToSlash(relative), "/")
	limit := len(components)
	if rule.directory && !isDirectory {
		limit--
	}
	for index := 1; index <= limit; index++ {
		candidate := strings.Join(components[:index], "/")
		if rule.pathScope {
			if matchPathGlob(rule.pattern, candidate) {
				return true
			}
			continue
		}
		if matched, _ := path.Match(rule.pattern, components[index-1]); matched {
			return true
		}
	}
	return false
}
