package inspection

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

// Inventory builds a content-aware catalog of regular files. Checksums are
// calculated for every file so the CSV can always be filtered for duplicates
// without requiring a second invocation.
func (*Service) Inventory(ctx context.Context, request app.InventoryRequest) (app.InventoryResult, error) {
	if request.Filter.DuplicatesOnly && request.Filter.UniqueOnly {
		return app.InventoryResult{}, fmt.Errorf("duplicate and unique filters cannot be combined")
	}
	if request.Filter.MinimumSize < 0 || request.Filter.MaximumSize < 0 {
		return app.InventoryResult{}, fmt.Errorf("size filters cannot be negative")
	}
	if request.Filter.MaximumSize > 0 && request.Filter.MinimumSize > request.Filter.MaximumSize {
		return app.InventoryResult{}, fmt.Errorf("minimum size cannot exceed maximum size")
	}

	excluded, err := absolutePathSet(request.ExcludePaths)
	if err != nil {
		return app.InventoryResult{}, err
	}
	excludedDirectories, err := newDirectoryExcluder(request.Paths, request.ExcludeDirectories, request.FollowSymlinks)
	if err != nil {
		return app.InventoryResult{}, err
	}
	pathFilter, err := newInventoryPathFilter(request)
	if err != nil {
		return app.InventoryResult{}, err
	}

	var result app.InventoryResult
	entries := make([]app.InventoryEntry, 0)
	detectTracker := progress.NewTracker(request.Progress, progress.PhaseDetect, "file formats", 0)
	hashTracker := progress.NewTracker(request.Progress, progress.PhaseHash, "source files", 0)
	inventoryTracker := progress.NewTracker(request.Progress, progress.PhaseInventory, "file catalog", 0)

	visitor := func(filePath string, info os.FileInfo) error {
		if _, skip := excluded[filepath.Clean(filePath)]; skip {
			return nil
		}
		include, err := pathFilter.includeFile(filePath)
		if err != nil {
			return err
		}
		if !include {
			return nil
		}

		detectTracker.SetDetail(filePath)
		detected, err := DetectFormat(filePath)
		if err != nil {
			return err
		}
		detectTracker.Add(1)

		hashTracker.SetDetail(filePath)
		checksum, err := checksumFile(ctx, filePath, hashTracker)
		if err != nil {
			return err
		}

		entry := app.InventoryEntry{
			Path:       filepath.Clean(filePath),
			Directory:  filepath.Dir(filePath),
			Name:       filepath.Base(filePath),
			Extension:  fileExtension(filePath),
			Size:       info.Size(),
			Type:       mediaCategory(detected.MediaType),
			Format:     detected.Format,
			MediaType:  detected.MediaType,
			Checksum:   checksum,
			ModifiedAt: info.ModTime().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
			Mode:       info.Mode().String(),
		}
		entries = append(entries, entry)
		result.ScannedFiles++
		result.ScannedBytes += info.Size()
		inventoryTracker.Add(1)
		return nil
	}

	skipEntry := func(filePath string, info os.FileInfo) (bool, error) {
		if request.IgnoreHidden && hiddenEntry(filePath, info) ||
			excludedDirectories != nil && excludedDirectories.matches(filePath, info) {
			return true, nil
		}
		return pathFilter.skipEntry(filePath, info), nil
	}
	var onError scanErrorHandler
	if request.ContinueOnError {
		onError = func(filePath, operation string, err error) error {
			result.Errors = append(result.Errors, app.InventoryError{
				Path: filePath, Operation: operation, Message: err.Error(),
			})
			return nil
		}
	}
	if _, err := scanWithSkipperAndErrorHandler(
		ctx, request.Paths, request.FollowSymlinks, request.Progress, skipEntry, onError, visitor,
	); err != nil {
		return app.InventoryResult{}, err
	}
	detectTracker.Done()
	hashTracker.Done()
	inventoryTracker.Done()

	groupsByChecksum := make(map[string]*inventoryDuplicateGroup, len(entries))
	for _, entry := range entries {
		group := groupsByChecksum[entry.Checksum]
		if group == nil {
			group = &inventoryDuplicateGroup{Size: entry.Size}
			groupsByChecksum[entry.Checksum] = group
		}
		group.add(entry)
	}

	result.Entries = make([]app.InventoryEntry, 0, len(entries))
	for _, entry := range entries {
		group := groupsByChecksum[entry.Checksum]
		entry.DuplicateCopies = group.Copies
		entry.Duplicate = entry.DuplicateCopies > 1
		if entry.Duplicate {
			entry.DuplicateGroup = "sha256:" + entry.Checksum
			entry.DuplicateWastedBytes = int64(group.Copies-1) * group.Size
			entry.OldestCopy = group.OldestPath
			entry.NewestCopy = group.NewestPath
			entry.KeeperCandidate = entry.Path == group.OldestPath
		}
		if !matchesInventoryFilter(entry, request.Filter) {
			continue
		}
		result.Entries = append(result.Entries, entry)
		result.ExportedBytes += entry.Size
	}
	sort.Slice(result.Entries, func(i, j int) bool {
		return result.Entries[i].Path < result.Entries[j].Path
	})
	return result, nil
}

type inventoryDuplicateGroup struct {
	Copies         int
	Size           int64
	OldestPath     string
	OldestModified string
	NewestPath     string
	NewestModified string
}

