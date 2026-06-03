package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"GoArchive/internal/app"
	"GoArchive/internal/manifest"
	"GoArchive/internal/repository"
	localrepo "GoArchive/internal/repository/local"
)

func TestServiceCreateAndListLocalArchive(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source")
	if err := os.MkdirAll(filepath.Join(source, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeArchiveTestFile(t, filepath.Join(source, "a.txt"), []byte("hello"))
	writeArchiveTestFile(t, filepath.Join(source, "sub", "b.bin"), []byte("world!"))
	hasSymlink := os.Symlink("a.txt", filepath.Join(source, "link-to-a")) == nil

	service := NewService()
	service.now = func() time.Time {
		return time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	}
	created, err := service.Create(context.Background(), app.CreateArchiveRequest{
		Repository:  target,
		Name:        "snapshot",
		Paths:       []string{source},
		ToolVersion: "test",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := created.Validate(); err != nil {
		t.Fatalf("created manifest is invalid: %v", err)
	}
	if created.Name != "snapshot" || created.Repository != target.Name || created.Tool.Version != "test" {
		t.Errorf("manifest identity = %#v", created)
	}
	if created.Statistics.Files != 2 || created.Statistics.Directories != 3 || created.Statistics.Bytes != 11 {
		t.Errorf("statistics = %#v", created.Statistics)
	}
	if hasSymlink && created.Statistics.Symlinks != 1 {
		t.Errorf("Symlinks = %d, want 1", created.Statistics.Symlinks)
	}
	if len(created.Artifacts) != 2 {
		t.Fatalf("Artifacts = %d, want 2", len(created.Artifacts))
	}
	for _, artifact := range created.Artifacts {
		if artifact.Checksums["sha256"] == "" || artifact.Size == 0 {
			t.Errorf("artifact metadata = %#v", artifact)
		}
	}
	for _, entry := range created.Entries {
		if entry.Type == manifest.EntryTypeFile && entry.Checksums["sha256"] == "" {
			t.Errorf("file entry has no checksum: %#v", entry)
		}
	}

	store, err := localrepo.NewStore(repositoryRoot)
	if err != nil {
		t.Fatal(err)
	}
	objects, err := store.List(context.Background(), "archives")
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 3 {
		t.Fatalf("archive objects = %#v, want two parts and a manifest", objects)
	}
	manifestKey := findObjectKey(t, objects, "manifest.json")
	storedManifest := readStoredManifest(t, store, manifestKey)
	if storedManifest.ArchiveID != created.ArchiveID || len(storedManifest.Entries) != len(created.Entries) {
		t.Errorf("stored manifest does not match returned manifest")
	}

	archivePrefix := path.Dir(manifestKey)
	zipContents := make(map[string]string)
	for _, artifact := range created.Artifacts {
		objectPath := filepath.Join(repositoryRoot, filepath.FromSlash(path.Join(archivePrefix, artifact.Key)))
		readZIPContents(t, objectPath, zipContents)
	}
	sourcePrefix := filepath.Base(source)
	if zipContents[path.Join(sourcePrefix, "a.txt")] != "hello" || zipContents[path.Join(sourcePrefix, "sub/b.bin")] != "world!" {
		t.Errorf("ZIP contents = %#v", zipContents)
	}
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key:  "archives/2026/08/incomplete/data/part-0001.zip",
		Body: strings.NewReader("orphan"),
		Size: 6,
	}); err != nil {
		t.Fatal(err)
	}

	archives, err := service.List(context.Background(), target)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(archives) != 1 || archives[0].ArchiveID != created.ArchiveID {
		t.Errorf("List() = %#v", archives)
	}
}

func TestServiceCreatesManifestForEmptyDirectory(t *testing.T) {
	base := t.TempDir()
	target := initializeArchiveRepository(t, filepath.Join(base, "repository"))
	source := filepath.Join(base, "empty-source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}

	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(created.Artifacts) != 0 || created.Statistics.Directories != 1 || created.Statistics.Files != 0 {
		t.Errorf("empty directory manifest = %#v", created)
	}
}

func TestServiceRejectsOverlappingSources(t *testing.T) {
	base := t.TempDir()
	target := initializeArchiveRepository(t, filepath.Join(base, "repository"))
	source := filepath.Join(base, "source")
	writeArchiveTestFile(t, filepath.Join(source, "file.txt"), []byte("data"))

	_, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source, filepath.Join(source, "file.txt")},
	})
	if err == nil || !strings.Contains(err.Error(), "overlaps source") {
		t.Fatalf("Create() error = %v, want overlapping-source error", err)
	}
}

