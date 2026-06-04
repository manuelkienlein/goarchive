package inspection

import (
	"fmt"
	"mime"
	"os"
	"strings"

	"github.com/gabriel-vasile/mimetype"
)

const (
	emptyMediaType   = "application/x-empty"
	unknownMediaType = "application/octet-stream"
	zipMediaType     = "application/zip"
)

// FileFormat describes the content-derived format of a regular file.
// Format is the conventional extension without a leading dot. If a type has
// no conventional extension, its MIME subtype is used instead.
type FileFormat struct {
	Format    string
	MediaType string
}

// DetectFormat detects a regular file from its contents. The filename and its
// extension are deliberately ignored.
func DetectFormat(filePath string) (FileFormat, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return FileFormat{}, fmt.Errorf("stat for format detection: %w", err)
	}
	if !info.Mode().IsRegular() {
		return FileFormat{}, fmt.Errorf("format detection requires a regular file: %q", filePath)
	}
	if info.Size() == 0 {
		return newFileFormat("empty", emptyMediaType), nil
	}

	file, err := os.Open(filePath)
	if err != nil {
		return FileFormat{}, fmt.Errorf("open for format detection: %w", err)
	}
	defer file.Close()

	detected, err := mimetype.DetectReader(file)
	if err != nil {
		return FileFormat{}, fmt.Errorf("read for format detection: %w", err)
	}
	if hasMIMEAncestor(detected, zipMediaType) {
		if container, found := detectZIPFormat(filePath); found {
			return container, nil
		}
	}

	mediaType := normalizeMediaType(detected.String())
	return newFileFormat(formatLabel(detected, mediaType), mediaType), nil
}

func hasMIMEAncestor(detected *mimetype.MIME, expected string) bool {
	for current := detected; current != nil; current = current.Parent() {
		if current.Is(expected) {
			return true
		}
	}
	return false
}

func normalizeMediaType(value string) string {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || mediaType == "" {
		return unknownMediaType
	}
	return strings.ToLower(mediaType)
}

func formatLabel(detected *mimetype.MIME, mediaType string) string {
	if extension := strings.TrimPrefix(strings.ToLower(detected.Extension()), "."); extension != "" {
		return extension
	}
	if mediaType == unknownMediaType {
		return "unknown"
	}
	if _, subtype, found := strings.Cut(mediaType, "/"); found && subtype != "" {
		return subtype
	}
	return "unknown"
}

func newFileFormat(format, mediaType string) FileFormat {
	return FileFormat{
		Format:    strings.ToLower(strings.TrimSpace(format)),
		MediaType: normalizeMediaType(mediaType),
	}
}
