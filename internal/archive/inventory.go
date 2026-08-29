package archive

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/manuelkienlein/goarchive/internal/inspection"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

type inventory struct {
	sources    []manifest.Source
	entries    []manifest.Entry
	files      []sourceFile
	statistics manifest.Statistics
}

type sourceFile struct {
	localPath     string
	archivePath   string
	manifestIndex int
	size          int64
	modifiedAt    time.Time
	mode          fs.FileMode
}

type sourceRoot struct {
	localPath    string
	physicalPath string
	prefix       string
}

func inventorySources(ctx context.Context, inputs []string, repositoryRoot string, reporter progress.Reporter) (inventory, error) {
	roots, err := normalizeSources(inputs, repositoryRoot)
	if err != nil {
		return inventory{}, err
	}
	result := inventory{}
	tracker := progress.NewTracker(reporter, progress.PhaseInventory, "source files", 0)
	seenArchivePaths := make(map[string]struct{})

	for _, root := range roots {
		result.sources = append(result.sources, manifest.Source{Path: root.localPath, ArchivePrefix: root.prefix})
		err := filepath.WalkDir(root.localPath, func(filePath string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			tracker.Add(1)
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := os.Lstat(filePath)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(root.localPath, filePath)
			if err != nil {
				return err
			}
			archivePath := root.prefix
			if relative != "." {
				archivePath = path.Join(root.prefix, filepath.ToSlash(relative))
			}
			if _, exists := seenArchivePaths[archivePath]; exists {
				return fmt.Errorf("multiple sources produce archive path %q", archivePath)
			}
			seenArchivePaths[archivePath] = struct{}{}

			value := manifest.Entry{
				Path:       archivePath,
				Mode:       uint32(info.Mode().Perm()),
				ModifiedAt: info.ModTime().UTC(),
			}
			switch {
			case info.IsDir():
				value.Type = manifest.EntryTypeDirectory
				result.statistics.Directories++
			case info.Mode().IsRegular():
				value.Type = manifest.EntryTypeFile
				value.Size = info.Size()
				detected, err := inspection.DetectFormat(filePath)
				if err != nil {
					return err
				}
				value.Format = detected.Format
				value.MediaType = detected.MediaType
				result.statistics.Files++
				result.statistics.Bytes += info.Size()
				result.entries = append(result.entries, value)
				result.files = append(result.files, sourceFile{
					localPath:     filePath,
					archivePath:   archivePath,
					manifestIndex: len(result.entries) - 1,
					size:          info.Size(),
					modifiedAt:    info.ModTime(),
					mode:          info.Mode(),
				})
				return nil
			case info.Mode()&os.ModeSymlink != 0:
				linkTarget, err := os.Readlink(filePath)
				if err != nil {
					return err
				}
				value.Type = manifest.EntryTypeSymlink
				value.LinkTarget = linkTarget
				result.statistics.Symlinks++
			default:
				return fmt.Errorf("unsupported file type at %q", filePath)
			}
			result.entries = append(result.entries, value)
			return nil
		})
		if err != nil {
			return inventory{}, fmt.Errorf("inventory source %q: %w", root.localPath, err)
		}
	}
	tracker.Done()
	return result, nil
}

func normalizeSources(inputs []string, repositoryRoot string) ([]sourceRoot, error) {
	var repositoryPhysical string
	if repositoryRoot != "" {
		var err error
		repositoryPhysical, err = filepath.EvalSymlinks(repositoryRoot)
		if err != nil {
			return nil, fmt.Errorf("resolve repository root: %w", err)
		}
		repositoryPhysical, err = filepath.Abs(repositoryPhysical)
		if err != nil {
			return nil, err
		}
	}

	roots := make([]sourceRoot, 0, len(inputs))
	prefixes := make(map[string]string)
	for _, input := range inputs {
		absolute, err := filepath.Abs(input)
		if err != nil {
			return nil, fmt.Errorf("resolve source %q: %w", input, err)
		}
		absolute = filepath.Clean(absolute)
		if !utf8.ValidString(absolute) {
			return nil, fmt.Errorf("source %q is not valid UTF-8", input)
		}
		if _, err := os.Lstat(absolute); err != nil {
			return nil, fmt.Errorf("inspect source %q: %w", input, err)
		}
		physical, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return nil, fmt.Errorf("resolve source %q: %w", input, err)
		}
		physical, err = filepath.Abs(physical)
		if err != nil {
			return nil, err
		}
		if repositoryPhysical != "" && pathsOverlap(physical, repositoryPhysical) {
			return nil, fmt.Errorf("source %q overlaps repository root %q", input, repositoryRoot)
		}

		prefix := filepath.Base(absolute)
		if prefix == "." || prefix == string(filepath.Separator) || prefix == "" {
			return nil, fmt.Errorf("source %q has no safe archive prefix", input)
		}
		if previous, exists := prefixes[prefix]; exists {
			return nil, fmt.Errorf("sources %q and %q use the same archive prefix %q", previous, input, prefix)
		}
		prefixes[prefix] = input
		roots = append(roots, sourceRoot{localPath: absolute, physicalPath: filepath.Clean(physical), prefix: prefix})
	}

	for left := range roots {
		for right := left + 1; right < len(roots); right++ {
			if pathsOverlap(roots[left].physicalPath, roots[right].physicalPath) {
				return nil, fmt.Errorf("source %q overlaps source %q", roots[left].localPath, roots[right].localPath)
			}
		}
	}
	sort.Slice(roots, func(i, j int) bool {
		if roots[i].prefix == roots[j].prefix {
			return roots[i].localPath < roots[j].localPath
		}
		return roots[i].prefix < roots[j].prefix
	})
	return roots, nil
}

func pathsOverlap(left, right string) bool {
	return pathContains(left, right) || pathContains(right, left)
}

func pathContains(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative))
}

func groupFiles(files []sourceFile, partSize int64) [][]sourceFile {
	if len(files) == 0 {
		return nil
	}
	var groups [][]sourceFile
	var current []sourceFile
	var currentSize int64
	for _, file := range files {
		if len(current) > 0 && (file.size > partSize || currentSize > partSize-file.size) {
			groups = append(groups, current)
			current = nil
			currentSize = 0
		}
		current = append(current, file)
		currentSize += file.size
	}
	if len(current) > 0 {
		groups = append(groups, current)
	}
	return groups
}
