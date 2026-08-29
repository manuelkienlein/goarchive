// Package inspection implements local, read-only file analysis.
package inspection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

type Service struct{}

func New() *Service {
	return &Service{}
}

func (*Service) Statistics(ctx context.Context, request app.InspectRequest) (app.Statistics, error) {
	stats := app.Statistics{ByExtension: make(map[string]app.FileGroup)}
	checksums := make(map[string]struct{})
	var hashTracker *progress.Tracker
	if request.Checksums {
		hashTracker = progress.NewTracker(request.Progress, progress.PhaseHash, "source files", 0)
	}

	visitor := func(filePath string, info os.FileInfo) error {
		stats.Files++
		stats.Bytes += info.Size()

		extension := fileExtension(filePath)
		group := stats.ByExtension[extension]
		group.Files++
		group.Bytes += info.Size()
		stats.ByExtension[extension] = group

		if !request.Checksums {
			return nil
		}

		hashTracker.SetDetail(filePath)
		checksum, err := checksumFile(ctx, filePath, hashTracker)
		if err != nil {
			return err
		}
		stats.HashedFiles++
		if _, exists := checksums[checksum]; exists {
			stats.DuplicateFiles++
			stats.DuplicateBytes += info.Size()
		} else {
			checksums[checksum] = struct{}{}
		}
		return nil
	}

	counts, err := scan(ctx, request.Paths, request.FollowSymlinks, request.Progress, visitor)
	if err != nil {
		return app.Statistics{}, err
	}
	if hashTracker != nil {
		hashTracker.Done()
	}
	stats.Directories = counts.directories
	stats.Symlinks = counts.symlinks
	stats.Other = counts.other
	return stats, nil
}

func (*Service) Formats(ctx context.Context, request app.InspectRequest) ([]app.FormatGroup, error) {
	groups := make(map[formatKey]app.FormatGroup)
	detectTracker := progress.NewTracker(request.Progress, progress.PhaseDetect, "file formats", 0)
	visitor := func(filePath string, info os.FileInfo) error {
		detectTracker.SetDetail(filePath)
		detected, err := DetectFormat(filePath)
		if err != nil {
			return err
		}

		key := formatKey{format: detected.Format, mediaType: detected.MediaType}
		group := groups[key]
		group.Format = detected.Format
		group.MediaType = detected.MediaType
		group.Files++
		group.Bytes += info.Size()
		groups[key] = group
		detectTracker.Add(1)
		return nil
	}

	if _, err := scan(ctx, request.Paths, request.FollowSymlinks, request.Progress, visitor); err != nil {
		return nil, err
	}
	detectTracker.Done()

	result := make([]app.FormatGroup, 0, len(groups))
	for _, group := range groups {
		result = append(result, group)
	}
	return result, nil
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

func checksumFile(ctx context.Context, filePath string, tracker *progress.Tracker) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open %q for checksum: %w", filePath, err)
	}
	defer file.Close()

	hash := sha256.New()
	reader := progress.Reader{Source: contextReader{ctx: ctx, reader: file}, Tracker: tracker}
	if _, err := io.Copy(hash, reader); err != nil {
		return "", fmt.Errorf("checksum %q: %w", filePath, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func fileExtension(filePath string) string {
	name := strings.ToLower(filepath.Base(filePath))
	for _, compound := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst"} {
		if strings.HasSuffix(name, compound) {
			return compound
		}
	}
	if extension := strings.ToLower(filepath.Ext(name)); extension != "" {
		return extension
	}
	return "<none>"
}

type formatKey struct {
	format    string
	mediaType string
}
