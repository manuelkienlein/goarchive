package modernize

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"GoArchive/internal/app"
	"GoArchive/internal/inspection"
	"GoArchive/internal/progress"
)

type runSource struct {
	path        string
	physical    string
	prefix      string
	isDirectory bool
}

type conversionCandidate struct {
	sourcePath     string
	targetPath     string
	targetRelative string
	info           os.FileInfo
	sourceFormat   string
	targetFormat   string
	converter      converter
}

func (service *Service) Execute(ctx context.Context, request app.ModernizeRequest) (app.ModernizeResult, error) {
	result := app.ModernizeResult{}
	if len(request.Paths) == 0 {
		return result, errors.New("at least one source path is required")
	}
	if strings.TrimSpace(request.TargetDir) == "" {
		return result, errors.New("modernization target must not be empty")
	}
	if !request.KeepOriginals {
		return result, errors.New("source deletion is not supported; --keep-originals must remain enabled")
	}
	if request.DryRun {
		return result, errors.New("modernization execution cannot be combined with dry-run planning")
	}
	if service.converters == nil {
		return result, errors.New("modernization converters are not configured")
	}
	if service.now == nil {
		return result, errors.New("modernization clock is not configured")
	}

	sources, err := normalizeRunSources(request.Paths, request.FollowSymlinks)
	if err != nil {
		return result, err
	}
	targetRoot, err := resolveTargetRoot(request.TargetDir)
	if err != nil {
		return result, err
	}
	for _, source := range sources {
		if pathsOverlap(source.physical, targetRoot) {
			return result, fmt.Errorf("modernization target %q overlaps source %q", targetRoot, source.path)
		}
	}

	candidates, skipped, walkedDirectories, err := service.inventoryConversions(ctx, request, sources)
	if err != nil {
		return result, err
	}
	for _, directory := range walkedDirectories {
		if pathsOverlap(directory, targetRoot) {
			return result, fmt.Errorf("modernization target %q overlaps traversed source directory %q", targetRoot, directory)
		}
	}
	result.Skipped = skipped
	if len(candidates) == 0 {
		return result, nil
	}

	if err := prepareTarget(targetRoot, candidates); err != nil {
		return result, err
	}
	for index := range candidates {
		candidates[index].targetPath = filepath.Join(targetRoot, filepath.FromSlash(candidates[index].targetRelative))
	}
	var conversionBytes int64
	for _, candidate := range candidates {
		conversionBytes += candidate.info.Size()
	}
	conversionTracker := progress.NewTracker(request.Progress, progress.PhaseConvert, "source files", conversionBytes)

	created := make([]string, 0, len(candidates))
	complete := false
	defer func() {
		if complete {
			return
		}
		for index := len(created) - 1; index >= 0; index-- {
			_ = os.Remove(created[index])
		}
	}()

	manifest := provenanceManifest{
		SchemaVersion: provenanceSchemaVersion,
		CreatedAt:     service.now().UTC(),
		Tool: provenanceTool{
			Name:    "goarchive",
			Version: valueOrUnknown(request.ToolVersion),
		},
		KeepOriginals: true,
		Sources:       sourcePaths(sources),
		Statistics: provenanceStats{
			Skipped: skipped,
		},
	}
	for _, candidate := range candidates {
		entry, err := convertCandidate(ctx, targetRoot, candidate, conversionTracker)
		if err != nil {
			return app.ModernizeResult{}, fmt.Errorf("convert %q: %w", candidate.sourcePath, err)
		}
		created = append(created, candidate.targetPath)
		manifest.Entries = append(manifest.Entries, entry)
		manifest.Statistics.Converted++
		manifest.Statistics.InputBytes += entry.Input.Size
		manifest.Statistics.OutputBytes += entry.Output.Size
		conversionTracker.Add(candidate.info.Size())
	}
	conversionTracker.Done()

	provenancePath := filepath.Join(targetRoot, provenanceFileName)
	publishTracker := progress.NewTracker(request.Progress, progress.PhasePublish, provenanceFileName, 1)
	if err := publishProvenance(ctx, provenancePath, manifest); err != nil {
		return app.ModernizeResult{}, err
	}
	publishTracker.Set(1)
	publishTracker.Done()
	complete = true
	result.Converted = manifest.Statistics.Converted
	result.InputBytes = manifest.Statistics.InputBytes
	result.OutputBytes = manifest.Statistics.OutputBytes
	result.ProvenancePath = provenancePath
	return result, nil
}

