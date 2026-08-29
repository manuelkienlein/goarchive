package archive

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

func writePart(
	ctx context.Context,
	store repository.Store,
	archivePrefix string,
	partNumber int,
	files []sourceFile,
	value *manifest.Manifest,
	target app.ArchiveRepository,
	reporter progress.Reporter,
) (manifest.Artifact, error) {
	artifactKey := fmt.Sprintf("data/part-%04d.zip", partNumber)
	var total int64
	for _, file := range files {
		total += file.size
	}
	tracker := progress.NewTracker(reporter, progress.PhasePackage, artifactKey, total)
	objectKey := path.Join(archivePrefix, artifactKey)
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := writeZIP(ctx, writer, files, value, artifactKey, target.Compression, target.CompressionLevel, tracker)
		if err == nil {
			tracker.Done()
		}
		_ = writer.CloseWithError(err)
		done <- err
	}()
	objectBody := io.Reader(reader)
	var localStoreTracker *progress.Tracker
	if target.Backend == "local" {
		localStoreTracker = progress.NewTracker(reporter, progress.PhaseUpload, objectKey, -1)
		objectBody = progress.Reader{Source: reader, Tracker: localStoreTracker}
	}

	info, putErr := store.Put(ctx, repository.PutObject{
		Key:         objectKey,
		Body:        objectBody,
		Size:        -1,
		ContentType: "application/zip",
	})
	if putErr == nil && localStoreTracker != nil {
		localStoreTracker.SetTotal(info.Size)
		localStoreTracker.Done()
	}
	if putErr != nil {
		_ = reader.CloseWithError(putErr)
	}
	writeErr := <-done
	if writeErr != nil {
		return manifest.Artifact{}, fmt.Errorf("create artifact %q: %w", artifactKey, writeErr)
	}
	if putErr != nil {
		return manifest.Artifact{}, fmt.Errorf("store artifact %q: %w", artifactKey, putErr)
	}

	return manifest.Artifact{
		Key:         artifactKey,
		Size:        info.Size,
		Format:      target.Format,
		Compression: target.Compression,
		Checksums:   info.Checksums,
	}, nil
}

func writeZIP(
	ctx context.Context,
	output io.Writer,
	files []sourceFile,
	value *manifest.Manifest,
	artifactKey string,
	compression string,
	compressionLevel int,
	tracker *progress.Tracker,
) error {
	method, err := zipMethod(compression)
	if err != nil {
		return err
	}
	zipWriter := zip.NewWriter(output)
	if method == zip.Deflate {
		if compressionLevel < flate.HuffmanOnly || compressionLevel > flate.BestCompression {
			return fmt.Errorf("invalid deflate compression level %d", compressionLevel)
		}
		zipWriter.RegisterCompressor(zip.Deflate, func(writer io.Writer) (io.WriteCloser, error) {
			return flate.NewWriter(writer, compressionLevel)
		})
	}

	for _, source := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		file, err := os.Open(source.localPath)
		if err != nil {
			return fmt.Errorf("open source %q: %w", source.localPath, err)
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return fmt.Errorf("inspect source %q: %w", source.localPath, err)
		}
		if !info.Mode().IsRegular() || info.Size() != source.size || !info.ModTime().Equal(source.modifiedAt) {
			file.Close()
			return fmt.Errorf("source %q changed after inventory", source.localPath)
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			file.Close()
			return fmt.Errorf("create ZIP header for %q: %w", source.localPath, err)
		}
		header.Name = source.archivePath
		header.Method = method
		header.Modified = source.modifiedAt
		header.SetMode(source.mode)
		entry, err := zipWriter.CreateHeader(header)
		if err != nil {
			file.Close()
			return fmt.Errorf("create ZIP entry %q: %w", source.archivePath, err)
		}

		hash := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(entry, hash), progress.Reader{
			Source:  archiveContextReader{ctx: ctx, reader: file},
			Tracker: tracker,
		})
		afterCopy, statErr := file.Stat()
		closeErr := file.Close()
		if copyErr != nil {
			return fmt.Errorf("read source %q: %w", source.localPath, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close source %q: %w", source.localPath, closeErr)
		}
		if statErr != nil {
			return fmt.Errorf("inspect source %q after read: %w", source.localPath, statErr)
		}
		if written != source.size || afterCopy.Size() != source.size || !afterCopy.ModTime().Equal(source.modifiedAt) {
			return fmt.Errorf("source %q changed while archiving", source.localPath)
		}
		value.Entries[source.manifestIndex].Checksums = map[string]string{
			"sha256": hex.EncodeToString(hash.Sum(nil)),
		}
		value.Entries[source.manifestIndex].Artifact = artifactKey
		value.Entries[source.manifestIndex].ArtifactPath = source.archivePath
	}
	if err := zipWriter.Close(); err != nil {
		return fmt.Errorf("close ZIP: %w", err)
	}
	return nil
}

func zipMethod(compression string) (uint16, error) {
	switch compression {
	case "deflate":
		return zip.Deflate, nil
	case "store", "none":
		return zip.Store, nil
	default:
		return 0, fmt.Errorf("ZIP compression %q: %w", compression, app.ErrNotImplemented)
	}
}

type archiveContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r archiveContextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
