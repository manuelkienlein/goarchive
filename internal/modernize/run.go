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
	"sync"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

type runSource struct {
	path        string
	physical    string
	prefix      string
	isDirectory bool
}

type modernizationOperation struct {
	operation           string
	targetRoot          string
	sourcePath          string
	targetPath          string
	fallbackTargetPath  string
	info                os.FileInfo
	sourceFormat        string
	targetFormat        string
	converter           converter
	stagePath           string
	stageTarget         string
	fallbackStageTarget string
	stageRoot           string
	entry               provenanceEntry
	skipped             bool
}

type directoryTransaction struct {
	stageRoot     string
	targetRoot    string
	targetExisted bool
	targetMode    fs.FileMode
	published     bool
}

type weightedProgress struct {
	mu              sync.Mutex
	reporter        progress.Reporter
	phase           progress.Phase
	object          string
	totals          []int64
	current         []int64
	tracker         *progress.Tracker
	aggregate       *progress.Tracker
	aggregateWeight float64
	enabled         bool
}

type fileProgress struct {
	reporter  progress.Reporter
	object    string
	lastStage string
	last      time.Time
}

type replacement struct {
	source    string
	target    string
	backup    string
	published bool
}

type provenancePublisher func(context.Context, string, provenanceManifest) error

func (service *Service) Execute(ctx context.Context, request app.ModernizeRequest) (result app.ModernizeResult, err error) {
	startedAt := time.Now()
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
	jobs, err := normalizeModernizeJobs(request.Jobs)
	if err != nil {
		return result, err
	}
	if mode == ModeDirectory {
		targetRoot, err := resolveTargetRoot(request.TargetDir)
		if err != nil {
			return result, err
		}
		if err := inspectDirectoryTarget(targetRoot); err != nil {
			return result, err
		}
	}

	scanStartedAt := time.Now()
	analysis, err := service.scan(ctx, request)
	if err != nil {
		return result, err
	}
	result.Timings.Scan = time.Since(scanStartedAt)
	result.IgnoredMetadata = analysis.plan.IgnoredMetadata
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
	var directory *directoryTransaction
	if mode == ModeDirectory {
		directory, err = prepareDirectoryTransaction(targetRoot, operations)
		if err != nil {
			return result, err
		}
		defer func() {
			if cleanupErr := directory.cleanup(); cleanupErr != nil {
				result = app.ModernizeResult{}
				err = errors.Join(err, fmt.Errorf("clean directory modernization staging: %w", cleanupErr))
			}
		}()
	}
	reportExecutionPlan(
		request.Progress,
		mode,
		jobs,
		operations,
		analysis.plan.Policy.StrictOSMetadata,
		analysis.plan.IgnoredMetadata,
	)

	stageStartedAt := time.Now()
	var stagingProgress *progress.Tracker
	stagingBytes := modernizationInputBytes(operations)
	if request.Progress != nil {
		stagingProgress = progress.NewTracker(request.Progress, progress.PhaseModernize, "all files", stagingBytes)
		stagingProgress.SetDetailImmediate(fmt.Sprintf("%d active jobs", min(jobs, len(operations))))
	}
	convertProgress := newWeightedProgress(nil, progress.PhaseConvert, "modernization staging", operations, stagingProgress)
	validateProgress := newWeightedProgress(nil, progress.PhaseValidate, "converted outputs", operations, stagingProgress)
	defer func() {
		if directory != nil {
			return
		}
		for index := range operations {
			operation := &operations[index]
			if operation.stagePath != "" {
				_ = os.Remove(operation.stagePath)
			}
		}
	}()
	if err := stageOperations(ctx, operations, jobs, convertProgress, validateProgress, request.Progress); err != nil {
		return app.ModernizeResult{}, err
	}
	operations = publishedOperations(operations)
	convertProgress.Done()
	validateProgress.Done()
	if stagingProgress != nil {
		stagingProgress.Set(stagingBytes)
		stagingProgress.Done()
	}
	result.Timings.Stage = time.Since(stageStartedAt)
	verifyStartedAt := time.Now()
	if err := verifyStagedSources(ctx, operations, request.Progress); err != nil {
		return app.ModernizeResult{}, err
	}
	result.Timings.Verify = time.Since(verifyStartedAt)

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

	publishStartedAt := time.Now()
	publishTotal := int64(len(operations) + 1)
	if mode == ModeDirectory {
		publishTotal = 2
	}
	publishTracker := progress.NewTracker(request.Progress, progress.PhasePublish, "validated outputs", publishTotal)
	if mode == ModeReplace {
		if err := commitReplacements(ctx, reportPath, manifest, operations, publishTracker, service.publisher); err != nil {
			return app.ModernizeResult{}, err
		}
	} else if mode == ModeDirectory {
		if err := commitDirectory(ctx, reportPath, manifest, directory, publishTracker, service.publisher); err != nil {
			return app.ModernizeResult{}, err
		}
		directory.published = true
	} else if err := commitCopies(ctx, reportPath, manifest, operations, publishTracker, service.publisher); err != nil {
		return app.ModernizeResult{}, err
	}
	publishTracker.Done()
	result.Timings.Publish = time.Since(publishStartedAt)

	result.Converted = manifest.Statistics.Converted
	result.Copied = manifest.Statistics.Copied
	result.Skipped = manifest.Statistics.Skipped
	result.InputBytes = manifest.Statistics.InputBytes
	result.OutputBytes = manifest.Statistics.OutputBytes
	result.BytesDelta = result.OutputBytes - result.InputBytes
	result.ProvenancePath = reportPath
	result.Timings.Total = time.Since(startedAt)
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
		var fallbackTargetPath string
		switch mode {
		case ModeDirectory:
			logical, err := logicalSourcePath(file.path, sources)
			if err != nil {
				return nil, "", err
			}
			fallbackTargetPath = filepath.Join(targetRoot, filepath.FromSlash(logical))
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
		if !converts {
			fallbackTargetPath = ""
		} else if fallbackTargetPath != "" {
			fallbackTargetPath = filepath.Clean(fallbackTargetPath)
			fallbackKey := filepath.Clean(fallbackTargetPath)
			if fallbackKey != collisionKey {
				if previous, exists := destinations[fallbackKey]; exists {
					return nil, "", fmt.Errorf("sources %q and %q may both map to target %q", previous, file.path, fallbackTargetPath)
				}
				destinations[fallbackKey] = file.path
			}
		}
		operation := modernizationOperation{
			operation:          "copy",
			targetRoot:         targetRoot,
			sourcePath:         file.path,
			targetPath:         targetPath,
			fallbackTargetPath: fallbackTargetPath,
			info:               file.info,
			sourceFormat:       sourceFormat,
			targetFormat:       targetFormat,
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
		if err := inspectDirectoryTarget(targetRoot); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(targetRoot), 0o750); err != nil {
			return fmt.Errorf("create modernization target parent %q: %w", filepath.Dir(targetRoot), err)
		}
	}

	paths := make(map[string]string, len(operations))
	for _, operation := range operations {
		paths[operation.targetPath] = operation.sourcePath
		if operation.fallbackTargetPath != "" {
			paths[operation.fallbackTargetPath] = operation.sourcePath
		}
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
	reportInsideDirectoryTarget := mode == ModeDirectory && pathContains(targetRoot, reportPath)
	if !reportInsideDirectoryTarget {
		if err := os.MkdirAll(filepath.Dir(reportPath), 0o750); err != nil {
			return fmt.Errorf("create provenance directory: %w", err)
		}
	}
	return nil
}

func inspectDirectoryTarget(targetRoot string) error {
	info, err := os.Lstat(targetRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect modernization target %q: %w", targetRoot, err)
	}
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
	return nil
}

func prepareDirectoryTransaction(targetRoot string, operations []modernizationOperation) (*directoryTransaction, error) {
	transaction := &directoryTransaction{targetRoot: targetRoot, targetMode: 0o750}
	if info, err := os.Lstat(targetRoot); err == nil {
		transaction.targetExisted = true
		transaction.targetMode = info.Mode().Perm()
		entries, readErr := os.ReadDir(targetRoot)
		if readErr != nil {
			return nil, fmt.Errorf("read modernization target %q before staging: %w", targetRoot, readErr)
		}
		if len(entries) != 0 {
			return nil, fmt.Errorf("modernization target %q changed after preflight and must be empty", targetRoot)
		}
		if err := os.Remove(targetRoot); err != nil {
			return nil, fmt.Errorf("reserve empty modernization target %q: %w", targetRoot, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect modernization target %q before staging: %w", targetRoot, err)
	}
	prefix := ".goarchive-modernize-" + filepath.Base(targetRoot) + "-"
	stageRoot, err := os.MkdirTemp(filepath.Dir(targetRoot), prefix)
	if err != nil {
		if transaction.targetExisted {
			if restoreErr := os.Mkdir(targetRoot, transaction.targetMode); restoreErr != nil {
				return nil, errors.Join(
					fmt.Errorf("create directory modernization staging area: %w", err),
					fmt.Errorf("restore empty modernization target %q: %w", targetRoot, restoreErr),
				)
			}
		}
		return nil, fmt.Errorf("create directory modernization staging area: %w", err)
	}
	transaction.stageRoot = stageRoot
	if err := os.Chmod(stageRoot, transaction.targetMode); err != nil {
		return nil, errors.Join(fmt.Errorf("set modernization staging mode: %w", err), transaction.cleanup())
	}
	for index := range operations {
		operation := &operations[index]
		relative, err := filepath.Rel(targetRoot, operation.targetPath)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			return nil, errors.Join(
				fmt.Errorf("modernization target %q escapes root %q", operation.targetPath, targetRoot),
				transaction.cleanup(),
			)
		}
		operation.stageRoot = stageRoot
		operation.stageTarget = filepath.Join(stageRoot, relative)
		if operation.fallbackTargetPath != "" {
			fallbackRelative, fallbackErr := filepath.Rel(targetRoot, operation.fallbackTargetPath)
			if fallbackErr != nil || fallbackRelative == ".." || strings.HasPrefix(fallbackRelative, ".."+string(filepath.Separator)) || filepath.IsAbs(fallbackRelative) {
				return nil, errors.Join(
					fmt.Errorf("modernization fallback target %q escapes root %q", operation.fallbackTargetPath, targetRoot),
					transaction.cleanup(),
				)
			}
			operation.fallbackStageTarget = filepath.Join(stageRoot, fallbackRelative)
		}
	}
	return transaction, nil
}

func (transaction *directoryTransaction) cleanup() error {
	if transaction == nil || transaction.published {
		return nil
	}
	var cleanupErrors []error
	if transaction.stageRoot != "" {
		if err := os.RemoveAll(transaction.stageRoot); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove staging tree %q: %w", transaction.stageRoot, err))
		}
	}
	if transaction.targetExisted {
		if _, err := os.Lstat(transaction.targetRoot); errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(transaction.targetRoot, transaction.targetMode); err != nil {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("restore empty target %q: %w", transaction.targetRoot, err))
			}
		} else if err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("inspect target %q during cleanup: %w", transaction.targetRoot, err))
		}
	}
	return errors.Join(cleanupErrors...)
}

