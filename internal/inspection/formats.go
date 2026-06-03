package inspection

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
)

type detectedFormat struct {
	format    string
	mediaType string
}

// FileFormat is the content-based format information for one local file.
type FileFormat struct {
	Name      string
	MediaType string
}

// DetectFormat inspects a file header and, for ZIP containers, selected
// central-directory entries. It does not rely on the filename extension.
func DetectFormat(filePath string) (FileFormat, error) {
	detected, err := detectFileFormat(filePath)
	if err != nil {
		return FileFormat{}, err
	}
	return FileFormat{Name: detected.format, MediaType: detected.mediaType}, nil
}

func detectFileFormat(filePath string) (detectedFormat, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return detectedFormat{}, fmt.Errorf("open for format detection: %w", err)
	}
	defer file.Close()

	header := make([]byte, 512)
	read, err := io.ReadFull(file, header)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return detectedFormat{}, fmt.Errorf("read header: %w", err)
	}
	header = header[:read]
	if len(header) == 0 {
		return detectedFormat{format: "empty", mediaType: "application/x-empty"}, nil
	}

	if detected, ok := detectSpecialFormat(header); ok {
		if detected.format == "zip" {
			if container, found := detectZIPContainer(filePath); found {
				return container, nil
			}
		}
		return detected, nil
	}

	mediaType, _, err := mime.ParseMediaType(http.DetectContentType(header))
	if err != nil {
		mediaType = "application/octet-stream"
	}
	return detectedFormat{format: formatName(mediaType), mediaType: mediaType}, nil
}

func detectSpecialFormat(header []byte) (detectedFormat, bool) {
	signatures := []struct {
		prefix    []byte
		format    string
		mediaType string
	}{
		{[]byte("PK\x03\x04"), "zip", "application/zip"},
		{[]byte("PK\x05\x06"), "zip", "application/zip"},
		{[]byte("PK\x07\x08"), "zip", "application/zip"},
		{[]byte("\x1f\x8b"), "gzip", "application/gzip"},
		{[]byte("BZh"), "bzip2", "application/x-bzip2"},
		{[]byte("\xfd7zXZ\x00"), "xz", "application/x-xz"},
		{[]byte("\x28\xb5\x2f\xfd"), "zstd", "application/zstd"},
		{[]byte("7z\xbc\xaf\x27\x1c"), "7zip", "application/x-7z-compressed"},
		{[]byte("Rar!\x1a\x07"), "rar", "application/vnd.rar"},
		{[]byte("%PDF-"), "pdf", "application/pdf"},
		{[]byte("\x89PNG\r\n\x1a\n"), "png", "image/png"},
		{[]byte("\xff\xd8\xff"), "jpeg", "image/jpeg"},
		{[]byte("GIF87a"), "gif", "image/gif"},
		{[]byte("GIF89a"), "gif", "image/gif"},
		{[]byte("II*\x00"), "tiff", "image/tiff"},
		{[]byte("MM\x00*"), "tiff", "image/tiff"},
		{[]byte("8BPS"), "photoshop", "image/vnd.adobe.photoshop"},
		{[]byte("fLaC"), "flac", "audio/flac"},
		{[]byte("OggS"), "ogg", "application/ogg"},
		{[]byte("ID3"), "mp3", "audio/mpeg"},
		{[]byte("SQLite format 3\x00"), "sqlite", "application/vnd.sqlite3"},
		{[]byte("\x00asm"), "wasm", "application/wasm"},
		{[]byte("\x7fELF"), "elf", "application/x-elf"},
		{[]byte("MZ"), "pe", "application/vnd.microsoft.portable-executable"},
		{[]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), "ole-compound", "application/x-ole-storage"},
	}

	for _, signature := range signatures {
		if bytes.HasPrefix(header, signature.prefix) {
			return detectedFormat{format: signature.format, mediaType: signature.mediaType}, true
		}
	}

	if len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) {
		switch string(header[8:12]) {
		case "WEBP":
			return detectedFormat{format: "webp", mediaType: "image/webp"}, true
		case "WAVE":
			return detectedFormat{format: "wav", mediaType: "audio/wav"}, true
		case "AVI ":
			return detectedFormat{format: "avi", mediaType: "video/x-msvideo"}, true
		}
	}

	if len(header) >= 262 && (string(header[257:262]) == "ustar") {
		return detectedFormat{format: "tar", mediaType: "application/x-tar"}, true
	}
	if len(header) >= 12 && string(header[4:8]) == "ftyp" {
		return detectISOBaseMedia(header), true
	}
	if bytes.HasPrefix(header, []byte("\x1a\x45\xdf\xa3")) {
		if bytes.Contains(bytes.ToLower(header), []byte("webm")) {
			return detectedFormat{format: "webm", mediaType: "video/webm"}, true
		}
		return detectedFormat{format: "matroska", mediaType: "video/x-matroska"}, true
	}

	return detectedFormat{}, false
}

