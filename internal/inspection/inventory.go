package inspection

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"GoArchive/internal/app"
	"GoArchive/internal/progress"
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

	var result app.InventoryResult
	entries := make([]app.InventoryEntry, 0)
	detectTracker := progress.NewTracker(request.Progress, progress.PhaseDetect, "file formats", 0)
	hashTracker := progress.NewTracker(request.Progress, progress.PhaseHash, "source files", 0)
	inventoryTracker := progress.NewTracker(request.Progress, progress.PhaseInventory, "file catalog", 0)

	visitor := func(filePath string, info os.FileInfo) error {
		if _, skip := excluded[filepath.Clean(filePath)]; skip {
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
			Format:     detected.Name,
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

	if _, err := scan(ctx, request.Paths, request.FollowSymlinks, request.Progress, visitor); err != nil {
		return app.InventoryResult{}, err
	}
	detectTracker.Done()
	hashTracker.Done()
	inventoryTracker.Done()

	copiesByChecksum := make(map[string]int, len(entries))
	for _, entry := range entries {
		copiesByChecksum[entry.Checksum]++
	}

	result.Entries = make([]app.InventoryEntry, 0, len(entries))
	for _, entry := range entries {
		entry.DuplicateCopies = copiesByChecksum[entry.Checksum]
		entry.Duplicate = entry.DuplicateCopies > 1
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