func TestServiceRejectsRepositoryAsSource(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)

	_, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{base},
	})
	if err == nil || !strings.Contains(err.Error(), "overlaps repository root") {
		t.Fatalf("Create() error = %v, want repository-overlap error", err)
	}
}

func TestServiceRequiresInitializedRepository(t *testing.T) {
	repositoryRoot := filepath.Join(t.TempDir(), "missing")
	target := app.ArchiveRepository{
		Name: "local-main", Backend: "local", Location: repositoryRoot,
		Format: "zip", Compression: "deflate", CompressionLevel: 6, PartSize: "1MiB",
	}
	_, err := NewService().Create(context.Background(), app.CreateArchiveRequest{Repository: target, Paths: []string{t.TempDir()}})
	if err == nil {
		t.Fatal("Create() error = nil for uninitialized repository")
	}
}

func TestServiceRejectsUnsupportedBackend(t *testing.T) {
	target := app.ArchiveRepository{
		Name: "remote", Backend: "s3", Location: "s3://bucket/prefix",
		Format: "zip", Compression: "deflate", CompressionLevel: 6, PartSize: "1MiB",
	}
	_, err := NewService().Create(context.Background(), app.CreateArchiveRequest{Repository: target, Paths: []string{"source"}})
	if !errors.Is(err, app.ErrNotImplemented) {
		t.Fatalf("Create() error = %v, want ErrNotImplemented", err)
	}
}

func TestParseByteSize(t *testing.T) {
	for input, want := range map[string]int64{
		"1B":     1,
		"1 KiB":  1024,
		"1.5MiB": 1572864,
		"2GB":    2000000000,
	} {
		got, err := parseByteSize(input)
		if err != nil || got != want {
			t.Errorf("parseByteSize(%q) = %d, %v; want %d", input, got, err, want)
		}
	}
	for _, input := range []string{"", "0B", "-1MiB", "many"} {
		if _, err := parseByteSize(input); err == nil {
			t.Errorf("parseByteSize(%q) succeeded", input)
		}
	}
}

func initializeArchiveRepository(t *testing.T, location string) app.ArchiveRepository {
	t.Helper()
	request := app.RepositoryRequest{Name: "local-main", Backend: "local", Location: location}
	if _, err := localrepo.NewService().Initialize(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	return app.ArchiveRepository{
		Name:             request.Name,
		Backend:          request.Backend,
		Location:         request.Location,
		Format:           "zip",
		Compression:      "deflate",
		CompressionLevel: 6,
		PartSize:         "5B",
	}
}

func writeArchiveTestFile(t *testing.T, filePath string, contents []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}

func findObjectKey(t *testing.T, objects []repository.ObjectInfo, base string) string {
	t.Helper()
	for _, object := range objects {
		if path.Base(object.Key) == base {
			return object.Key
		}
	}
	t.Fatalf("object %q not found in %#v", base, objects)
	return ""
}

func readStoredManifest(t *testing.T, store *localrepo.Store, key string) manifest.Manifest {
	t.Helper()
	reader, _, err := store.Open(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var value manifest.Manifest
	if err := json.NewDecoder(reader).Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func readZIPContents(t *testing.T, filePath string, result map[string]string) {
	t.Helper()
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range reader.File {
		entry, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		contents, err := io.ReadAll(entry)
		entry.Close()
		if err != nil {
			t.Fatal(err)
		}
		result[file.Name] = string(contents)
	}
}