func (service *Service) inventoryConversions(ctx context.Context, request app.ModernizeRequest, sources []runSource) ([]conversionCandidate, int64, []string, error) {
	var candidates []conversionCandidate
	var skipped int64
	destinations := make(map[string]string)
	override := strings.ToLower(strings.TrimSpace(request.TargetFormat))
	detectTracker := progress.NewTracker(request.Progress, progress.PhaseDetect, "conversion candidates", 0)

	walked, err := inspection.WalkFilesWithProgress(ctx, request.Paths, request.FollowSymlinks, request.Progress, func(filePath string, info os.FileInfo) error {
		detectTracker.SetDetail(filePath)
		detected, err := inspection.DetectFormat(filePath)
		if err != nil {
			return err
		}
		detectTracker.Add(1)
		selected, exists := policyForMediaType(detected.MediaType)
		if !exists {
			skipped++
			return nil
		}
		targetFormat := selected.targetFormat
		if override != "" {
			targetFormat = override
		}
		selectedConverter, exists := service.converters[converterKey{sourceMediaType: detected.MediaType, targetFormat: targetFormat}]
		if !exists {
			if override != "" {
				return fmt.Errorf("no converter is registered for %s -> %s", detected.Format, targetFormat)
			}
			skipped++
			return nil
		}

		logicalPath, err := logicalSourcePath(filePath, sources)
		if err != nil {
			return err
		}
		targetRelative := replaceExtension(logicalPath, targetFormat)
		collisionKey := filepath.Clean(filepath.FromSlash(targetRelative))
		if previous, exists := destinations[collisionKey]; exists {
			return fmt.Errorf("sources %q and %q both map to target %q", previous, filePath, targetRelative)
		}
		destinations[collisionKey] = filePath
		candidates = append(candidates, conversionCandidate{
			sourcePath:     filePath,
			targetRelative: filepath.ToSlash(collisionKey),
			info:           info,
			sourceFormat:   detected.Format,
			targetFormat:   targetFormat,
			converter:      selectedConverter,
		})
		return nil
	})
	if err != nil {
		return nil, 0, nil, err
	}
	detectTracker.Done()
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].targetRelative < candidates[j].targetRelative })
	return candidates, skipped, walked.PhysicalDirectories, nil
}

func normalizeRunSources(paths []string, followSymlinks bool) ([]runSource, error) {
	sources := make([]runSource, 0, len(paths))
	seen := make(map[string]struct{})
	prefixes := make(map[string]string)
	for _, input := range paths {
		absolute, err := filepath.Abs(input)
		if err != nil {
			return nil, fmt.Errorf("resolve source %q: %w", input, err)
		}
		absolute = filepath.Clean(absolute)
		if _, exists := seen[absolute]; exists {
			continue
		}
		seen[absolute] = struct{}{}

		info, err := os.Lstat(absolute)
		if err != nil {
			return nil, fmt.Errorf("inspect source %q: %w", input, err)
		}
		resolvedInfo := info
		if info.Mode()&os.ModeSymlink != 0 && followSymlinks {
			resolvedInfo, err = os.Stat(absolute)
			if err != nil {
				return nil, fmt.Errorf("follow source symlink %q: %w", input, err)
			}
		}
		physical, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return nil, fmt.Errorf("resolve source %q: %w", input, err)
		}
		physical, err = filepath.Abs(physical)
		if err != nil {
			return nil, fmt.Errorf("resolve source %q: %w", input, err)
		}
		prefix := filepath.Base(absolute)
		if previous, exists := prefixes[prefix]; exists {
			return nil, fmt.Errorf("sources %q and %q use the same target prefix %q", previous, input, prefix)
		}
		prefixes[prefix] = input
		sources = append(sources, runSource{
			path:        absolute,
			physical:    filepath.Clean(physical),
			prefix:      prefix,
			isDirectory: resolvedInfo.IsDir(),
		})
	}
	return sources, nil
}

