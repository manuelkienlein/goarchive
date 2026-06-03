// Package localrepo implements repository storage on a local filesystem.
package localrepo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"GoArchive/internal/repository"
)

var ErrObjectExists = errors.New("repository object already exists")

type Store struct {
	root string
}

func (s *Store) Root() string {
	return s.root
}

func NewStore(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("repository root must not be empty")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve repository root %q: %w", root, err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, fmt.Errorf("resolve repository root %q: %w", root, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("inspect repository root %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("repository root %q is not a directory", root)
	}
	return &Store{root: filepath.Clean(resolved)}, nil
}

func (s *Store) Put(ctx context.Context, object repository.PutObject) (repository.ObjectInfo, error) {
	if object.Body == nil {
		return repository.ObjectInfo{}, errors.New("object body must not be nil")
	}
	target, err := s.pathForKey(object.Key)
	if err != nil {
		return repository.ObjectInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return repository.ObjectInfo{}, err
	}

	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("create object directory: %w", err)
	}
	if err := s.rejectSymlinks(parent, true); err != nil {
		return repository.ObjectInfo{}, err
	}
	if _, err := os.Lstat(target); err == nil {
		return repository.ObjectInfo{}, fmt.Errorf("put %q: %w", object.Key, ErrObjectExists)
	} else if !errors.Is(err, os.ErrNotExist) {
		return repository.ObjectInfo{}, fmt.Errorf("inspect object %q: %w", object.Key, err)
	}

	temporary, err := os.CreateTemp(parent, ".goarchive-tmp-*")
	if err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("create temporary object: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	defer temporary.Close()
	if err := temporary.Chmod(0o600); err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("set temporary object permissions: %w", err)
	}

	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(temporary, hash), contextReader{ctx: ctx, reader: object.Body})
	if err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("write object %q: %w", object.Key, err)
	}
	if err := ctx.Err(); err != nil {
		return repository.ObjectInfo{}, err
	}
	if object.Size >= 0 && written != object.Size {
		return repository.ObjectInfo{}, fmt.Errorf("write object %q: size is %d, expected %d", object.Key, written, object.Size)
	}
	checksum := hex.EncodeToString(hash.Sum(nil))
	expected, err := checksumValue(object.Checksums, "sha256")
	if err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("write object %q: %w", object.Key, err)
	}
	if expected != "" && !strings.EqualFold(expected, checksum) {
		return repository.ObjectInfo{}, fmt.Errorf("write object %q: sha256 is %s, expected %s", object.Key, checksum, expected)
	}
	if err := temporary.Sync(); err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("sync object %q: %w", object.Key, err)
	}
	if err := temporary.Close(); err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("close object %q: %w", object.Key, err)
	}

	// A hard link publishes the fully written temporary file atomically and,
	// unlike Rename on Unix, refuses to replace an existing immutable object.
	if err := os.Link(temporaryName, target); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return repository.ObjectInfo{}, fmt.Errorf("put %q: %w", object.Key, ErrObjectExists)
		}
		return repository.ObjectInfo{}, fmt.Errorf("publish object %q: %w", object.Key, err)
	}

	info, err := os.Stat(target)
	if err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("inspect published object %q: %w", object.Key, err)
	}
	checksums := copyChecksums(object.Checksums)
	checksums["sha256"] = checksum
	return repository.ObjectInfo{
		Key:        object.Key,
		Size:       info.Size(),
		ModifiedAt: info.ModTime(),
		Checksums:  checksums,
	}, nil
}

