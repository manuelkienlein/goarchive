package archive

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

func (s *Service) Verify(ctx context.Context, request app.VerifyArchiveRequest) (app.VerifyArchiveResult, error) {
	value, archivePrefix, store, err := s.loadArchive(ctx, request.Repository, request.ArchiveID, request.Progress)
	if err != nil {
		return app.VerifyArchiveResult{}, err
	}
	if err := verifyObjectLayout(ctx, store, archivePrefix, value); err != nil {
		return app.VerifyArchiveResult{}, err
	}

	result := app.VerifyArchiveResult{}
	if err := processArchiveFiles(ctx, store, request.Repository.WorkingDir, archivePrefix, value, request.ArtifactsOnly, request.Progress, progress.PhaseVerify, func(entry manifest.Entry, zipped *zip.File, tracker *progress.Tracker) error {
		result.Files++
		result.FileBytes += entry.Size
		return verifyZIPEntry(ctx, entry, zipped, tracker)
	}, &result); err != nil {
		return app.VerifyArchiveResult{}, err
	}
	return result, nil
}

type zipEntryProcessor func(manifest.Entry, *zip.File, *progress.Tracker) error

func processArchiveFiles(
	ctx context.Context,
	store repository.Store,
	workingDir string,
	archivePrefix string,
	value manifest.Manifest,
	artifactsOnly bool,
	reporter progress.Reporter,
	phase progress.Phase,
	process zipEntryProcessor,
	result *app.VerifyArchiveResult,
) error {
	var total int64
	for _, artifact := range value.Artifacts {
		total += artifact.Size
	}
	if !artifactsOnly {
		for _, entry := range value.Entries {
			if entry.Type == manifest.EntryTypeFile {
				total += entry.Size
			}
		}
	}
	tracker := progress.NewTracker(reporter, phase, value.ArchiveID, total)
	files := make(map[string]manifest.Entry)
	filesByArtifact := make(map[string]map[string]manifest.Entry)
	for _, entry := range value.Entries {
		if entry.Type == manifest.EntryTypeFile {
			files[entry.Path] = entry
			if value.SchemaVersion >= manifest.CurrentSchemaVersion {
				entries := filesByArtifact[entry.Artifact]
				if entries == nil {
					entries = make(map[string]manifest.Entry)
					filesByArtifact[entry.Artifact] = entries
				}
				entries[entry.ArtifactPath] = entry
			}
		}
	}
	seen := make(map[string]struct{}, len(files))

	for _, artifact := range value.Artifacts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if artifact.Format != "zip" {
			return fmt.Errorf("artifact %q uses unsupported format %q", artifact.Key, artifact.Format)
		}
		file, info, err := openArtifact(ctx, store, workingDir, path.Join(archivePrefix, artifact.Key))
		if err != nil {
			return err
		}
		if info.Size != artifact.Size {
			file.Close()
			return fmt.Errorf("artifact %q has size %d, expected %d", artifact.Key, info.Size, artifact.Size)
		}
		checksum, err := checksumReader(ctx, progress.Reader{Source: file, Tracker: tracker})
		if err != nil {
			file.Close()
			return fmt.Errorf("checksum artifact %q: %w", artifact.Key, err)
		}
		if !strings.EqualFold(checksum, artifact.Checksums["sha256"]) {
			file.Close()
			return fmt.Errorf("artifact %q has sha256 %s, expected %s", artifact.Key, checksum, artifact.Checksums["sha256"])
		}
		result.Artifacts++
		result.ArtifactBytes += info.Size

		if artifactsOnly {
			file.Close()
			continue
		}
		reader, err := zip.NewReader(file, info.Size)
		if err != nil {
			file.Close()
			return fmt.Errorf("open ZIP artifact %q: %w", artifact.Key, err)
		}
		expectedFiles := files
		if value.SchemaVersion >= manifest.CurrentSchemaVersion {
			expectedFiles = filesByArtifact[artifact.Key]
		}
		for _, zipped := range reader.File {
			entry, exists := expectedFiles[zipped.Name]
			if !exists {
				file.Close()
				return fmt.Errorf("artifact %q contains unexpected ZIP entry %q", artifact.Key, zipped.Name)
			}
			if _, duplicate := seen[entry.Path]; duplicate {
				file.Close()
				return fmt.Errorf("manifest file %q occurs more than once in its artifacts", entry.Path)
			}
			if zipped.UncompressedSize64 > math.MaxInt64 || int64(zipped.UncompressedSize64) != entry.Size {
				file.Close()
				return fmt.Errorf("ZIP entry %q has size %d, expected %d", zipped.Name, zipped.UncompressedSize64, entry.Size)
			}
			seen[entry.Path] = struct{}{}
			if err := process(entry, zipped, tracker); err != nil {
				file.Close()
				return err
			}
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("close artifact %q: %w", artifact.Key, err)
		}
	}

	if !artifactsOnly {
		for filePath := range files {
			if _, exists := seen[filePath]; !exists {
				return fmt.Errorf("manifest file %q is missing from all artifacts", filePath)
			}
		}
	}
	tracker.Done()
	return nil
}