func normalizeModernizeJobs(value int) (int, error) {
	if value == 0 {
		return 1, nil
	}
	if value < 1 || value > 64 {
		return 0, fmt.Errorf("modernization jobs must be between 1 and 64")
	}
	return value, nil
}

func reportExecutionPlan(
	reporter progress.Reporter,
	mode string,
	jobs int,
	operations []modernizationOperation,
	strictOSMetadata bool,
	ignoredMetadata int64,
) {
	if reporter == nil {
		return
	}
	var converted, copied int
	for _, operation := range operations {
		if operation.operation == "convert" {
			converted++
		} else {
			copied++
		}
	}
	workers := min(jobs, len(operations))
	publish := mode + " publish"
	if mode == ModeDirectory {
		publish = "atomic directory publish"
	}
	detail := fmt.Sprintf("%d convert, %d copy, %d jobs, %s", converted, copied, workers, publish)
	if strictOSMetadata {
		detail += ", OS metadata included"
	} else if ignoredMetadata > 0 {
		detail += fmt.Sprintf(", %d metadata ignored", ignoredMetadata)
	}
	reporter.Report(progress.Event{
		Phase: progress.PhasePrepare, Object: "execution plan", Detail: detail,
		Current: int64(len(operations)), Total: int64(len(operations)), Done: true,
	})
}