func logicalSourcePath(filePath string, sources []runSource) (string, error) {
	for _, source := range sources {
		if !source.isDirectory {
			if filePath == source.path {
				return source.prefix, nil
			}
			continue
		}
		relative, err := filepath.Rel(source.path, filePath)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			continue
		}
		return filepath.ToSlash(filepath.Join(source.prefix, relative)), nil
	}
	return "", fmt.Errorf("file %q is outside the supplied source roots", filePath)
}

func replaceExtension(filePath, targetFormat string) string {
	extension := filepath.Ext(filePath)
	base := strings.TrimSuffix(filePath, extension)
	return filepath.ToSlash(base + "." + targetFormat)
}

func resolveTargetRoot(target string) (string, error) {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve modernization target %q: %w", target, err)
	}
	absolute = filepath.Clean(absolute)
	if info, err := os.Lstat(absolute); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("modernization target %q must not be a symlink", target)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect modernization target %q: %w", target, err)
	}
	return resolveThroughExistingAncestor(absolute)
}

func resolveThroughExistingAncestor(target string) (string, error) {
	current := target
	var missing []string
	for {
		_, err := os.Lstat(current)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect path %q: %w", current, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("path %q has no existing ancestor", target)
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", current, err)
	}
	for index := len(missing) - 1; index >= 0; index-- {
		resolved = filepath.Join(resolved, missing[index])
	}
	return filepath.Clean(resolved), nil
}

