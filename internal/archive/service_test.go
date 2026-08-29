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

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
	localrepo "github.com/manuelkienlein/goarchive/internal/repository/local"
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
	var progressEvents []progress.Event
	reporter := progress.ReporterFunc(func(event progress.Event) {
		progressEvents = append(progressEvents, event)
	})
	service.now = func() time.Time {
		return time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	}
	created, err := service.Create(context.Background(), app.CreateArchiveRequest{
		Repository:  target,
		Name:        "snapshot",
		Paths:       []string{source},
		ToolVersion: "test",
		Progress:    reporter,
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
	artifactKeys := make(map[string]struct{}, len(created.Artifacts))
	for _, artifact := range created.Artifacts {
		artifactKeys[artifact.Key] = struct{}{}
	}
	for _, entry := range created.Entries {
		if entry.Type != manifest.EntryTypeFile {
			continue
		}
		if entry.Checksums["sha256"] == "" {
			t.Errorf("file entry has no checksum: %#v", entry)
		}
		if _, exists := artifactKeys[entry.Artifact]; !exists || entry.ArtifactPath == "" {
			t.Errorf("file entry has invalid artifact location: %#v", entry)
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
	zipContentsByArtifact := make(map[string]map[string]string)
	for _, artifact := range created.Artifacts {
		objectPath := filepath.Join(repositoryRoot, filepath.FromSlash(path.Join(archivePrefix, artifact.Key)))
		contents := make(map[string]string)
		readZIPContents(t, objectPath, contents)
		zipContentsByArtifact[artifact.Key] = contents
		for name, contents := range contents {
			zipContents[name] = contents
		}
	}
	for _, entry := range created.Entries {
		if entry.Type != manifest.EntryTypeFile {
			continue
		}
		if _, exists := zipContentsByArtifact[entry.Artifact][entry.ArtifactPath]; !exists {
			t.Errorf("manifest location %s:%s does not exist", entry.Artifact, entry.ArtifactPath)
		}
	}
	sourcePrefix := filepath.Base(source)
	if zipContents[path.Join(sourcePrefix, "a.txt")] != "hello" || zipContents[path.Join(sourcePrefix, "sub/b.bin")] != "world!" {
		t.Errorf("ZIP contents = %#v", zipContents)
	}
	verified, err := service.Verify(context.Background(), app.VerifyArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
		Progress:   reporter,
	})
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if verified.Artifacts != 2 || verified.Files != 2 || verified.FileBytes != 11 || verified.ArtifactBytes == 0 {
		t.Errorf("Verify() result = %#v", verified)
	}
	for _, phase := range []progress.Phase{progress.PhaseInventory, progress.PhasePackage, progress.PhaseUpload, progress.PhaseVerify} {
		found := false
		for _, event := range progressEvents {
			if event.Phase == phase && event.Done {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("progress events %#v contain no completed %s phase", progressEvents, phase)
		}
	}
	artifactsOnly, err := service.Verify(context.Background(), app.VerifyArchiveRequest{
		Repository:    target,
		ArchiveID:     created.ArchiveID,
		ArtifactsOnly: true,
	})
	if err != nil {
		t.Fatalf("Verify(artifacts only) error = %v", err)
	}
	if artifactsOnly.Artifacts != 2 || artifactsOnly.Files != 0 {
		t.Errorf("Verify(artifacts only) result = %#v", artifactsOnly)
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

func TestServiceVerifyDetectsTamperedArtifact(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source.txt")
	writeArchiveTestFile(t, source, []byte("original contents"))

	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatal(err)
	}
	artifactPath := storedArtifactPath(repositoryRoot, created, created.Artifacts[0].Key)
	data, err := os.ReadFile(artifactPath)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 0xff
	if err := os.WriteFile(artifactPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = NewService().Verify(context.Background(), app.VerifyArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
	})
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("Verify() error = %v, want checksum error", err)
	}
}

func TestServiceDeleteLocalArchive(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source")
	writeArchiveTestFile(t, filepath.Join(source, "one.txt"), []byte("first"))
	writeArchiveTestFile(t, filepath.Join(source, "two.txt"), []byte("second"))

	service := NewService()
	created, err := service.Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := service.Delete(context.Background(), app.DeleteArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
	})
	if err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if deleted.Artifacts != int64(len(created.Artifacts)) || deleted.ArtifactBytes == 0 {
		t.Errorf("Delete() result = %#v", deleted)
	}
	archives, err := service.List(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 0 {
		t.Errorf("List() after delete = %#v", archives)
	}
	if _, err := os.Stat(filepath.Join(repositoryRoot, "repository.json")); err != nil {
		t.Errorf("repository metadata was deleted: %v", err)
	}
}

func TestServiceInterruptedCreateDoesNotPublishManifest(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source")
	writeArchiveTestFile(t, filepath.Join(source, "one.txt"), []byte("first"))
	writeArchiveTestFile(t, filepath.Join(source, "two.txt"), []byte("second"))

	interrupted := errors.New("simulated interruption")
	service := NewService()
	service.afterArtifact = func(part int) error {
		if part == 1 {
			return interrupted
		}
		return nil
	}
	_, err := service.Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if !errors.Is(err, interrupted) {
		t.Fatalf("Create() error = %v, want simulated interruption", err)
	}

	store, err := localrepo.NewStore(repositoryRoot)
	if err != nil {
		t.Fatal(err)
	}
	objects, err := store.List(context.Background(), "archives")
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 1 || path.Base(objects[0].Key) != "part-0001.zip" {
		t.Errorf("objects after interruption = %#v, want one unpublished part", objects)
	}
	archives, err := NewService().List(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 0 {
		t.Errorf("List() published interrupted archive = %#v", archives)
	}
}

func TestServiceRestoreRejectsPathTraversalInStoredManifest(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source.txt")
	writeArchiveTestFile(t, source, []byte("contents"))

	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatal(err)
	}
	for index := range created.Entries {
		if created.Entries[index].Type == manifest.EntryTypeFile {
			created.Entries[index].Path = "../escaped.txt"
		}
	}
	overwriteStoredManifest(t, repositoryRoot, created)

	err = NewService().Restore(context.Background(), app.RestoreArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
		TargetDir:  filepath.Join(base, "restore"),
		Verify:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "unsafe archive path") {
		t.Fatalf("Restore() error = %v, want unsafe path error", err)
	}
	if _, err := os.Stat(filepath.Join(base, "escaped.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restore wrote outside target for a malicious manifest")
	}
}

func TestServiceVerifyUsesManifestArtifactLocation(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source.txt")
	writeArchiveTestFile(t, source, []byte("contents"))

	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatal(err)
	}
	for index := range created.Entries {
		if created.Entries[index].Type == manifest.EntryTypeFile {
			created.Entries[index].ArtifactPath = "different-name.txt"
		}
	}
	overwriteStoredManifest(t, repositoryRoot, created)

	_, err = NewService().Verify(context.Background(), app.VerifyArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
	})
	if err == nil || !strings.Contains(err.Error(), "unexpected ZIP entry") {
		t.Fatalf("Verify() error = %v, want artifact mapping error", err)
	}
}

func TestServiceVerifySupportsLegacyManifestWithoutArtifactLocation(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source.txt")
	writeArchiveTestFile(t, source, []byte("legacy contents"))

	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatal(err)
	}
	created.SchemaVersion = manifest.LegacySchemaVersion
	for index := range created.Entries {
		created.Entries[index].Artifact = ""
		created.Entries[index].ArtifactPath = ""
	}
	overwriteStoredManifest(t, repositoryRoot, created)

	verified, err := NewService().Verify(context.Background(), app.VerifyArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
	})
	if err != nil {
		t.Fatalf("Verify() error = %v for legacy manifest", err)
	}
	if verified.Files != 1 || verified.Artifacts != 1 {
		t.Errorf("Verify() result = %#v", verified)
	}
}

