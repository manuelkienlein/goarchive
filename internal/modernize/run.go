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
	"GoArchive/internal/progress"
)

type runSource struct {
	path        string
	physical    string
	prefix      string
	isDirectory bool
}

type modernizationOperation struct {
	operation    string
	targetRoot   string
	sourcePath   string
	targetPath   string
	info         os.FileInfo
	sourceFormat string
	targetFormat string
	converter    converter
	stagePath    string
	entry        provenanceEntry
}

type replacement struct {
	source    string
	target    string
	backup    string
	published bool
}

type provenancePublisher func(context.Context, string, provenanceManifest) error

func (service *Service) Execute(ctx context.Context, request app.ModernizeRequest) (app.ModernizeResult, error) {
	result := app.ModernizeResult{}
	if service.now == nil {
		return result, errors.New("modernization clock is not configured")
	}
	if service.publisher == nil {
		return result, errors.New("modernization provenance publisher is not configured")
	}
	mode, err := normalizeMode(request.Mode)
	if err != nil {
		return result, err
	}
	if mode == ModeReplace && !request.Confirmed {
		return result, errors.New("replace mode removes original files after validation; confirm it with --yes")
	}
	if mode == ModeDirectory && strings.TrimSpace(request.TargetDir) == "" {
		return result, errors.New("--target is required in directory mode")
	}
	if mode != ModeDirectory && strings.TrimSpace(request.TargetDir) != "" {
		return result, fmt.Errorf("--target is only valid in directory mode")
	}
	if len(request.Paths) == 0 {
		return result, errors.New("at least one source path is required")
	}

	analysis, err := service.scan(ctx, request)
	if err != nil {
		return result, err
	}
	for _, item := range analysis.files {
		if item.converter != nil && !item.availability.Available {
			return result, fmt.Errorf(
				"%s -> %s cannot run: missing %s",
				item.detected.Format,
				item.policy.targetProfile,
				strings.Join(item.availability.Missing, ", "),
			)
		}
	}

	sources, err := normalizeRunSources(request.Paths, request.FollowSymlinks)
	if err != nil {
		return result, err
	}
	operations, targetRoot, err := service.buildOperations(request, mode, sources, analysis)
	if err != nil {
		return result, err
	}
	if len(operations) == 0 {
		result.Skipped = analysis.plan.ScannedFiles
		return result, nil
	}
	reportPath, err := service.resolveReportPath(request, mode, targetRoot, sources)
	if err != nil {
		return result, err
	}
	if err := preflightOutputs(mode, targetRoot, reportPath, operations); err != nil {
		return result, err
	}

	var totalBytes int64
	for _, operation := range operations {
		totalBytes += operation.info.Size()
	}
	tracker := progress.NewTracker(request.Progress, progress.PhaseConvert, "modernization staging", totalBytes)
	staged := make([]*modernizationOperation, 0, len(operations))
	defer func() {
		for _, operation := range staged {
			if operation.stagePath != "" {
				_ = os.Remove(operation.stagePath)
			}
		}
	}()
	for index := range operations {
		operation := &operations[index]
		entry, err := stageOperation(ctx, operation, tracker)
		if err != nil {
			return app.ModernizeResult{}, fmt.Errorf("%s %q: %w", operation.operation, operation.sourcePath, err)
		}
		operation.entry = entry
		staged = append(staged, operation)
		tracker.Add(operation.info.Size())
	}
	tracker.Done()
	if err := verifyStagedSources(ctx, operations); err != nil {
		return app.ModernizeResult{}, err
	}

	manifest := provenanceManifest{
		SchemaVersion: provenanceSchemaVersion,
		CreatedAt:     service.now().UTC(),
		Tool: provenanceTool{
			Name:    "goarchive",
			Version: valueOrUnknown(request.ToolVersion),
		},
		Profile: analysis.profile,
		Policy: provenancePolicy{
			Name:             analysis.plan.Policy.Name,
			CompressionLevel: analysis.plan.Policy.CompressionLevel,
			VideoCodec:       analysis.plan.Policy.VideoCodec,
			VideoContainer:   analysis.plan.Policy.VideoContainer,
			Rules:            cloneRules(analysis.plan.Policy.Rules),
			ExcludeFormats:   append([]string(nil), analysis.plan.Policy.ExcludeFormats...),
			PDFAICCProfile:   analysis.plan.Policy.PDFAICCProfile,
			StrictPDFA:       analysis.plan.Policy.StrictPDFA,
		},
		Mode:          mode,
		KeepOriginals: mode != ModeReplace,
		Sources:       sourcePaths(sources),
	}
	for _, operation := range operations {
		manifest.Entries = append(manifest.Entries, operation.entry)
		manifest.Statistics.InputBytes += operation.entry.Input.Size
		manifest.Statistics.OutputBytes += operation.entry.Output.Size
		if operation.operation == "convert" {
			manifest.Statistics.Converted++
		} else {
			manifest.Statistics.Copied++
		}
	}
	manifest.Statistics.Skipped = analysis.plan.ScannedFiles - manifest.Statistics.Converted - manifest.Statistics.Copied

	publishTracker := progress.NewTracker(request.Progress, progress.PhasePublish, "validated outputs", int64(len(operations)+1))
	if mode == ModeReplace {
		if err := commitReplacements(ctx, reportPath, manifest, operations, publishTracker, service.publisher); err != nil {
			return app.ModernizeResult{}, err
		}
	} else if err := commitCopies(ctx, reportPath, manifest, operations, publishTracker, service.publisher); err != nil {
		return app.ModernizeResult{}, err
	}
	publishTracker.Done()

	result.Converted = manifest.Statistics.Converted
	result.Copied = manifest.Statistics.Copied
	result.Skipped = manifest.Statistics.Skipped
	result.InputBytes = manifest.Statistics.InputBytes
	result.OutputBytes = manifest.Statistics.OutputBytes
	result.BytesDelta = result.OutputBytes - result.InputBytes
	result.ProvenancePath = reportPath
	return result, nil
}

