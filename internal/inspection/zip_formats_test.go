package inspection

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFormatRefinesZIPPackageTypesFromCentralDirectory(t *testing.T) {
	tests := []struct {
		name      string
		entries   map[string][]byte
		format    string
		mediaType string
	}{
		{
			name: "macro-enabled-word",
			entries: officeZIPEntries(
				"/word/document.xml",
				"application/vnd.ms-word.document.macroEnabled.main+xml",
			),
			format: "docm", mediaType: "application/vnd.ms-word.document.macroenabled.12",
		},
		{
			name: "binary-excel",
			entries: officeZIPEntries(
				"/xl/workbook.bin",
				"application/vnd.ms-excel.sheet.binary.macroEnabled.main",
			),
			format: "xlsb", mediaType: "application/vnd.ms-excel.sheet.binary.macroenabled.12",
		},
		{
			name: "powerpoint-slideshow",
			entries: officeZIPEntries(
				"/ppt/presentation.xml",
				"application/vnd.openxmlformats-officedocument.presentationml.slideshow.main+xml",
			),
			format: "ppsx", mediaType: "application/vnd.openxmlformats-officedocument.presentationml.slideshow",
		},
		{
			name: "macro-enabled-visio",
			entries: officeZIPEntries(
				"/visio/document.xml",
				"application/vnd.ms-visio.drawing.macroEnabled.main+xml",
			),
			format: "vsdm", mediaType: "application/vnd.ms-visio.drawing.macroenabled.12",
		},
		{
			name: "open-document-template",
			entries: map[string][]byte{
				"mimetype":    []byte("application/vnd.oasis.opendocument.text-template"),
				"content.xml": []byte("<document/>"),
			},
			format: "ott", mediaType: "application/vnd.oasis.opendocument.text-template",
		},
		{
			name: "open-document-database",
			entries: map[string][]byte{
				"mimetype":    []byte("application/vnd.oasis.opendocument.database"),
				"content.xml": []byte("<database/>"),
			},
			format: "odb", mediaType: "application/vnd.oasis.opendocument.database",
		},
		{
			name: "android-application-bundle",
			entries: map[string][]byte{
				"BundleConfig.pb":                   {0x01},
				"base/manifest/AndroidManifest.xml": {0x02},
			},
			format: "aab", mediaType: zipMediaType,
		},
		{
			name: "android-package",
			entries: map[string][]byte{
				"AndroidManifest.xml": {0x01},
				"classes.dex":         []byte("dex\n"),
			},
			format: "apk", mediaType: "application/vnd.android.package-archive",
		},
		{
			name: "android-library",
			entries: map[string][]byte{
				"AndroidManifest.xml": []byte("<manifest/>"),
				"classes.jar":         []byte("jar"),
			},
			format: "aar", mediaType: zipMediaType,
		},
		{
			name: "ambiguous-android-manifest",
			entries: map[string][]byte{
				"AndroidManifest.xml": []byte("<manifest/>"),
			},
			format: "zip", mediaType: zipMediaType,
		},
		{
			name: "java-web-archive",
			entries: map[string][]byte{
				"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\n"),
				"WEB-INF/web.xml":      []byte("<web-app/>"),
			},
			format: "war", mediaType: "application/java-archive",
		},
		{
			name:    "kmz",
			entries: map[string][]byte{"doc.kml": []byte("<kml/>")},
			format:  "kmz", mediaType: "application/vnd.google-earth.kmz",
		},
		{
			name: "3mf",
			entries: map[string][]byte{
				"[Content_Types].xml": []byte("<Types/>"),
				"3D/3dmodel.model":    []byte("<model/>"),
			},
			format: "3mf", mediaType: "model/3mf",
		},
		{
			name: "xps",
			entries: map[string][]byte{
				"[Content_Types].xml": []byte("<Types/>"),
				"FixedDocSeq.fdseq":   []byte("<FixedDocumentSequence/>"),
			},
			format: "xps", mediaType: "application/vnd.ms-xpsdocument",
		},
		{
			name:    "ios-package",
			entries: map[string][]byte{"Payload/Example.app/Info.plist": []byte("bplist00")},
			format:  "ipa", mediaType: zipMediaType,
		},
		{
			name:    "python-wheel",
			entries: map[string][]byte{"demo-1.0.dist-info/WHEEL": []byte("Wheel-Version: 1.0\n")},
			format:  "whl", mediaType: zipMediaType,
		},
		{
			name:    "nuget-package",
			entries: map[string][]byte{"demo.nuspec": []byte("<package/>")},
			format:  "nupkg", mediaType: zipMediaType,
		},
		{
			name:    "generic-zip",
			entries: map[string][]byte{"arbitrary.bin": {0x01, 0x02}},
			format:  "zip", mediaType: zipMediaType,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "package.bin")
			createZIPWithEntries(t, path, test.entries)
			assertFileFormat(t, path, test.format, test.mediaType)
		})
	}
}

func TestDetectFormatFindsOfficeMetadataBeyondHeaderLimit(t *testing.T) {
	officeEntries := officeZIPEntries(
		"/word/document.xml",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml",
	)
	path := filepath.Join(t.TempDir(), "large-header.bin")
	createOrderedZIP(t, path, []testZIPEntry{
		{name: "padding.bin", contents: make([]byte, 16*1024)},
		{name: "[Content_Types].xml", contents: officeEntries["[Content_Types].xml"]},
		{name: "word/document.xml", contents: officeEntries["word/document.xml"]},
	})

	assertFileFormat(t, path, "docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
}

func TestDetectFormatKeepsMalformedZIPAsZIP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.bin")
	if err := os.WriteFile(path, []byte("PK\x03\x04not-a-complete-zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertFileFormat(t, path, "zip", zipMediaType)
}

func officeZIPEntries(partName, contentType string) map[string][]byte {
	contentTypes := fmt.Sprintf(
		`<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="%s" ContentType="%s"/></Types>`,
		partName,
		contentType,
	)
	return map[string][]byte{
		"[Content_Types].xml": []byte(contentTypes),
		partName[1:]:          []byte("<main/>"),
	}
}

func createZIPWithEntries(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()
	ordered := make([]testZIPEntry, 0, len(entries))
	for name, contents := range entries {
		ordered = append(ordered, testZIPEntry{name: name, contents: contents})
	}
	createOrderedZIP(t, path, ordered)
}

type testZIPEntry struct {
	name     string
	contents []byte
}

func createOrderedZIP(t *testing.T, path string, entries []testZIPEntry) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, source := range entries {
		header := &zip.FileHeader{Name: source.name, Method: zip.Store}
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(source.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
