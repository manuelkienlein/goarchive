package inspection

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/manuelkienlein/goarchive/internal/progress"
)

type fileVisitor func(string, os.FileInfo) error
type entrySkipper func(string, os.FileInfo) (bool, error)
type scanErrorHandler func(string, string, error) error

// WalkResult describes physical directories traversed by WalkFiles. It allows
// callers that write elsewhere to reject targets reached through a directory
// symlink as well as targets lexically nested below an input.
type WalkResult struct {
	PhysicalDirectories []string
}

// WalkFiles visits regular files below the supplied paths using the same
// overlap and symlink rules as the inspection service. When symlinks are
// followed, the callback receives the symlink path and the target's FileInfo.
func WalkFiles(ctx context.Context, paths []string, followSymlinks bool, visit func(string, os.FileInfo) error) (WalkResult, error) {
	return walkFiles(ctx, paths, followSymlinks, nil, visit)
}

// WalkFilesWithProgress is WalkFiles with backend-neutral traversal feedback.
// The total is intentionally unknown because determining it would require a
// second pass over the complete source tree.
func WalkFilesWithProgress(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	visit func(string, os.FileInfo) error,
) (WalkResult, error) {
	return walkFiles(ctx, paths, followSymlinks, reporter, visit)
}

// WalkFilesWithProgressFiltered is WalkFilesWithProgress with an entry-level
// filter. Returning true for a directory prunes its complete subtree.
func WalkFilesWithProgressFiltered(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	skip func(string, os.FileInfo) (bool, error),
	visit func(string, os.FileInfo) error,
) (WalkResult, error) {
	s, err := runScan(ctx, paths, followSymlinks, reporter, skip, nil, visit)
	if err != nil {
		return WalkResult{}, err
	}
	directories := make([]string, 0, len(s.seenDirs))
	for directory := range s.seenDirs {
		directories = append(directories, directory)
	}
	sort.Strings(directories)
	return WalkResult{PhysicalDirectories: directories}, nil
}

func walkFiles(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	visit func(string, os.FileInfo) error,
) (WalkResult, error) {
	s, err := runScan(ctx, paths, followSymlinks, reporter, nil, nil, visit)
	if err != nil {
		return WalkResult{}, err
	}
	directories := make([]string, 0, len(s.seenDirs))
	for directory := range s.seenDirs {
		directories = append(directories, directory)
	}
	sort.Strings(directories)
	return WalkResult{PhysicalDirectories: directories}, nil
}

type scanCounts struct {
	directories int64
	symlinks    int64
	other       int64
}

type scanner struct {
	ctx            context.Context
	followSymlinks bool
	seenPaths      map[string]struct{}
	seenDirs       map[string]struct{}
	counts         scanCounts
	skipEntry      entrySkipper
	visitFile      fileVisitor
	tracker        *progress.Tracker
	onError        scanErrorHandler
}

func scan(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	visitFile fileVisitor,
) (scanCounts, error) {
	return scanWithSkipper(ctx, paths, followSymlinks, reporter, nil, visitFile)
}

func scanWithSkipper(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	skipEntry entrySkipper,
	visitFile fileVisitor,
) (scanCounts, error) {
	s, err := runScan(ctx, paths, followSymlinks, reporter, skipEntry, nil, visitFile)
	if err != nil {
		return scanCounts{}, err
	}
	return s.counts, nil
}

func scanWithSkipperAndErrorHandler(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	skipEntry entrySkipper,
	onError scanErrorHandler,
	visitFile fileVisitor,
) (scanCounts, error) {
	s, err := runScan(ctx, paths, followSymlinks, reporter, skipEntry, onError, visitFile)
	if err != nil {
		return scanCounts{}, err
	}
	return s.counts, nil
}

func runScan(
	ctx context.Context,
	paths []string,
	followSymlinks bool,
	reporter progress.Reporter,
	skipEntry entrySkipper,
	onError scanErrorHandler,
	visitFile fileVisitor,
) (*scanner, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one path is required")
	}

	s := &scanner{
		ctx:            ctx,
		followSymlinks: followSymlinks,
		seenPaths:      make(map[string]struct{}),
		seenDirs:       make(map[string]struct{}),
		skipEntry:      skipEntry,
		onError:        onError,
		visitFile:      visitFile,
		tracker:        progress.NewTracker(reporter, progress.PhaseScan, "source tree", 0),
	}
	for _, input := range paths {
		absolute, err := filepath.Abs(input)
		if err != nil {
			if err := s.handleError(input, "resolve-path", "resolve path", err); err != nil {
				return nil, err
			}
			continue
		}
		if err := s.visit(filepath.Clean(absolute)); err != nil {
			return nil, err
		}
	}
	s.tracker.Done()
	return s, nil
}

func (s *scanner) visit(filePath string) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if _, exists := s.seenPaths[filePath]; exists {
		return nil
	}
	s.seenPaths[filePath] = struct{}{}
	s.tracker.SetDetail(filePath)

	info, err := os.Lstat(filePath)
	if err != nil {
		return s.handleError(filePath, "inspect", "inspect", err)
	}
	if s.skipEntry != nil {
		skip, err := s.skipEntry(filePath, info)
		if err != nil {
			return s.handleError(filePath, "filter", "filter", err)
		}
		if skip {
			return nil
		}
	}
	s.tracker.Add(1)
	if info.Mode()&os.ModeSymlink != 0 {
		return s.visitSymlink(filePath)
	}
	return s.visitInfo(filePath, info)
}

func (s *scanner) visitSymlink(filePath string) error {
	s.counts.symlinks++
	if !s.followSymlinks {
		return nil
	}

	info, err := os.Stat(filePath)
	if err != nil {
		return s.handleError(filePath, "follow-symlink", "follow symlink", err)
	}
	return s.visitInfo(filePath, info)
}

func (s *scanner) visitInfo(filePath string, info os.FileInfo) error {
	switch {
	case info.IsDir():
		return s.visitDirectory(filePath)
	case info.Mode().IsRegular():
		if err := s.visitFile(filePath, info); err != nil {
			return s.handleError(filePath, "inspect-file", "inspect file", err)
		}
		return nil
	default:
		s.counts.other++
		return nil
	}
}

func (s *scanner) visitDirectory(directory string) error {
	canonical, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return s.handleError(directory, "resolve-directory", "resolve directory", err)
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return s.handleError(directory, "resolve-directory", "resolve directory", err)
	}
	canonical = filepath.Clean(canonical)
	if _, exists := s.seenDirs[canonical]; exists {
		return nil
	}
	s.seenDirs[canonical] = struct{}{}
	s.counts.directories++

	entries, err := os.ReadDir(directory)
	if err != nil {
		return s.handleError(directory, "read-directory", "read directory", err)
	}
	for _, entry := range entries {
		if err := s.visit(filepath.Join(directory, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (s *scanner) handleError(filePath, operation, description string, err error) error {
	wrapped := fmt.Errorf("%s %q: %w", description, filePath, err)
	if s.onError == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return wrapped
	}
	return s.onError(filepath.Clean(filePath), operation, err)
}