func TestServiceRestoreFilesDirectoriesAndSymlinks(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source")
	if err := os.MkdirAll(filepath.Join(source, "empty"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeArchiveTestFile(t, filepath.Join(source, "nested", "file.txt"), []byte("restored data"))
	hasSymlink := os.Symlink("nested/file.txt", filepath.Join(source, "link")) == nil

	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{
		Repository: target,
		Paths:      []string{source},
	})
	if err != nil {
		t.Fatal(err)
	}
	restoreRoot := filepath.Join(base, "restored")
	request := app.RestoreArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
		TargetDir:  restoreRoot,
		Verify:     true,
	}
	service := NewService()
	if err := service.Restore(context.Background(), request); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}

	restoredSource := filepath.Join(restoreRoot, filepath.Base(source))
	data, err := os.ReadFile(filepath.Join(restoredSource, "nested", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "restored data" {
		t.Errorf("restored contents = %q", data)
	}
	if info, err := os.Stat(filepath.Join(restoredSource, "empty")); err != nil || !info.IsDir() {
		t.Errorf("empty directory was not restored: %v", err)
	}
	if hasSymlink {
		info, err := os.Lstat(filepath.Join(restoredSource, "link"))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("symlink was not restored: %v", err)
		}
	}

	if err := service.Restore(context.Background(), request); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second Restore() error = %v, want existing-target error", err)
	}
	if err := os.WriteFile(filepath.Join(restoredSource, "nested", "file.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	request.Overwrite = true
	if err := service.Restore(context.Background(), request); err != nil {
		t.Fatalf("Restore(overwrite) error = %v", err)
	}
	data, err = os.ReadFile(filepath.Join(restoredSource, "nested", "file.txt"))
	if err != nil || string(data) != "restored data" {
		t.Errorf("overwrite contents = %q, error = %v", data, err)
	}
}

func TestServiceRestoreRejectsSymlinkInTargetPath(t *testing.T) {
	base := t.TempDir()
	target := initializeArchiveRepository(t, filepath.Join(base, "repository"))
	source := filepath.Join(base, "source")
	writeArchiveTestFile(t, filepath.Join(source, "file.txt"), []byte("data"))
	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{Repository: target, Paths: []string{source}})
	if err != nil {
		t.Fatal(err)
	}

	restoreRoot := filepath.Join(base, "restore")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(restoreRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(restoreRoot, filepath.Base(source))); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	err = NewService().Restore(context.Background(), app.RestoreArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
		TargetDir:  restoreRoot,
		Verify:     true,
		Overwrite:  true,
	})
	if err == nil || !strings.Contains(err.Error(), "non-directory") {
		t.Fatalf("Restore() error = %v, want symlink conflict", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "file.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restore escaped through target symlink")
	}
}