func prepareTarget(targetRoot string, candidates []conversionCandidate) error {
	if err := os.MkdirAll(targetRoot, 0o750); err != nil {
		return fmt.Errorf("create modernization target %q: %w", targetRoot, err)
	}
	info, err := os.Lstat(targetRoot)
	if err != nil {
		return fmt.Errorf("inspect modernization target %q: %w", targetRoot, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("modernization target %q is not a real directory", targetRoot)
	}
	provenancePath := filepath.Join(targetRoot, provenanceFileName)
	if _, err := os.Lstat(provenancePath); err == nil {
		return fmt.Errorf("provenance file %q already exists", provenancePath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect provenance target %q: %w", provenancePath, err)
	}
	for _, candidate := range candidates {
		targetPath := filepath.Join(targetRoot, filepath.FromSlash(candidate.targetRelative))
		if err := rejectSymlinkComponents(targetRoot, filepath.Dir(targetPath)); err != nil {
			return err
		}
		if _, err := os.Lstat(targetPath); err == nil {
			return fmt.Errorf("modernization target %q already exists", targetPath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect modernization target %q: %w", targetPath, err)
		}
	}
	return nil
}

func rejectSymlinkComponents(root, target string) error {
	relative, err := filepath.Rel(root, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return fmt.Errorf("target path %q escapes modernization root %q", target, root)
	}
	current := root
	if relative == "." {
		return nil
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect target path component %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("target path component %q is a symlink", current)
		}
		if !info.IsDir() {
			return fmt.Errorf("target path component %q is not a directory", current)
		}
	}
	return nil
}

func convertCandidate(
	ctx context.Context,
	targetRoot string,
	candidate conversionCandidate,
	tracker *progress.Tracker,
) (provenanceEntry, error) {
	tracker.SetDetailImmediate("hashing source: " + candidate.sourcePath)
	inputChecksum, inputSize, err := checksumFile(ctx, candidate.sourcePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if inputSize != candidate.info.Size() {
		return provenanceEntry{}, fmt.Errorf("source size changed from %d to %d bytes", candidate.info.Size(), inputSize)
	}

	parent := filepath.Dir(candidate.targetPath)
	if err := rejectSymlinkComponents(targetRoot, parent); err != nil {
		return provenanceEntry{}, err
	}
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return provenanceEntry{}, fmt.Errorf("create target directory: %w", err)
	}
	if err := rejectSymlinkComponents(targetRoot, parent); err != nil {
		return provenanceEntry{}, err
	}

	temporary, err := os.CreateTemp(parent, ".goarchive-modernize-*")
	if err != nil {
		return provenanceEntry{}, fmt.Errorf("create temporary output: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close()

	tracker.SetDetailImmediate("converting: " + candidate.sourcePath)
	if err := candidate.converter.Convert(ctx, candidate.sourcePath, temporary); err != nil {
		return provenanceEntry{}, err
	}
	if err := temporary.Sync(); err != nil {
		return provenanceEntry{}, fmt.Errorf("sync converted output: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return provenanceEntry{}, fmt.Errorf("close converted output: %w", err)
	}
	tracker.SetDetailImmediate("validating: " + candidate.sourcePath)
	if err := candidate.converter.Validate(ctx, candidate.sourcePath, temporaryPath); err != nil {
		return provenanceEntry{}, err
	}

	tracker.SetDetailImmediate("rechecking source: " + candidate.sourcePath)
	verifiedInputChecksum, verifiedInputSize, err := checksumFile(ctx, candidate.sourcePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if inputChecksum != verifiedInputChecksum || inputSize != verifiedInputSize {
		return provenanceEntry{}, errors.New("source changed while it was being converted")
	}
	tracker.SetDetailImmediate("hashing output: " + candidate.targetRelative)
	outputChecksum, outputSize, err := checksumFile(ctx, temporaryPath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if err := os.Chmod(temporaryPath, candidate.info.Mode().Perm()); err != nil {
		return provenanceEntry{}, fmt.Errorf("set converted file mode: %w", err)
	}
	if err := os.Chtimes(temporaryPath, candidate.info.ModTime(), candidate.info.ModTime()); err != nil {
		return provenanceEntry{}, fmt.Errorf("set converted file time: %w", err)
	}
	tracker.SetDetailImmediate("publishing: " + candidate.targetRelative)
	if err := os.Link(temporaryPath, candidate.targetPath); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return provenanceEntry{}, fmt.Errorf("modernization target %q already exists", candidate.targetPath)
		}
		return provenanceEntry{}, fmt.Errorf("publish converted output: %w", err)
	}

	return provenanceEntry{
		SourcePath:   candidate.sourcePath,
		TargetPath:   candidate.targetRelative,
		SourceFormat: candidate.sourceFormat,
		TargetFormat: candidate.targetFormat,
		Converter: provenanceConverter{
			Name:       candidate.converter.Name(),
			Version:    candidate.converter.Version(),
			Parameters: candidate.converter.Parameters(),
		},
		Input:      provenanceFile{Size: inputSize, Checksums: map[string]string{"sha256": inputChecksum}},
		Output:     provenanceFile{Size: outputSize, Checksums: map[string]string{"sha256": outputChecksum}},
		Validation: []string{"decode-source", "decode-output", "dimensions", "rgba-pixels"},
	}, nil
}

func checksumFile(ctx context.Context, filePath string) (string, int64, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", 0, fmt.Errorf("open %q for checksum: %w", filePath, err)
	}
	defer file.Close()
	hash := sha256.New()
	written, err := io.Copy(hash, contextReader{ctx: ctx, reader: file})
	if err != nil {
		return "", 0, fmt.Errorf("checksum %q: %w", filePath, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), written, nil
}

func publishProvenance(ctx context.Context, target string, manifest provenanceManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode provenance: %w", err)
	}
	data = append(data, '\n')
	parent := filepath.Dir(target)
	temporary, err := os.CreateTemp(parent, ".goarchive-provenance-*")
	if err != nil {
		return fmt.Errorf("create temporary provenance: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close()
	if _, err := (contextWriter{ctx: ctx, writer: temporary}).Write(data); err != nil {
		return fmt.Errorf("write provenance: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync provenance: %w", err)
	}
	if err := temporary.Chmod(0o640); err != nil {
		return fmt.Errorf("set provenance mode: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close provenance: %w", err)
	}
	if err := os.Link(temporaryPath, target); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("provenance file %q already exists", target)
		}
		return fmt.Errorf("publish provenance: %w", err)
	}
	return nil
}

func pathContains(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative))
}

func pathsOverlap(left, right string) bool {
	return pathContains(left, right) || pathContains(right, left)
}

func sourcePaths(sources []runSource) []string {
	paths := make([]string, len(sources))
	for index, source := range sources {
		paths[index] = source.path
	}
	return paths
}

func valueOrUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}
