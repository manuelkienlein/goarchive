package inspection

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/manuelkienlein/goarchive/internal/app"
	internalprogress "github.com/manuelkienlein/goarchive/internal/progress"
)

func TestStatisticsCountsFilesExtensionsAndDuplicates(t *testing.T) {
	root := createTestTree(t)

	stats, err := New().Statistics(context.Background(), app.InspectRequest{
		Paths:     []string{root},
		Checksums: true,
	})
	if err != nil {
		t.Fatalf("Statistics() error = %v", err)
	}

	if stats.Files != 4 || stats.Directories != 2 || stats.Symlinks != 1 {
		t.Errorf("counts = files:%d directories:%d symlinks:%d", stats.Files, stats.Directories, stats.Symlinks)
	}
	if stats.Bytes != 21 {
		t.Errorf("Bytes = %d, want 21", stats.Bytes)
	}
	if stats.HashedFiles != 4 || stats.DuplicateFiles != 1 || stats.DuplicateBytes != 9 {
		t.Errorf("duplicate stats = hashed:%d files:%d bytes:%d", stats.HashedFiles, stats.DuplicateFiles, stats.DuplicateBytes)
	}
	if stats.ByExtension[".txt"].Files != 2 || stats.ByExtension[".txt"].Bytes != 18 {
		t.Errorf(".txt group = %#v", stats.ByExtension[".txt"])
	}
	if stats.ByExtension["<none>"].Files != 1 {
		t.Errorf("<none> group = %#v", stats.ByExtension["<none>"])
	}
}

func TestStatisticsDoesNotCountOverlappingInputsTwice(t *testing.T) {
	root := createTestTree(t)
	file := filepath.Join(root, "a.TXT")

	stats, err := New().Statistics(context.Background(), app.InspectRequest{
		Paths: []string{file, root, file},
	})
	if err != nil {
		t.Fatalf("Statistics() error = %v", err)
	}
	if stats.Files != 4 || stats.Bytes != 21 {
		t.Errorf("overlapping inputs counted twice: files=%d bytes=%d", stats.Files, stats.Bytes)
	}
}

func TestStatisticsFollowsSymlinksWithoutDirectoryCycles(t *testing.T) {
	root := createTestTree(t)
	if err := os.Symlink(root, filepath.Join(root, "sub", "back-to-root")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	stats, err := New().Statistics(context.Background(), app.InspectRequest{
		Paths:          []string{root},
		FollowSymlinks: true,
	})
	if err != nil {
		t.Fatalf("Statistics() error = %v", err)
	}
	if stats.Files != 5 || stats.Directories != 2 || stats.Symlinks != 2 {
		t.Errorf("counts = files:%d directories:%d symlinks:%d", stats.Files, stats.Directories, stats.Symlinks)
	}
}

func TestStatisticsHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := New().Statistics(ctx, app.InspectRequest{Paths: []string{t.TempDir()}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Statistics() error = %v, want context.Canceled", err)
	}
}

func TestStatisticsReportsMissingPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	_, err := New().Statistics(context.Background(), app.InspectRequest{Paths: []string{missing}})
	if err == nil {
		t.Fatal("Statistics() error = nil, want missing-path error")
	}
}

func TestFormatsDetectsContentInsteadOfExtension(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "photo.data"), []byte("\xff\xd8\xff\xe0jpeg"))
	writeTestFile(t, filepath.Join(root, "document.bin"), []byte("%PDF-1.7\n"))
	writeTestFile(t, filepath.Join(root, "notes.bin"), []byte("plain text\n"))
	writeTestFile(t, filepath.Join(root, "empty.bin"), nil)
	createDOCX(t, filepath.Join(root, "office.bin"))

	groups, err := New().Formats(context.Background(), app.InspectRequest{Paths: []string{root}})
	if err != nil {
		t.Fatalf("Formats() error = %v", err)
	}

	byFormat := make(map[string]app.FormatGroup)
	for _, group := range groups {
		byFormat[group.Format] = group
	}
	for format, mediaType := range map[string]string{
		"jpg":   "image/jpeg",
		"pdf":   "application/pdf",
		"txt":   "text/plain",
		"empty": "application/x-empty",
		"docx":  "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	} {
		if byFormat[format].MediaType != mediaType {
			t.Errorf("format %q = %#v, want media type %q", format, byFormat[format], mediaType)
		}
	}
}

func TestInspectionReportsScanningDetectionAndHashing(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "one.txt"), []byte("four"))
	writeTestFile(t, filepath.Join(root, "two.bin"), []byte{1, 2, 3})

	statisticsEvents := make(map[internalprogress.Phase]internalprogress.Event)
	statisticsReporter := internalprogress.ReporterFunc(func(event internalprogress.Event) {
		statisticsEvents[event.Phase] = event
	})
	if _, err := New().Statistics(context.Background(), app.InspectRequest{
		Paths:     []string{root},
		Checksums: true,
		Progress:  statisticsReporter,
	}); err != nil {
		t.Fatal(err)
	}
	assertProgressEvent(t, statisticsEvents[internalprogress.PhaseScan], 3, 0)
	assertProgressEvent(t, statisticsEvents[internalprogress.PhaseHash], 7, 0)

	formatEvents := make(map[internalprogress.Phase]internalprogress.Event)
	if _, err := New().Formats(context.Background(), app.InspectRequest{
		Paths: []string{root},
		Progress: internalprogress.ReporterFunc(func(event internalprogress.Event) {
			formatEvents[event.Phase] = event
		}),
	}); err != nil {
		t.Fatal(err)
	}
	assertProgressEvent(t, formatEvents[internalprogress.PhaseScan], 3, 0)
	assertProgressEvent(t, formatEvents[internalprogress.PhaseDetect], 2, 0)
}

func assertProgressEvent(t *testing.T, event internalprogress.Event, current, total int64) {
	t.Helper()
	if !event.Done || event.Current != current || event.Total != total {
		t.Errorf("progress event = %#v, want current=%d total=%d done", event, current, total)
	}
}

func TestFileExtensionRecognizesCompoundArchives(t *testing.T) {
	for input, want := range map[string]string{
		"BACKUP.TAR.GZ":   ".tar.gz",
		"archive.tar.zst": ".tar.zst",
		"README":          "<none>",
		"photo.JPEG":      ".jpeg",
	} {
		if got := fileExtension(input); got != want {
			t.Errorf("fileExtension(%q) = %q, want %q", input, got, want)
		}
	}
}

func createTestTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "a.TXT"), []byte("duplicate"))
	writeTestFile(t, filepath.Join(root, "b.txt"), []byte("duplicate"))
	writeTestFile(t, filepath.Join(root, "sub", "data.bin"), []byte{1, 2, 3})
	writeTestFile(t, filepath.Join(root, "README"), nil)
	if err := os.Symlink("a.TXT", filepath.Join(root, "link-to-a")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	return root
}

func writeTestFile(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}

func createDOCX(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, name := range []string{"[Content_Types].xml", "word/document.xml"} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte("<xml/>")); err != nil {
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