func TestServiceRestoreRejectsRepositoryTarget(t *testing.T) {
	base := t.TempDir()
	repositoryRoot := filepath.Join(base, "repository")
	target := initializeArchiveRepository(t, repositoryRoot)
	source := filepath.Join(base, "source.txt")
	writeArchiveTestFile(t, source, []byte("data"))
	created, err := NewService().Create(context.Background(), app.CreateArchiveRequest{Repository: target, Paths: []string{source}})
	if err != nil {
		t.Fatal(err)
	}

	err = NewService().Restore(context.Background(), app.RestoreArchiveRequest{
		Repository: target,
		ArchiveID:  created.ArchiveID,
		TargetDir:  filepath.Join(repositoryRoot, "restore"),
		Verify:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "overlaps repository root") {
		t.Fatalf("Restore() error = %v, want repository overlap", err)
	}
}

func TestServiceVerifyRejectsInvalidArchiveID(t *testing.T) {
	target := app.ArchiveRepository{Name: "local-main", Backend: "local", Location: t.TempDir(), Format: "zip"}
	_, err := NewService().Verify(context.Background(), app.VerifyArchiveRequest{
		Repository: target,
		ArchiveID:  "../../outside",
	})
	if err == nil || !strings.Contains(err.Error(), "invalid archive id") {
		t.Fatalf("Verify() error = %v, want invalid id", err)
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
		Name: "remote", Backend: "ftp", Location: "ftp://example/prefix",
		Format: "zip", Compression: "deflate", CompressionLevel: 6, PartSize: "1MiB",
	}
	_, err := NewService().Create(context.Background(), app.CreateArchiveRequest{Repository: target, Paths: []string{"source"}})
	if err == nil || !strings.Contains(err.Error(), "unsupported repository backend") {
		t.Fatalf("Create() error = %v, want unsupported-backend error", err)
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

func storedArtifactPath(repositoryRoot string, value manifest.Manifest, artifactKey string) string {
	prefix := path.Join("archives", value.CreatedAt.Format("2006"), value.CreatedAt.Format("01"), value.ArchiveID)
	return filepath.Join(repositoryRoot, filepath.FromSlash(path.Join(prefix, artifactKey)))
}

func overwriteStoredManifest(t *testing.T, repositoryRoot string, value manifest.Manifest) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	prefix := path.Join("archives", value.CreatedAt.Format("2006"), value.CreatedAt.Format("01"), value.ArchiveID)
	manifestPath := filepath.Join(repositoryRoot, filepath.FromSlash(path.Join(prefix, "manifest.json")))
	if err := os.WriteFile(manifestPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
