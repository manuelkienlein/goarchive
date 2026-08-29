package archive

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

func (s *Service) Restore(ctx context.Context, request app.RestoreArchiveRequest) error {
	value, archivePrefix, store, err := s.loadArchive(ctx, request.Repository, request.ArchiveID, request.Progress)
	if err != nil {
		return err
	}
	if request.Verify {
		if _, err := s.Verify(ctx, app.VerifyArchiveRequest{
			Repository: request.Repository,
			ArchiveID:  request.ArchiveID,
			Progress:   request.Progress,
		}); err != nil {
			return fmt.Errorf("verify before restore: %w", err)
		}
	} else if err := verifyObjectLayout(ctx, store, archivePrefix, value); err != nil {
		return err
	}

	root, err := prepareRestoreRoot(request.TargetDir, localStoreRoot(store))
	if err != nil {
		return err
	}
	if err := preflightRestore(root, value.Entries, request.Overwrite); err != nil {
		return err
	}

	directories := entriesOfType(value.Entries, manifest.EntryTypeDirectory)
	for _, entry := range directories {
		if err := createRestoreDirectory(root, entry); err != nil {
			return err
		}
	}

	verification := app.VerifyArchiveResult{}
	if err := processArchiveFiles(ctx, store, request.Repository.WorkingDir, archivePrefix, value, false, request.Progress, progress.PhaseRestore, func(entry manifest.Entry, zipped *zip.File, tracker *progress.Tracker) error {
		return restoreZIPEntry(ctx, root, entry, zipped, request.Overwrite, tracker)
	}, &verification); err != nil {
		return err
	}

	for _, entry := range entriesOfType(value.Entries, manifest.EntryTypeSymlink) {
		if err := restoreSymlink(root, entry, request.Overwrite); err != nil {
			return err
		}
	}
	// Apply directory timestamps and final permissions after creating children.
	sort.Slice(directories, func(i, j int) bool {
		return pathDepth(directories[i].Path) > pathDepth(directories[j].Path)
	})
	for _, entry := range directories {
		if err := applyRestoreMetadata(root, entry); err != nil {
			return err
		}
	}
	return nil
}

func prepareRestoreRoot(target, repositoryRoot string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", errors.New("restore target must not be empty")
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve restore target %q: %w", target, err)
	}
	planned, err := resolveThroughExistingAncestor(filepath.Clean(absolute))
	if err != nil {
		return "", err
	}
	if repositoryRoot != "" && pathsOverlap(planned, repositoryRoot) {
		return "", fmt.Errorf("restore target %q overlaps repository root %q", target, repositoryRoot)
	}
	if err := os.MkdirAll(planned, 0o750); err != nil {
		return "", fmt.Errorf("create restore target %q: %w", planned, err)
	}
	info, err := os.Stat(planned)
	if err != nil {
		return "", fmt.Errorf("inspect restore target %q: %w", planned, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("restore target %q is not a directory", planned)
	}
	return planned, nil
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
			return "", fmt.Errorf("inspect restore path %q: %w", current, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("restore path %q has no existing ancestor", target)
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", fmt.Errorf("resolve restore path %q: %w", current, err)
	}
	for index := len(missing) - 1; index >= 0; index-- {
		resolved = filepath.Join(resolved, missing[index])
	}
	return filepath.Clean(resolved), nil
}

func preflightRestore(root string, entries []manifest.Entry, overwrite bool) error {
	for _, entry := range entries {
		target, err := restorePath(root, entry.Path)
		if err != nil {
			return err
		}
		if err := rejectRestoreSymlinks(root, filepath.Dir(target), true); err != nil {
			return err
		}
		info, err := os.Lstat(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect restore target %q: %w", target, err)
		}
		switch entry.Type {
		case manifest.EntryTypeDirectory:
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return fmt.Errorf("restore directory %q conflicts with an existing non-directory", entry.Path)
			}
		case manifest.EntryTypeFile, manifest.EntryTypeSymlink:
			if !overwrite {
				return fmt.Errorf("restore target %q already exists; use --overwrite", entry.Path)
			}
			if info.IsDir() {
				return fmt.Errorf("restore target %q is an existing directory", entry.Path)
			}
		}
	}
	return nil
}

func createRestoreDirectory(root string, entry manifest.Entry) error {
	target, err := restorePath(root, entry.Path)
	if err != nil {
		return err
	}
	if err := rejectRestoreSymlinks(root, filepath.Dir(target), true); err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return fmt.Errorf("create restore directory %q: %w", entry.Path, err)
	}
	return rejectRestoreSymlinks(root, target, true)
}