func detectISOBaseMedia(header []byte) detectedFormat {
	brands := make(map[string]struct{})
	for offset := 8; offset+4 <= len(header) && offset < 64; offset += 4 {
		brands[string(header[offset:offset+4])] = struct{}{}
	}

	for _, brand := range []string{"avif", "avis"} {
		if _, ok := brands[brand]; ok {
			return detectedFormat{format: "avif", mediaType: "image/avif"}
		}
	}
	for _, brand := range []string{"heic", "heix", "hevc", "hevx", "mif1", "msf1"} {
		if _, ok := brands[brand]; ok {
			return detectedFormat{format: "heif", mediaType: "image/heif"}
		}
	}
	if _, ok := brands["M4A "]; ok {
		return detectedFormat{format: "m4a", mediaType: "audio/mp4"}
	}
	if _, ok := brands["qt  "]; ok {
		return detectedFormat{format: "quicktime", mediaType: "video/quicktime"}
	}
	return detectedFormat{format: "mp4", mediaType: "video/mp4"}
}

func detectZIPContainer(filePath string) (detectedFormat, bool) {
	reader, err := zip.OpenReader(filePath)
	if err != nil {
		return detectedFormat{}, false
	}
	defer reader.Close()

	var hasContentTypes, hasWord, hasExcel, hasPowerPoint, hasJAR, hasAndroid bool
	for _, file := range reader.File {
		switch {
		case file.Name == "mimetype":
			if detected, ok := readZIPMIMEType(file); ok {
				return detected, true
			}
		case file.Name == "[Content_Types].xml":
			hasContentTypes = true
		case strings.HasPrefix(file.Name, "word/"):
			hasWord = true
		case strings.HasPrefix(file.Name, "xl/"):
			hasExcel = true
		case strings.HasPrefix(file.Name, "ppt/"):
			hasPowerPoint = true
		case file.Name == "META-INF/MANIFEST.MF":
			hasJAR = true
		case file.Name == "AndroidManifest.xml":
			hasAndroid = true
		}
	}

	switch {
	case hasAndroid:
		return detectedFormat{format: "apk", mediaType: "application/vnd.android.package-archive"}, true
	case hasContentTypes && hasWord:
		return detectedFormat{format: "docx", mediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}, true
	case hasContentTypes && hasExcel:
		return detectedFormat{format: "xlsx", mediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}, true
	case hasContentTypes && hasPowerPoint:
		return detectedFormat{format: "pptx", mediaType: "application/vnd.openxmlformats-officedocument.presentationml.presentation"}, true
	case hasJAR:
		return detectedFormat{format: "jar", mediaType: "application/java-archive"}, true
	default:
		return detectedFormat{}, false
	}
}

func readZIPMIMEType(file *zip.File) (detectedFormat, bool) {
	reader, err := file.Open()
	if err != nil {
		return detectedFormat{}, false
	}
	defer reader.Close()

	value, err := io.ReadAll(io.LimitReader(reader, 256))
	if err != nil {
		return detectedFormat{}, false
	}
	mediaType := strings.TrimSpace(string(value))
	formats := map[string]string{
		"application/epub+zip":                            "epub",
		"application/vnd.oasis.opendocument.text":         "odt",
		"application/vnd.oasis.opendocument.spreadsheet":  "ods",
		"application/vnd.oasis.opendocument.presentation": "odp",
		"application/vnd.oasis.opendocument.graphics":     "odg",
	}
	format, ok := formats[mediaType]
	return detectedFormat{format: format, mediaType: mediaType}, ok
}

func formatName(mediaType string) string {
	names := map[string]string{
		"application/json":         "json",
		"application/octet-stream": "unknown",
		"application/rtf":          "rtf",
		"application/xml":          "xml",
		"image/bmp":                "bmp",
		"image/gif":                "gif",
		"image/jpeg":               "jpeg",
		"image/png":                "png",
		"image/webp":               "webp",
		"text/html":                "html",
		"text/plain":               "text",
		"text/xml":                 "xml",
	}
	if name, ok := names[mediaType]; ok {
		return name
	}
	if _, subtype, ok := strings.Cut(mediaType, "/"); ok {
		return strings.TrimPrefix(subtype, "x-")
	}
	return mediaType
}