type artifactFile struct {
	*os.File
	temporaryPath string
}

func (file *artifactFile) Close() error {
	closeErr := file.File.Close()
	if file.temporaryPath != "" {
		if removeErr := os.Remove(file.temporaryPath); closeErr == nil {
			closeErr = removeErr
		}
	}
	return closeErr
}

func openArtifact(ctx context.Context, store repository.Store, workingDir, key string) (*artifactFile, repository.ObjectInfo, error) {
	reader, info, err := store.Open(ctx, key)
	if err != nil {
		return nil, repository.ObjectInfo{}, err
	}
	file, ok := reader.(*os.File)
	if ok {
		return &artifactFile{File: file}, info, nil
	}
	if workingDir != "" {
		if err := os.MkdirAll(workingDir, 0o700); err != nil {
			reader.Close()
			return nil, repository.ObjectInfo{}, fmt.Errorf("create archive working directory: %w", err)
		}
	}
	temporary, err := os.CreateTemp(workingDir, ".goarchive-s3-download-*")
	if err != nil {
		reader.Close()
		return nil, repository.ObjectInfo{}, fmt.Errorf("create temporary artifact %q: %w", key, err)
	}
	temporaryPath := temporary.Name()
	cleanup := func() {
		temporary.Close()
		os.Remove(temporaryPath)
	}
	written, copyErr := io.Copy(temporary, archiveContextReader{ctx: ctx, reader: reader})
	closeErr := reader.Close()
	if copyErr != nil {
		cleanup()
		return nil, repository.ObjectInfo{}, fmt.Errorf("download artifact %q: %w", key, copyErr)
	}
	if closeErr != nil {
		cleanup()
		return nil, repository.ObjectInfo{}, fmt.Errorf("close downloaded artifact %q: %w", key, closeErr)
	}
	if written != info.Size {
		cleanup()
		return nil, repository.ObjectInfo{}, fmt.Errorf("download artifact %q: wrote %d bytes, expected %d", key, written, info.Size)
	}
	if err := temporary.Sync(); err != nil {
		cleanup()
		return nil, repository.ObjectInfo{}, fmt.Errorf("sync downloaded artifact %q: %w", key, err)
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, repository.ObjectInfo{}, fmt.Errorf("rewind downloaded artifact %q: %w", key, err)
	}
	return &artifactFile{File: temporary, temporaryPath: filepath.Clean(temporaryPath)}, info, nil
}

func checksumReader(ctx context.Context, reader io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, archiveContextReader{ctx: ctx, reader: reader}); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func verifyZIPEntry(ctx context.Context, entry manifest.Entry, zipped *zip.File, tracker *progress.Tracker) error {
	reader, err := zipped.Open()
	if err != nil {
		return fmt.Errorf("open ZIP entry %q: %w", zipped.Name, err)
	}
	checksum, readErr := checksumReader(ctx, progress.Reader{Source: reader, Tracker: tracker})
	closeErr := reader.Close()
	if readErr != nil {
		return fmt.Errorf("read ZIP entry %q: %w", zipped.Name, readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close ZIP entry %q: %w", zipped.Name, closeErr)
	}
	if !strings.EqualFold(checksum, entry.Checksums["sha256"]) {
		return fmt.Errorf("file %q has sha256 %s, expected %s", entry.Path, checksum, entry.Checksums["sha256"])
	}
	return nil
}

func verifyObjectLayout(ctx context.Context, store repository.Store, archivePrefix string, value manifest.Manifest) error {
	expected := map[string]struct{}{path.Join(archivePrefix, "manifest.json"): {}}
	for _, artifact := range value.Artifacts {
		expected[path.Join(archivePrefix, artifact.Key)] = struct{}{}
	}
	objects, err := store.List(ctx, archivePrefix)
	if err != nil {
		return err
	}
	for _, object := range objects {
		if _, exists := expected[object.Key]; !exists {
			return fmt.Errorf("archive contains unexpected object %q", object.Key)
		}
		delete(expected, object.Key)
	}
	if len(expected) != 0 {
		for key := range expected {
			return fmt.Errorf("archive object %q is missing", key)
		}
	}
	return nil
}