func (group *inventoryDuplicateGroup) add(entry app.InventoryEntry) {
	group.Copies++
	if group.OldestPath == "" || entry.ModifiedAt < group.OldestModified ||
		entry.ModifiedAt == group.OldestModified && entry.Path < group.OldestPath {
		group.OldestPath = entry.Path
		group.OldestModified = entry.ModifiedAt
	}
	if group.NewestPath == "" || entry.ModifiedAt > group.NewestModified ||
		entry.ModifiedAt == group.NewestModified && entry.Path > group.NewestPath {
		group.NewestPath = entry.Path
		group.NewestModified = entry.ModifiedAt
	}
}

func hiddenEntry(_ string, info os.FileInfo) bool {
	name := info.Name()
	return strings.HasPrefix(name, ".") ||
		strings.EqualFold(name, "Thumbs.db") ||
		platformHiddenEntry(info)
}

// IsOSMetadata identifies disposable metadata created by common desktop
// operating systems without treating every dotfile as disposable.
func IsOSMetadata(_ string, info os.FileInfo) bool {
	name := info.Name()
	if strings.HasPrefix(name, "._") {
		return true
	}
	switch strings.ToLower(name) {
	case ".ds_store", ".spotlight-v100", ".trashes", ".fseventsd", "thumbs.db", "desktop.ini", "icon\r", "__macosx":
		return true
	default:
		return false
	}
}

type directoryExcluder struct {
	roots          []string
	patterns       []directoryPattern
	followSymlinks bool
}

type directoryPattern struct {
	value      string
	absolute   bool
	pathScoped bool
}

func newDirectoryExcluder(paths, values []string, followSymlinks bool) (*directoryExcluder, error) {
	patterns := make([]directoryPattern, 0, len(values))
	for _, raw := range values {
		for _, value := range strings.Split(raw, ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			value = filepath.Clean(filepath.FromSlash(value))
			if _, err := filepath.Match(value, ""); err != nil {
				return nil, fmt.Errorf("invalid excluded directory pattern %q: %w", value, err)
			}
			patterns = append(patterns, directoryPattern{
				value:      value,
				absolute:   filepath.IsAbs(value),
				pathScoped: strings.ContainsRune(value, filepath.Separator),
			})
		}
	}
	if len(patterns) == 0 {
		return nil, nil
	}

	roots := make([]string, 0, len(paths))
	for _, source := range paths {
		absolute, err := filepath.Abs(source)
		if err != nil {
			return nil, fmt.Errorf("resolve source path %q for directory filters: %w", source, err)
		}
		roots = append(roots, filepath.Clean(absolute))
	}
	return &directoryExcluder{roots: roots, patterns: patterns, followSymlinks: followSymlinks}, nil
}

func (excluder *directoryExcluder) matches(filePath string, info os.FileInfo) bool {
	if !info.IsDir() {
		if info.Mode()&os.ModeSymlink == 0 || !excluder.followSymlinks {
			return false
		}
		target, err := os.Stat(filePath)
		if err != nil || !target.IsDir() {
			return false
		}
	}

	filePath = filepath.Clean(filePath)
	for _, pattern := range excluder.patterns {
		switch {
		case pattern.absolute:
			if matched, _ := filepath.Match(pattern.value, filePath); matched {
				return true
			}
		case !pattern.pathScoped:
			if matched, _ := filepath.Match(pattern.value, info.Name()); matched {
				return true
			}
		default:
			for _, root := range excluder.roots {
				relative, err := filepath.Rel(root, filePath)
				if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
					continue
				}
				if matched, _ := filepath.Match(pattern.value, relative); matched {
					return true
				}
			}
		}
	}
	return false
}

func absolutePathSet(paths []string) (map[string]struct{}, error) {
	result := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolve excluded path %q: %w", path, err)
		}
		result[filepath.Clean(absolute)] = struct{}{}
	}
	return result, nil
}

func mediaCategory(mediaType string) string {
	category, _, found := strings.Cut(strings.ToLower(mediaType), "/")
	if !found || category == "" {
		return "unknown"
	}
	return category
}

func matchesInventoryFilter(entry app.InventoryEntry, filter app.InventoryFilter) bool {
	if entry.Size < filter.MinimumSize {
		return false
	}
	if filter.MaximumSize > 0 && entry.Size > filter.MaximumSize {
		return false
	}
	if filter.DuplicatesOnly && !entry.Duplicate {
		return false
	}
	if filter.UniqueOnly && entry.Duplicate {
		return false
	}
	if len(normalizedInventoryTypes(filter.ExcludeTypes)) > 0 && matchesInventoryType(entry, filter.ExcludeTypes) {
		return false
	}
	return matchesInventoryType(entry, filter.Types)
}

func matchesInventoryType(entry app.InventoryEntry, filters []string) bool {
	values := map[string]struct{}{
		strings.ToLower(entry.Type):                               {},
		strings.ToLower(entry.Format):                             {},
		strings.ToLower(entry.MediaType):                          {},
		strings.TrimPrefix(strings.ToLower(entry.Extension), "."): {},
	}
	for _, raw := range filters {
		for _, candidate := range strings.Split(raw, ",") {
			candidate = strings.TrimSpace(strings.ToLower(candidate))
			candidate = strings.TrimPrefix(candidate, ".")
			if candidate == "" {
				continue
			}
			if _, exists := values[candidate]; exists {
				return true
			}
			if strings.HasSuffix(candidate, "/*") && entry.Type == strings.TrimSuffix(candidate, "/*") {
				return true
			}
		}
	}
	return len(normalizedInventoryTypes(filters)) == 0
}

func normalizedInventoryTypes(filters []string) []string {
	var result []string
	for _, raw := range filters {
		for _, value := range strings.Split(raw, ",") {
			if value = strings.TrimSpace(value); value != "" {
				result = append(result, value)
			}
		}
	}
	return result
}