func (service *Service) buildOperations(
	request app.ModernizeRequest,
	mode string,
	sources []runSource,
	analysis scanResult,
) ([]modernizationOperation, string, error) {
	var targetRoot string
	var err error
	if mode == ModeDirectory {
		targetRoot, err = resolveTargetRoot(request.TargetDir)
		if err != nil {
			return nil, "", err
		}
		for _, source := range sources {
			if pathsOverlap(source.physical, targetRoot) {
				return nil, "", fmt.Errorf("modernization target %q overlaps source %q", targetRoot, source.path)
			}
		}
		for _, directory := range analysis.walkedDirectories {
			if pathsOverlap(directory, targetRoot) {
				return nil, "", fmt.Errorf("modernization target %q overlaps traversed source directory %q", targetRoot, directory)
			}
		}
	}

	convertBySource := make(map[string]analyzedFile)
	for _, item := range analysis.files {
		if item.converter != nil && item.availability.Available {
			convertBySource[item.path] = item
		}
	}
	var selected []scannedFile
	if mode == ModeDirectory {
		selected = analysis.allFiles
	} else {
		for _, item := range analysis.files {
			if item.converter != nil && item.availability.Available {
				selected = append(selected, scannedFile{path: item.path, info: item.info, detected: item.detected})
			}
		}
	}

	suffix := strings.TrimSpace(request.Suffix)
	if suffix == "" {
		suffix = "_archive"
	}
	if strings.ContainsAny(suffix, `/\`) || suffix == "." || suffix == ".." {
		return nil, "", fmt.Errorf("modernization suffix %q must be a filename suffix without path separators", suffix)
	}

	destinations := make(map[string]string)
	operations := make([]modernizationOperation, 0, len(selected))
	for _, file := range selected {
		item, converts := convertBySource[file.path]
		targetFormat := ""
		sourceFormat := ""
		if converts {
			targetFormat = item.converter.TargetFormat()
			sourceFormat = item.detected.Format
		} else {
			sourceFormat = file.detected.Format
			targetFormat = file.detected.Format
		}

		var targetPath string
		switch mode {
		case ModeDirectory:
			logical, err := logicalSourcePath(file.path, sources)
			if err != nil {
				return nil, "", err
			}
			if converts {
				logical = replaceExtension(logical, targetFormat)
			}
			targetPath = filepath.Join(targetRoot, filepath.FromSlash(logical))
		case ModeSuffix:
			targetPath = suffixedPath(file.path, suffix, targetFormat)
		case ModeReplace:
			targetPath = replaceExtension(file.path, targetFormat)
		}
		targetPath = filepath.Clean(targetPath)
		collisionKey := filepath.Clean(targetPath)
		if previous, exists := destinations[collisionKey]; exists {
			return nil, "", fmt.Errorf("sources %q and %q both map to target %q", previous, file.path, targetPath)
		}
		destinations[collisionKey] = file.path
		operation := modernizationOperation{
			operation:    "copy",
			targetRoot:   targetRoot,
			sourcePath:   file.path,
			targetPath:   targetPath,
			info:         file.info,
			sourceFormat: sourceFormat,
			targetFormat: targetFormat,
		}
		if converts {
			operation.operation = "convert"
			operation.converter = item.converter
		}
		operations = append(operations, operation)
	}
	sort.Slice(operations, func(i, j int) bool { return operations[i].targetPath < operations[j].targetPath })
	return operations, targetRoot, nil
}

func (service *Service) resolveReportPath(request app.ModernizeRequest, mode, targetRoot string, sources []runSource) (string, error) {
	path := strings.TrimSpace(request.ReportPath)
	if path == "" {
		if mode == ModeDirectory {
			path = filepath.Join(targetRoot, provenanceFileName)
		} else {
			base := filepath.Dir(sources[0].path)
			if sources[0].isDirectory {
				base = sources[0].path
			}
			path = filepath.Join(base, "modernization-"+service.now().UTC().Format("20060102T150405Z")+".json")
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve provenance path %q: %w", path, err)
	}
	return filepath.Clean(absolute), nil
}

func preflightOutputs(mode, targetRoot, reportPath string, operations []modernizationOperation) error {
	if mode == ModeDirectory {
		if info, err := os.Lstat(targetRoot); err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return fmt.Errorf("modernization target %q is not a real directory", targetRoot)
			}
			entries, err := os.ReadDir(targetRoot)
			if err != nil {
				return fmt.Errorf("read modernization target %q: %w", targetRoot, err)
			}
			if len(entries) != 0 {
				return fmt.Errorf("modernization target %q must be empty", targetRoot)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect modernization target %q: %w", targetRoot, err)
		}
		if err := os.MkdirAll(targetRoot, 0o750); err != nil {
			return fmt.Errorf("create modernization target %q: %w", targetRoot, err)
		}
	}

	paths := make(map[string]string, len(operations))
	for _, operation := range operations {
		paths[operation.targetPath] = operation.sourcePath
		if mode == ModeReplace {
			info, err := os.Lstat(operation.sourcePath)
			if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
				return fmt.Errorf("replace source %q must be a regular non-symlink file", operation.sourcePath)
			}
		}
		if mode == ModeReplace && operation.targetPath == operation.sourcePath {
			continue
		}
		if _, err := os.Lstat(operation.targetPath); err == nil {
			return fmt.Errorf("modernization target %q already exists", operation.targetPath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect modernization target %q: %w", operation.targetPath, err)
		}
	}
	if source, collision := paths[reportPath]; collision {
		return fmt.Errorf("provenance path %q collides with output for %q", reportPath, source)
	}
	if _, err := os.Lstat(reportPath); err == nil {
		return fmt.Errorf("provenance file %q already exists", reportPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect provenance target %q: %w", reportPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(reportPath), 0o750); err != nil {
		return fmt.Errorf("create provenance directory: %w", err)
	}
	return nil
}

func stageOperation(ctx context.Context, operation *modernizationOperation, tracker *progress.Tracker) (provenanceEntry, error) {
	tracker.SetDetailImmediate("hashing source: " + operation.sourcePath)
	inputChecksum, inputSize, err := checksumFile(ctx, operation.sourcePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if inputSize != operation.info.Size() {
		return provenanceEntry{}, fmt.Errorf("source size changed from %d to %d bytes", operation.info.Size(), inputSize)
	}
	parent := filepath.Dir(operation.targetPath)
	if operation.targetRoot != "" {
		if err := rejectSymlinkComponents(operation.targetRoot, parent); err != nil {
			return provenanceEntry{}, err
		}
	}
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return provenanceEntry{}, fmt.Errorf("create output directory: %w", err)
	}
	if operation.targetRoot != "" {
		if err := rejectSymlinkComponents(operation.targetRoot, parent); err != nil {
			return provenanceEntry{}, err
		}
	}
	temporary, err := os.CreateTemp(parent, ".goarchive-modernize-*."+operation.targetFormat)
	if err != nil {
		return provenanceEntry{}, fmt.Errorf("create temporary output: %w", err)
	}
	operation.stagePath = temporary.Name()
	if err := temporary.Close(); err != nil {
		return provenanceEntry{}, fmt.Errorf("close temporary output: %w", err)
	}

	var selectedConverter provenanceConverter
	var validation []string
	if operation.operation == "copy" {
		tracker.SetDetailImmediate("copying unchanged: " + operation.sourcePath)
		if err := copyFile(ctx, operation.sourcePath, operation.stagePath); err != nil {
			return provenanceEntry{}, err
		}
		selectedConverter = provenanceConverter{Name: "identity-copy", Version: "1", Parameters: map[string]string{"lossy": "false"}}
		validation = []string{"sha256-source-output"}
	} else {
		tracker.SetDetailImmediate("converting: " + operation.sourcePath)
		if err := operation.converter.Convert(ctx, operation.sourcePath, operation.stagePath); err != nil {
			return provenanceEntry{}, err
		}
		tracker.SetDetailImmediate("validating: " + operation.sourcePath)
		if err := operation.converter.Validate(ctx, operation.sourcePath, operation.stagePath); err != nil {
			return provenanceEntry{}, err
		}
		selectedConverter = provenanceConverter{
			Name:       operation.converter.Name(),
			Version:    operation.converter.Version(),
			Parameters: operation.converter.Parameters(),
		}
		validation = operation.converter.ValidationSteps()
	}

	tracker.SetDetailImmediate("rechecking source: " + operation.sourcePath)
	verifiedChecksum, verifiedSize, err := checksumFile(ctx, operation.sourcePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if verifiedChecksum != inputChecksum || verifiedSize != inputSize {
		return provenanceEntry{}, errors.New("source changed while it was being modernized")
	}
	tracker.SetDetailImmediate("hashing output: " + operation.targetPath)
	outputChecksum, outputSize, err := checksumFile(ctx, operation.stagePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if operation.operation == "copy" && inputChecksum != outputChecksum {
		return provenanceEntry{}, errors.New("copy checksum differs from source")
	}
	if err := os.Chmod(operation.stagePath, operation.info.Mode().Perm()); err != nil {
		return provenanceEntry{}, fmt.Errorf("set output mode: %w", err)
	}
	if err := os.Chtimes(operation.stagePath, operation.info.ModTime(), operation.info.ModTime()); err != nil {
		return provenanceEntry{}, fmt.Errorf("set output time: %w", err)
	}
	if err := syncRegularFile(operation.stagePath); err != nil {
		return provenanceEntry{}, err
	}
	return provenanceEntry{
		Operation:    operation.operation,
		SourcePath:   operation.sourcePath,
		TargetPath:   operation.targetPath,
		SourceFormat: operation.sourceFormat,
		TargetFormat: operation.targetFormat,
		Converter:    selectedConverter,
		Input:        provenanceFile{Size: inputSize, Checksums: map[string]string{"sha256": inputChecksum}},
		Output:       provenanceFile{Size: outputSize, Checksums: map[string]string{"sha256": outputChecksum}},
		Validation:   validation,
	}, nil
}

func syncRegularFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open staged output: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync staged output: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close staged output: %w", err)
	}
	return nil
}

func copyFile(ctx context.Context, source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open source for copy: %w", err)
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("open staged copy: %w", err)
	}
	_, copyErr := io.Copy(output, contextReader{ctx: ctx, reader: input})
	closeErr := output.Close()
	if copyErr != nil {
		return fmt.Errorf("copy source: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged copy: %w", closeErr)
	}
	return nil
}

func verifyStagedSources(ctx context.Context, operations []modernizationOperation) error {
	for _, operation := range operations {
		checksum, size, err := checksumFile(ctx, operation.sourcePath)
		if err != nil {
			return fmt.Errorf("recheck source %q before publish: %w", operation.sourcePath, err)
		}
		if size != operation.entry.Input.Size || checksum != operation.entry.Input.Checksums["sha256"] {
			return fmt.Errorf("source %q changed after staging; no outputs were published", operation.sourcePath)
		}
	}
	return nil
}

func commitCopies(ctx context.Context, reportPath string, manifest provenanceManifest, operations []modernizationOperation, tracker *progress.Tracker, publisher provenancePublisher) error {
	var published []string
	rollback := func() {
		for index := len(published) - 1; index >= 0; index-- {
			_ = os.Remove(published[index])
		}
	}
	for index := range operations {
		operation := &operations[index]
		tracker.SetDetailImmediate("publishing: " + operation.targetPath)
		if operation.targetRoot != "" {
			if err := rejectSymlinkComponents(operation.targetRoot, filepath.Dir(operation.targetPath)); err != nil {
				rollback()
				return err
			}
		}
		if err := os.Link(operation.stagePath, operation.targetPath); err != nil {
			rollback()
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("modernization target %q already exists", operation.targetPath)
			}
			return fmt.Errorf("publish output %q: %w", operation.targetPath, err)
		}
		published = append(published, operation.targetPath)
		_ = os.Remove(operation.stagePath)
		operation.stagePath = ""
		tracker.Add(1)
	}
	tracker.SetDetailImmediate("publishing provenance: " + reportPath)
	if err := publisher(ctx, reportPath, manifest); err != nil {
		rollback()
		return err
	}
	tracker.Add(1)
	return nil
}

func commitReplacements(ctx context.Context, reportPath string, manifest provenanceManifest, operations []modernizationOperation, tracker *progress.Tracker, publisher provenancePublisher) error {
	completed := make([]replacement, 0, len(operations))
	rollback := func() error {
		var problems []string
		for index := len(completed) - 1; index >= 0; index-- {
			item := completed[index]
			if item.published {
				if err := os.Remove(item.target); err != nil && !os.IsNotExist(err) {
					problems = append(problems, fmt.Sprintf("remove %q: %v", item.target, err))
				}
			}
			if err := os.Rename(item.backup, item.source); err != nil {
				problems = append(problems, fmt.Sprintf("restore %q: %v", item.source, err))
			}
		}
		if len(problems) != 0 {
			return fmt.Errorf("rollback failed: %s", strings.Join(problems, "; "))
		}
		return nil
	}
	for index := range operations {
		operation := &operations[index]
		backup, err := os.CreateTemp(filepath.Dir(operation.sourcePath), ".goarchive-original-*")
		if err != nil {
			_ = rollback()
			return fmt.Errorf("reserve source backup: %w", err)
		}
		backupPath := backup.Name()
		if err := backup.Close(); err != nil {
			_ = os.Remove(backupPath)
			_ = rollback()
			return fmt.Errorf("close source backup: %w", err)
		}
		if err := os.Rename(operation.sourcePath, backupPath); err != nil {
			_ = os.Remove(backupPath)
			_ = rollback()
			return fmt.Errorf("back up source %q: %w", operation.sourcePath, err)
		}
		item := replacement{source: operation.sourcePath, target: operation.targetPath, backup: backupPath}
		completed = append(completed, item)
		tracker.SetDetailImmediate("replacing: " + operation.sourcePath)
		if err := os.Link(operation.stagePath, operation.targetPath); err != nil {
			rollbackErr := rollback()
			if rollbackErr != nil {
				return fmt.Errorf("publish replacement %q: %v; %w", operation.targetPath, err, rollbackErr)
			}
			return fmt.Errorf("publish replacement %q: %w", operation.targetPath, err)
		}
		completed[len(completed)-1].published = true
		_ = os.Remove(operation.stagePath)
		operation.stagePath = ""
		tracker.Add(1)
	}
	tracker.SetDetailImmediate("publishing provenance: " + reportPath)
	if err := publisher(ctx, reportPath, manifest); err != nil {
		if rollbackErr := rollback(); rollbackErr != nil {
			return fmt.Errorf("%v; %w", err, rollbackErr)
		}
		return err
	}
	tracker.Add(1)
	for _, item := range completed {
		if err := os.Remove(item.backup); err != nil {
			return fmt.Errorf("remove committed source backup %q: %w", item.backup, err)
		}
	}
	return nil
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
	temporary, err := os.CreateTemp(filepath.Dir(target), ".goarchive-provenance-*")
	if err != nil {
		return fmt.Errorf("create temporary provenance: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := (contextWriter{ctx: ctx, writer: temporary}).Write(data); err != nil {
		temporary.Close()
		return fmt.Errorf("write provenance: %w", err)
	}
	if err := temporary.Chmod(0o640); err != nil {
		temporary.Close()
		return fmt.Errorf("set provenance mode: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync provenance: %w", err)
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
	return filepath.Clean(base + "." + targetFormat)
}

func suffixedPath(filePath, suffix, targetFormat string) string {
	extension := filepath.Ext(filePath)
	base := strings.TrimSuffix(filePath, extension)
	return filepath.Clean(base + suffix + "." + targetFormat)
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