func modernizationInputBytes(operations []modernizationOperation) int64 {
	var total int64
	for _, operation := range operations {
		total += operation.info.Size()
	}
	return total
}

func newWeightedProgress(
	reporter progress.Reporter,
	phase progress.Phase,
	object string,
	operations []modernizationOperation,
	aggregates ...*progress.Tracker,
) *weightedProgress {
	value := &weightedProgress{
		reporter:        reporter,
		phase:           phase,
		object:          object,
		totals:          make([]int64, len(operations)),
		current:         make([]int64, len(operations)),
		aggregateWeight: 0.5,
		enabled:         reporter != nil,
	}
	if len(aggregates) > 0 && aggregates[0] != nil {
		value.aggregate = aggregates[0]
		value.enabled = true
	}
	for index := range operations {
		value.totals[index] = operations[index].info.Size()
	}
	return value
}

func (value *weightedProgress) ensureTrackerLocked() *progress.Tracker {
	if value.tracker == nil {
		var total int64
		for _, size := range value.totals {
			total += size
		}
		value.tracker = progress.NewTracker(value.reporter, value.phase, value.object, total)
	}
	return value.tracker
}

func (value *weightedProgress) Enabled() bool {
	return value != nil && value.enabled
}

func (value *weightedProgress) SetDetail(detail string) {
	value.mu.Lock()
	tracker := value.ensureTrackerLocked()
	value.mu.Unlock()
	tracker.SetDetailImmediate(detail)
}

