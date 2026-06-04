package inspection

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFormatSupportsBroadMagicAndStructuredTextTypes(t *testing.T) {
	pcx := make([]byte, 128)
	pcx[0], pcx[1], pcx[2], pcx[3] = 0x0a, 5, 1, 8
	pcx[8], pcx[10], pcx[65], pcx[66] = 1, 1, 1, 2
	tga := append(make([]byte, 32), []byte("TRUEVISION-XFILE.\x00")...)
	sgi := []byte{0x01, 0xda, 0x01, 0x01, 0x00, 0x03, 0x00, 0x01}
	sunRaster := []byte{0x59, 0xa6, 0x6a, 0x95, 0, 0, 0, 1}
	tests := []struct {
		name      string
		contents  []byte
		format    string
		mediaType string
	}{
		{name: "json", contents: []byte(`{"archive":true,"copies":2}`), format: "json", mediaType: "application/json"},
		{name: "html", contents: []byte("<!doctype html><html><title>Archive</title></html>"), format: "html", mediaType: "text/html"},
		{name: "python", contents: []byte("#!/usr/bin/env python3\nprint('archive')\n"), format: "py", mediaType: "text/x-python"},
		{name: "svg", contents: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"/></svg>`), format: "svg", mediaType: "image/svg+xml"},
		{name: "postscript", contents: []byte("%!PS-Adobe-3.0\n%%Pages: 1\n"), format: "ps", mediaType: "application/postscript"},
		{name: "jpeg-xl", contents: []byte{0xff, 0x0a, 0x01}, format: "jxl", mediaType: "image/jxl"},
		{name: "icon", contents: []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}, format: "ico", mediaType: "image/x-icon"},
		{name: "midi", contents: []byte("MThd\x00\x00\x00\x06\x00\x00"), format: "midi", mediaType: "audio/midi"},
		{name: "aiff", contents: []byte("FORM\x00\x00\x00\x08AIFFdata"), format: "aiff", mediaType: "audio/aiff"},
		{name: "woff2", contents: []byte("wOF2\x00\x01\x00\x00"), format: "woff2", mediaType: "font/woff2"},
		{name: "cabinet", contents: []byte("MSCF\x00\x00\x00\x00payload"), format: "cab", mediaType: "application/vnd.ms-cab-compressed"},
		{name: "rpm", contents: []byte{0xed, 0xab, 0xee, 0xdb, 0x03}, format: "rpm", mediaType: "application/x-rpm"},
		{name: "parquet", contents: []byte("PAR1payloadPAR1"), format: "parquet", mediaType: "application/vnd.apache.parquet"},
		{name: "cbor", contents: []byte{0xd9, 0xd9, 0xf7, 0xa1, 0x01, 0x02}, format: "cbor", mediaType: "application/cbor"},
		{name: "gltf-binary", contents: []byte("glTF\x02\x00\x00\x00payload"), format: "glb", mediaType: "model/gltf-binary"},
		{name: "pcap", contents: []byte{0xa1, 0xb2, 0xc3, 0xd4, 0x00}, format: "pcap", mediaType: "application/vnd.tcpdump.pcap"},
		{name: "photoshop", contents: []byte("8BPS\x00\x01payload"), format: "psd", mediaType: "image/vnd.adobe.photoshop"},
		{name: "pcx", contents: pcx, format: "pcx", mediaType: "image/x-pcx"},
		{name: "tga-2", contents: tga, format: "tga", mediaType: "image/x-tga"},
		{name: "sgi", contents: sgi, format: "sgi", mediaType: "image/x-sgi"},
		{name: "sun-raster", contents: sunRaster, format: "ras", mediaType: "image/x-sun-raster"},
		{name: "unknown-single-byte", contents: []byte{0x00}, format: "unknown", mediaType: unknownMediaType},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "deliberately-wrong.extension")
			if err := os.WriteFile(path, test.contents, 0o600); err != nil {
				t.Fatal(err)
			}
			assertFileFormat(t, path, test.format, test.mediaType)
		})
	}
}

func TestDetectFormatRejectsNonRegularFiles(t *testing.T) {
	if _, err := DetectFormat(t.TempDir()); err == nil {
		t.Fatal("DetectFormat(directory) error = nil, want regular-file error")
	}
}

func assertFileFormat(t *testing.T, path, format, mediaType string) {
	t.Helper()
	detected, err := DetectFormat(path)
	if err != nil {
		t.Fatalf("DetectFormat(%q) error = %v", path, err)
	}
	if detected.Format != format || detected.MediaType != mediaType {
		t.Errorf("DetectFormat(%q) = %#v, want format=%q mediaType=%q", path, detected, format, mediaType)
	}
}