func restoreZIPEntry(ctx context.Context, root string, entry manifest.Entry, zipped *zip.File, overwrite bool, tracker *progress.Tracker) error {
	target, err := restorePath(root, entry.Path)
	if err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create parent for %q: %w", entry.Path, err)
	}
	if err := rejectRestoreSymlinks(root, parent, true); err != nil {
		return err
	}

	temporary, err := os.CreateTemp(parent, ".goarchive-restore-*")
	if err != nil {
		return fmt.Errorf("create temporary restore file for %q: %w", entry.Path, err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	defer temporary.Close()

	reader, err := zipped.Open()
	if err != nil {
		return fmt.Errorf("open ZIP entry %q: %w", entry.Path, err)
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(temporary, hash), progress.Reader{
		Source:  archiveContextReader{ctx: ctx, reader: reader},
		Tracker: tracker,
	})
	readCloseErr := reader.Close()
	if copyErr != nil {
		return fmt.Errorf("restore file %q: %w", entry.Path, copyErr)
	}
	if readCloseErr != nil {
		return fmt.Errorf("close ZIP entry %q: %w", entry.Path, readCloseErr)
	}
	if written != entry.Size {
		return fmt.Errorf("restore file %q: wrote %d bytes, expected %d", entry.Path, written, entry.Size)
	}
	checksum := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(checksum, entry.Checksums["sha256"]) {
		return fmt.Errorf("restore file %q: sha256 is %s, expected %s", entry.Path, checksum, entry.Checksums["sha256"])
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync restored file %q: %w", entry.Path, err)
	}
	if err := temporary.Chmod(fs.FileMode(entry.Mode) & fs.ModePerm); err != nil {
		return fmt.Errorf("set restored file mode %q: %w", entry.Path, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close restored file %q: %w", entry.Path, err)
	}
	if err := os.Chtimes(temporaryName, entry.ModifiedAt, entry.ModifiedAt); err != nil {
		return fmt.Errorf("set restored file time %q: %w", entry.Path, err)
	}

	if overwrite {
		if err := os.Rename(temporaryName, target); err != nil {
			return fmt.Errorf("replace restored file %q: %w", entry.Path, err)
		}
	} else if err := os.Link(temporaryName, target); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("restore target %q already exists; use --overwrite", entry.Path)
		}
		return fmt.Errorf("publish restored file %q: %w", entry.Path, err)
	}
	return nil
}

func restoreSymlink(root string, entry manifest.Entry, overwrite bool) error {
	target, err := restorePath(root, entry.Path)
	if err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := rejectRestoreSymlinks(root, parent, true); err != nil {
		return err
	}
	if !overwrite {
		if err := os.Symlink(entry.LinkTarget, target); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("restore target %q already exists; use --overwrite", entry.Path)
			}
			return fmt.Errorf("restore symlink %q: %w", entry.Path, err)
		}
		return nil
	}

	temporary, err := temporarySymlink(parent, entry.LinkTarget)
	if err != nil {
		return fmt.Errorf("create temporary symlink %q: %w", entry.Path, err)
	}
	defer os.Remove(temporary)

	if err := os.Rename(temporary, target); err != nil {
		return fmt.Errorf("replace restored symlink %q: %w", entry.Path, err)
	}
	return nil
}

func temporarySymlink(parent, linkTarget string) (string, error) {
	for attempt := 0; attempt < 10; attempt++ {
		random := make([]byte, 8)
		if _, err := rand.Read(random); err != nil {
			return "", err
		}
		name := filepath.Join(parent, ".goarchive-link-"+hex.EncodeToString(random))
		if err := os.Symlink(linkTarget, name); err == nil {
			return name, nil
		} else if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("could not allocate temporary symlink name")
}

func applyRestoreMetadata(root string, entry manifest.Entry) error {
	target, err := restorePath(root, entry.Path)
	if err != nil {
		return err
	}
	if err := os.Chmod(target, fs.FileMode(entry.Mode)&fs.ModePerm); err != nil {
		return fmt.Errorf("set restored directory mode %q: %w", entry.Path, err)
	}
	if err := os.Chtimes(target, entry.ModifiedAt, entry.ModifiedAt); err != nil {
		return fmt.Errorf("set restored directory time %q: %w", entry.Path, err)
	}
	return nil
}

func restorePath(root, archivePath string) (string, error) {
	target := filepath.Join(root, filepath.FromSlash(archivePath))
	relative, err := filepath.Rel(root, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("restore path %q escapes target directory", archivePath)
	}
	return target, nil
}

func rejectRestoreSymlinks(root, target string, includeTarget bool) error {
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return err
	}
	components := strings.Split(relative, string(filepath.Separator))
	if !includeTarget && len(components) > 0 {
		components = components[:len(components)-1]
	}
	current := root
	for _, component := range components {
		if component == "" || component == "." {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect restore path %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("restore path %q contains a symlink", current)
		}
	}
	return nil
}

func entriesOfType(entries []manifest.Entry, entryType manifest.EntryType) []manifest.Entry {
	result := make([]manifest.Entry, 0)
	for _, entry := range entries {
		if entry.Type == entryType {
			result = append(result, entry)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if pathDepth(result[i].Path) == pathDepth(result[j].Path) {
			return result[i].Path < result[j].Path
		}
		return pathDepth(result[i].Path) < pathDepth(result[j].Path)
	})
	return result
}

func pathDepth(value string) int {
	return strings.Count(value, "/")
}