func (value *weightedProgress) SetFraction(index int, fraction float64) {
	if fraction < 0 {
		return
	}
	if fraction > 1 {
		fraction = 1
	}
	value.mu.Lock()
	tracker := value.ensureTrackerLocked()
	target := int64(float64(value.totals[index]) * fraction)
	delta := target - value.current[index]
	if delta > 0 {
		value.current[index] = target
	}
	value.mu.Unlock()
	tracker.Add(delta)
	if value.aggregate != nil && delta > 0 {
		value.aggregate.Add(int64(float64(delta) * value.aggregateWeight))
	}
}

func (value *weightedProgress) Complete(index int) {
	value.SetFraction(index, 1)
}

func (value *weightedProgress) Done() {
	value.mu.Lock()
	tracker := value.ensureTrackerLocked()
	value.mu.Unlock()
	tracker.Done()
}

func stageOperations(
	ctx context.Context,
	operations []modernizationOperation,
	jobs int,
	convertProgress *weightedProgress,
	validateProgress *weightedProgress,
	reporter progress.Reporter,
) error {
	workerContext, cancel := context.WithCancel(ctx)
	defer cancel()
	if jobs > len(operations) {
		jobs = len(operations)
	}
	indexes := make(chan int)
	var workers sync.WaitGroup
	var firstError error
	var firstErrorOnce sync.Once
	for worker := 0; worker < jobs; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			fileProgress := &fileProgress{reporter: reporter, object: fmt.Sprintf("%d/%d", worker+1, jobs)}
			for index := range indexes {
				if workerContext.Err() != nil {
					return
				}
				operation := &operations[index]
				fileProgress.SetStage(operation, "Hashing source")
				entry, err := stageOperation(workerContext, operation, index, convertProgress, validateProgress, fileProgress)
				if err != nil {
					firstErrorOnce.Do(func() {
						firstError = fmt.Errorf("%s %q: %w", operation.operation, operation.sourcePath, err)
						cancel()
					})
					return
				}
				operation.entry = entry
				fileProgress.Done(operation)
			}
		}(worker)
	}
sendLoop:
	for index := range operations {
		select {
		case indexes <- index:
		case <-workerContext.Done():
			break sendLoop
		}
	}
	close(indexes)
	workers.Wait()
	if firstError != nil {
		return firstError
	}
	return ctx.Err()
}

