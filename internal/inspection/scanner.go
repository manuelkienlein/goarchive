package inspection

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type fileVisitor func(string, os.FileInfo) error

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
	visitFile      fileVisitor
}

func scan(ctx context.Context, paths []string, followSymlinks bool, visitFile fileVisitor) (scanCounts, error) {
	if len(paths) == 0 {
		return scanCounts{}, fmt.Errorf("at least one path is required")
	}

	s := scanner{
		ctx:            ctx,
		followSymlinks: followSymlinks,
		seenPaths:      make(map[string]struct{}),
		seenDirs:       make(map[string]struct{}),
		visitFile:      visitFile,
	}
	for _, input := range paths {
		absolute, err := filepath.Abs(input)
		if err != nil {
			return scanCounts{}, fmt.Errorf("resolve path %q: %w", input, err)
		}
		if err := s.visit(filepath.Clean(absolute)); err != nil {
			return scanCounts{}, err
		}
	}
	return s.counts, nil
}

func (s *scanner) visit(filePath string) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if _, exists := s.seenPaths[filePath]; exists {
		return nil
	}
	s.seenPaths[filePath] = struct{}{}

	info, err := os.Lstat(filePath)
	if err != nil {
		return fmt.Errorf("inspect %q: %w", filePath, err)
	}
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
		return fmt.Errorf("follow symlink %q: %w", filePath, err)
	}
	return s.visitInfo(filePath, info)
}

func (s *scanner) visitInfo(filePath string, info os.FileInfo) error {
	switch {
	case info.IsDir():
		return s.visitDirectory(filePath)
	case info.Mode().IsRegular():
		if err := s.visitFile(filePath, info); err != nil {
			return fmt.Errorf("inspect file %q: %w", filePath, err)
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
		return fmt.Errorf("resolve directory %q: %w", directory, err)
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return fmt.Errorf("resolve directory %q: %w", directory, err)
	}
	canonical = filepath.Clean(canonical)
	if _, exists := s.seenDirs[canonical]; exists {
		return nil
	}
	s.seenDirs[canonical] = struct{}{}
	s.counts.directories++

	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read directory %q: %w", directory, err)
	}
	for _, entry := range entries {
		if err := s.visit(filepath.Join(directory, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}