func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, repository.ObjectInfo, error) {
	target, err := s.pathForKey(key)
	if err != nil {
		return nil, repository.ObjectInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return nil, repository.ObjectInfo{}, err
	}
	if err := s.rejectSymlinks(target, true); err != nil {
		return nil, repository.ObjectInfo{}, err
	}

	file, err := os.Open(target)
	if err != nil {
		return nil, repository.ObjectInfo{}, fmt.Errorf("open object %q: %w", key, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, repository.ObjectInfo{}, fmt.Errorf("inspect object %q: %w", key, err)
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, repository.ObjectInfo{}, fmt.Errorf("object %q is not a regular file", key)
	}
	return file, repository.ObjectInfo{Key: key, Size: info.Size(), ModifiedAt: info.ModTime()}, nil
}

// Delete removes exactly one regular object and prunes empty directories below
// the repository root. It never follows symlinks or removes the root itself.
func (s *Store) Delete(ctx context.Context, key string) error {
	target, err := s.pathForKey(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.rejectSymlinks(target, true); err != nil {
		return err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return fmt.Errorf("inspect object %q: %w", key, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("object %q is not a regular file", key)
	}
	if err := os.Remove(target); err != nil {
		return fmt.Errorf("delete object %q: %w", key, err)
	}
	if err := s.pruneEmptyDirectories(filepath.Dir(target)); err != nil {
		return fmt.Errorf("prune directories after deleting object %q: %w", key, err)
	}
	return nil
}

func (s *Store) List(ctx context.Context, prefix string) ([]repository.ObjectInfo, error) {
	if prefix != "" {
		prefix = strings.TrimSuffix(prefix, "/")
		if _, err := validateKey(prefix); err != nil {
			return nil, fmt.Errorf("invalid prefix: %w", err)
		}
	}

	var objects []repository.ObjectInfo
	err := filepath.WalkDir(s.root, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if filePath == s.root {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("repository contains symlink %q", filePath)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("repository contains unsupported object %q", filePath)
		}
		relative, err := filepath.Rel(s.root, filePath)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(relative)
		if strings.HasPrefix(filepath.Base(filePath), ".goarchive-tmp-") {
			return fmt.Errorf("repository contains incomplete temporary object %q", key)
		}
		if prefix != "" && key != prefix && !strings.HasPrefix(key, prefix+"/") {
			return nil
		}
		objects = append(objects, repository.ObjectInfo{Key: key, Size: info.Size(), ModifiedAt: info.ModTime()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list repository objects: %w", err)
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	return objects, nil
}

func (s *Store) pathForKey(key string) (string, error) {
	clean, err := validateKey(key)
	if err != nil {
		return "", err
	}
	target := filepath.Join(s.root, filepath.FromSlash(clean))
	relative, err := filepath.Rel(s.root, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("object key %q escapes repository root", key)
	}
	return target, nil
}

func validateKey(key string) (string, error) {
	if key == "" {
		return "", errors.New("object key must not be empty")
	}
	if strings.Contains(key, "\\") {
		return "", fmt.Errorf("object key %q must use forward slashes", key)
	}
	clean := path.Clean(key)
	if clean != key || clean == "." || strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe object key %q", key)
	}
	converted := filepath.FromSlash(clean)
	if filepath.IsAbs(converted) || filepath.VolumeName(converted) != "" {
		return "", fmt.Errorf("unsafe object key %q", key)
	}
	return clean, nil
}

func (s *Store) rejectSymlinks(target string, includeTarget bool) error {
	relative, err := filepath.Rel(s.root, target)
	if err != nil {
		return fmt.Errorf("resolve repository path: %w", err)
	}
	components := strings.Split(relative, string(filepath.Separator))
	if !includeTarget && len(components) > 0 {
		components = components[:len(components)-1]
	}
	current := s.root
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
			return fmt.Errorf("inspect repository path %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("repository path %q contains a symlink", current)
		}
	}
	return nil
}

func (s *Store) pruneEmptyDirectories(directory string) error {
	current := filepath.Clean(directory)
	for current != s.root {
		relative, err := filepath.Rel(s.root, current)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return fmt.Errorf("directory %q escapes repository root", current)
		}
		entries, err := os.ReadDir(current)
		if errors.Is(err, os.ErrNotExist) {
			current = filepath.Dir(current)
			continue
		}
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			return nil
		}
		if err := os.Remove(current); err != nil {
			return err
		}
		current = filepath.Dir(current)
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func checksumValue(values map[string]string, algorithm string) (string, error) {
	var found string
	for key, value := range values {
		if strings.EqualFold(key, algorithm) {
			if found != "" && !strings.EqualFold(found, value) {
				return "", fmt.Errorf("conflicting %s checksums", algorithm)
			}
			found = value
		}
	}
	return found, nil
}

func copyChecksums(values map[string]string) map[string]string {
	result := make(map[string]string, len(values)+1)
	for key, value := range values {
		result[strings.ToLower(key)] = value
	}
	return result
}