func publishedOperations(operations []modernizationOperation) []modernizationOperation {
	published := operations[:0]
	for _, operation := range operations {
		if !operation.skipped {
			published = append(published, operation)
		}
	}
	return published
}

func stageOperation(
	ctx context.Context,
	operation *modernizationOperation,
	index int,
	convertProgress *weightedProgress,
	validateProgress *weightedProgress,
	fileProgress *fileProgress,
) (provenanceEntry, error) {
	convertProgress.SetDetail("hashing source: " + operation.sourcePath)
	inputChecksum, inputSize, err := checksumFile(ctx, operation.sourcePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if inputSize != operation.info.Size() {
		return provenanceEntry{}, fmt.Errorf("source size changed from %d to %d bytes", operation.info.Size(), inputSize)
	}
	stageTarget := operation.targetPath
	securityRoot := operation.targetRoot
	if operation.stageTarget != "" {
		stageTarget = operation.stageTarget
		securityRoot = operation.stageRoot
	}
	parent := filepath.Dir(stageTarget)
	if securityRoot != "" {
		if err := rejectSymlinkComponents(securityRoot, parent); err != nil {
			return provenanceEntry{}, err
		}
	}
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return provenanceEntry{}, fmt.Errorf("create output directory: %w", err)
	}
	if securityRoot != "" {
		if err := rejectSymlinkComponents(securityRoot, parent); err != nil {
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
		convertProgress.SetDetail("copying unchanged: " + operation.sourcePath)
		fileProgress.SetFraction(operation, "Copying", 0)
		var report converterProgressFunc
		if convertProgress.Enabled() {
			report = func(fraction float64) {
				convertProgress.SetFraction(index, fraction)
				fileProgress.SetFraction(operation, "Copying", fraction)
			}
		}
		if err := copyFileWithProgress(ctx, operation.sourcePath, operation.stagePath, operation.info.Size(), report); err != nil {
			return provenanceEntry{}, err
		}
		selectedConverter = provenanceConverter{Name: "identity-copy", Version: "1", Parameters: map[string]string{"lossy": "false"}}
		validation = []string{"sha256-source-output"}
	} else {
		convertProgress.SetDetail("converting: " + operation.sourcePath)
		fileProgress.SetFraction(operation, "Converting", 0)
		if selected, ok := operation.converter.(progressAwareConverter); ok && convertProgress.Enabled() {
			err = selected.ConvertWithProgress(ctx, operation.sourcePath, operation.stagePath, func(fraction float64) {
				convertProgress.SetFraction(index, fraction)
				fileProgress.SetFraction(operation, "Converting", fraction)
			})
		} else {
			err = operation.converter.Convert(ctx, operation.sourcePath, operation.stagePath)
		}
		if err != nil {
			return provenanceEntry{}, err
		}
		convertProgress.Complete(index)
		validateProgress.SetDetail("validating: " + operation.targetPath)
		fileProgress.SetFraction(operation, "Validating output", 0)
		if selected, ok := operation.converter.(progressAwareConverter); ok && validateProgress.Enabled() {
			err = selected.ValidateWithProgress(ctx, operation.sourcePath, operation.stagePath, func(fraction float64) {
				validateProgress.SetFraction(index, fraction)
				fileProgress.SetFraction(operation, "Validating output", fraction)
			})
		} else {
			err = operation.converter.Validate(ctx, operation.sourcePath, operation.stagePath)
		}
		if err != nil {
			var noSavings *outputNotSmallerError
			if !errors.As(err, &noSavings) {
				return provenanceEntry{}, err
			}
			if operation.fallbackTargetPath == "" {
				if removeErr := os.Remove(operation.stagePath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
					return provenanceEntry{}, fmt.Errorf("discard output without size savings: %w", removeErr)
				}
				operation.stagePath = ""
				operation.skipped = true
				validateProgress.Complete(index)
				fileProgress.SetStage(operation, "Skipped (no size reduction)")
				return provenanceEntry{}, nil
			}

			fileProgress.SetFraction(operation, "Keeping original (no size reduction)", 0)
			if copyErr := copyFileWithProgress(ctx, operation.sourcePath, operation.stagePath, operation.info.Size(), func(fraction float64) {
				fileProgress.SetFraction(operation, "Keeping original (no size reduction)", fraction)
			}); copyErr != nil {
				return provenanceEntry{}, fmt.Errorf("keep original after conversion had no size savings: %w", copyErr)
			}
			operation.operation = "copy"
			operation.targetPath = operation.fallbackTargetPath
			operation.targetFormat = operation.sourceFormat
			operation.stageTarget = operation.fallbackStageTarget
			selectedConverter = provenanceConverter{
				Name:    "identity-copy",
				Version: "1",
				Parameters: map[string]string{
					"lossy":                   "false",
					"reason":                  "converted-output-not-smaller",
					"attempted_converter":     operation.converter.Name(),
					"attempted_target_format": noSavings.targetFormat,
					"attempted_output_size":   fmt.Sprint(noSavings.outputSize),
				},
			}
			validation = []string{"converted-output-not-smaller", "sha256-source-output"}
		} else {
			selectedConverter = provenanceConverter{
				Name:       operation.converter.Name(),
				Version:    operation.converter.Version(),
				Parameters: operation.converter.Parameters(),
			}
			validation = operation.converter.ValidationSteps()
		}
	}
	convertProgress.Complete(index)

	validateProgress.SetDetail("rechecking source: " + operation.sourcePath)
	fileProgress.SetStage(operation, "Rechecking source")
	verifiedChecksum, verifiedSize, err := checksumFile(ctx, operation.sourcePath)
	if err != nil {
		return provenanceEntry{}, err
	}
	if verifiedChecksum != inputChecksum || verifiedSize != inputSize {
		return provenanceEntry{}, errors.New("source changed while it was being modernized")
	}
	validateProgress.SetDetail("hashing output: " + operation.targetPath)
	fileProgress.SetStage(operation, "Hashing output")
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
	fileProgress.SetStage(operation, "Syncing output")
	if err := syncRegularFile(operation.stagePath); err != nil {
		return provenanceEntry{}, err
	}
	if operation.stageTarget != "" {
		if err := os.Rename(operation.stagePath, operation.stageTarget); err != nil {
			return provenanceEntry{}, fmt.Errorf("finalize staged output %q: %w", operation.targetPath, err)
		}
		operation.stagePath = operation.stageTarget
	}
	validateProgress.Complete(index)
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

func (value *fileProgress) SetStage(operation *modernizationOperation, stage string) {
	value.report(operation, stage, 0, 0, false, true)
}

func (value *fileProgress) SetFraction(operation *modernizationOperation, stage string, fraction float64) {
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	total := operation.info.Size()
	value.report(operation, stage, int64(float64(total)*fraction), total, false, stage != value.lastStage)
}

func (value *fileProgress) Done(operation *modernizationOperation) {
	total := operation.info.Size()
	stage := "Completed"
	if operation.skipped {
		stage = "Skipped (no size reduction)"
	}
	value.report(operation, stage, total, total, true, true)
}

func (value *fileProgress) report(
	operation *modernizationOperation,
	stage string,
	current, total int64,
	done, force bool,
) {
	if value == nil || value.reporter == nil {
		return
	}
	now := time.Now()
	if !force && !value.last.IsZero() && now.Sub(value.last) < 100*time.Millisecond {
		return
	}
	value.last = now
	value.lastStage = stage
	value.reporter.Report(progress.Event{
		Phase:   progress.PhaseModernizeFile,
		Object:  value.object,
		Detail:  stage + ": " + operation.sourcePath,
		Current: current,
		Total:   total,
		Done:    done,
	})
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
	return copyFileWithProgress(ctx, source, destination, 0, nil)
}

func copyFileWithProgress(ctx context.Context, source, destination string, total int64, report converterProgressFunc) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open source for copy: %w", err)
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("open staged copy: %w", err)
	}
	reader := io.Reader(contextReader{ctx: ctx, reader: input})
	if report != nil && total > 0 {
		reader = &fractionReader{source: reader, total: total, report: report}
	}
	_, copyErr := io.Copy(output, reader)
	closeErr := output.Close()
	if copyErr != nil {
		return fmt.Errorf("copy source: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged copy: %w", closeErr)
	}
	if report != nil {
		report(1)
	}
	return nil
}

