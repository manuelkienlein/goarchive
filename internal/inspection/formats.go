package inspection

import (
	"bytes"
	"encoding/binary"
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
	if legacy, found := detectLegacyRaster(file, info.Size()); found {
		return legacy, nil
	}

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

func detectLegacyRaster(file *os.File, size int64) (FileFormat, bool) {
	header := make([]byte, 128)
	read, _ := file.ReadAt(header, 0)
	header = header[:read]
	if len(header) >= 4 {
		switch {
		case validPCXHeader(header):
			return newFileFormat("pcx", "image/x-pcx"), true
		case header[0] == 0x01 && header[1] == 0xda && header[2] <= 1 && (header[3] == 1 || header[3] == 2):
			return newFileFormat("sgi", "image/x-sgi"), true
		case binary.BigEndian.Uint32(header[:4]) == 0x59a66a95:
			return newFileFormat("ras", "image/x-sun-raster"), true
		}
	}
	const tgaFooter = "TRUEVISION-XFILE.\x00"
	if size >= int64(len(tgaFooter)) {
		footer := make([]byte, len(tgaFooter))
		if _, err := file.ReadAt(footer, size-int64(len(footer))); err == nil && bytes.Equal(footer, []byte(tgaFooter)) {
			return newFileFormat("tga", "image/x-tga"), true
		}
	}
	return FileFormat{}, false
}

func validPCXHeader(header []byte) bool {
	if len(header) < 128 || header[0] != 0x0a || header[1] > 5 || header[2] != 1 || header[64] != 0 {
		return false
	}
	if header[3] != 1 && header[3] != 2 && header[3] != 4 && header[3] != 8 {
		return false
	}
	xMin := binary.LittleEndian.Uint16(header[4:6])
	yMin := binary.LittleEndian.Uint16(header[6:8])
	xMax := binary.LittleEndian.Uint16(header[8:10])
	yMax := binary.LittleEndian.Uint16(header[10:12])
	planes := header[65]
	bytesPerLine := binary.LittleEndian.Uint16(header[66:68])
	return xMax >= xMin && yMax >= yMin && planes >= 1 && planes <= 4 && bytesPerLine > 0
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