type fractionReader struct {
	source  io.Reader
	total   int64
	current int64
	report  converterProgressFunc
}

func (reader *fractionReader) Read(buffer []byte) (int, error) {
	read, err := reader.source.Read(buffer)
	if read > 0 {
		reader.current += int64(read)
		reader.report(float64(reader.current) / float64(reader.total))
	}
	return read, err
}

func verifyStagedSources(ctx context.Context, operations []modernizationOperation, reporter progress.Reporter) error {
	var totalBytes int64
	for _, operation := range operations {
		totalBytes += operation.entry.Input.Size
	}
	tracker := progress.NewTracker(reporter, progress.PhaseVerify, "source integrity before publish", totalBytes)
	for _, operation := range operations {
		tracker.SetDetailImmediate(operation.sourcePath)
		checksum, size, err := checksumFileTracked(ctx, operation.sourcePath, tracker)
		if err != nil {
			return fmt.Errorf("recheck source %q before publish: %w", operation.sourcePath, err)
		}
		if size != operation.entry.Input.Size || checksum != operation.entry.Input.Checksums["sha256"] {
			return fmt.Errorf("source %q changed after staging; no outputs were published", operation.sourcePath)
		}
	}
	tracker.Done()
	return nil
}

func commitDirectory(
	ctx context.Context,
	reportPath string,
	manifest provenanceManifest,
	transaction *directoryTransaction,
	tracker *progress.Tracker,
	publisher provenancePublisher,
) error {
	if transaction == nil {
		return errors.New("directory modernization transaction is not configured")
	}
	reportInsideTarget := pathContains(transaction.targetRoot, reportPath)
	if reportInsideTarget {
		relative, err := filepath.Rel(transaction.targetRoot, reportPath)
		if err != nil {
			return fmt.Errorf("resolve staged provenance path: %w", err)
		}
		stagedReport := filepath.Join(transaction.stageRoot, relative)
		if err := os.MkdirAll(filepath.Dir(stagedReport), 0o750); err != nil {
			return fmt.Errorf("create staged provenance directory: %w", err)
		}
		tracker.SetDetailImmediate("writing provenance: " + reportPath)
		if err := publisher(ctx, stagedReport, manifest); err != nil {
			return err
		}
		tracker.Add(1)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := os.Lstat(transaction.targetRoot); err == nil {
		return fmt.Errorf("modernization target %q was created while staging; validated outputs were not published", transaction.targetRoot)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect modernization target before publish: %w", err)
	}
	tracker.SetDetailImmediate("publishing output tree: " + transaction.targetRoot)
	if err := os.Rename(transaction.stageRoot, transaction.targetRoot); err != nil {
		return fmt.Errorf("publish modernization target %q: %w", transaction.targetRoot, err)
	}
	tracker.Add(1)
	if reportInsideTarget {
		return nil
	}
	tracker.SetDetailImmediate("writing provenance: " + reportPath)
	if err := publisher(ctx, reportPath, manifest); err != nil {
		if rollbackErr := os.Rename(transaction.targetRoot, transaction.stageRoot); rollbackErr != nil {
			return fmt.Errorf("publish provenance: %v; rollback output tree: %w", err, rollbackErr)
		}
		return err
	}
	tracker.Add(1)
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
	return checksumFileTracked(ctx, filePath, nil)
}

func checksumFileTracked(ctx context.Context, filePath string, tracker *progress.Tracker) (string, int64, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", 0, fmt.Errorf("open %q for checksum: %w", filePath, err)
	}
	defer file.Close()
	hash := sha256.New()
	reader := io.Reader(contextReader{ctx: ctx, reader: file})
	if tracker != nil {
		reader = progress.Reader{Source: reader, Tracker: tracker}
	}
	written, err := io.Copy(hash, reader)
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
