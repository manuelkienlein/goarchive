package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

func TestArchiveLifecycleWithRemoteS3Store(t *testing.T) {
	remote := newRemoteMemoryStore(t, "s3-cold")
	workingDir := filepath.Join(t.TempDir(), "work")
	target := app.ArchiveRepository{
		Name: "s3-cold", Backend: "s3", Location: "s3://bucket/family",
		S3:         app.S3Repository{Bucket: "bucket", Prefix: "family"},
		WorkingDir: workingDir, Format: "zip", Compression: "deflate", CompressionLevel: 6, PartSize: "1MiB",
	}
	service := NewService()
	service.now = func() time.Time { return time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC) }
	service.openStore = func(context.Context, app.ArchiveRepository, progress.Reporter) (repository.Store, error) {
		return remote, nil
	}

	sourceRoot := t.TempDir()
	source := filepath.Join(sourceRoot, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "hello.txt"), []byte("remote archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(context.Background(), app.CreateArchiveRequest{
		Repository: target, Name: "remote", Paths: []string{source}, ToolVersion: "test",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(created.Artifacts) != 1 || created.Artifacts[0].Checksums["sha256"] == "" {
		t.Fatalf("created archive = %#v", created)
	}
	listed, err := service.List(context.Background(), target)
	if err != nil || len(listed) != 1 || listed[0].ArchiveID != created.ArchiveID {
		t.Fatalf("List() = %#v, %v", listed, err)
	}
	verified, err := service.Verify(context.Background(), app.VerifyArchiveRequest{Repository: target, ArchiveID: created.ArchiveID})
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if verified.Artifacts != 1 || verified.Files != 1 || verified.FileBytes != int64(len("remote archive")) {
		t.Errorf("Verify() = %#v", verified)
	}
	restoreTarget := filepath.Join(t.TempDir(), "restored")
	if err := service.Restore(context.Background(), app.RestoreArchiveRequest{
		Repository: target, ArchiveID: created.ArchiveID, TargetDir: restoreTarget, Verify: true,
	}); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	restored, err := os.ReadFile(filepath.Join(restoreTarget, "source", "hello.txt"))
	if err != nil || string(restored) != "remote archive" {
		t.Fatalf("restored contents = %q, %v", restored, err)
	}
	entries, err := os.ReadDir(workingDir)
	if err != nil || len(entries) != 0 {
		t.Errorf("temporary S3 downloads remain in working directory: %#v, %v", entries, err)
	}
	deleted, err := service.Delete(context.Background(), app.DeleteArchiveRequest{Repository: target, ArchiveID: created.ArchiveID})
	if err != nil || deleted.Artifacts != 1 {
		t.Fatalf("Delete() = %#v, %v", deleted, err)
	}
	objects, err := remote.List(context.Background(), "")
	if err != nil || len(objects) != 1 || objects[0].Key != "repository.json" {
		t.Errorf("objects after delete = %#v, %v", objects, err)
	}
}

type remoteMemoryStore struct {
	objects map[string][]byte
	times   map[string]time.Time
}

func newRemoteMemoryStore(t *testing.T, name string) *remoteMemoryStore {
	t.Helper()
	metadata := repository.Metadata{
		SchemaVersion: repository.CurrentMetadataVersion,
		ID:            "remote-id", Name: name, CreatedAt: time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC),
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	return &remoteMemoryStore{
		objects: map[string][]byte{"repository.json": data},
		times:   map[string]time.Time{"repository.json": metadata.CreatedAt},
	}
}

func (store *remoteMemoryStore) Put(ctx context.Context, object repository.PutObject) (repository.ObjectInfo, error) {
	if _, err := repository.ValidateKey(object.Key); err != nil {
		return repository.ObjectInfo{}, err
	}
	if _, exists := store.objects[object.Key]; exists {
		return repository.ObjectInfo{}, repository.ErrObjectExists
	}
	data, err := io.ReadAll(contextTestReader{ctx: ctx, reader: object.Body})
	if err != nil {
		return repository.ObjectInfo{}, err
	}
	if object.Size >= 0 && int64(len(data)) != object.Size {
		return repository.ObjectInfo{}, errors.New("size mismatch")
	}
	digest := sha256.Sum256(data)
	checksum := hex.EncodeToString(digest[:])
	for algorithm, expected := range object.Checksums {
		if strings.EqualFold(algorithm, "sha256") && !strings.EqualFold(expected, checksum) {
			return repository.ObjectInfo{}, errors.New("checksum mismatch")
		}
	}
	store.objects[object.Key] = append([]byte(nil), data...)
	store.times[object.Key] = time.Now()
	return repository.ObjectInfo{
		Key: object.Key, Size: int64(len(data)), ModifiedAt: store.times[object.Key],
		Checksums: map[string]string{"sha256": checksum},
	}, nil
}

func (store *remoteMemoryStore) Open(ctx context.Context, key string) (io.ReadCloser, repository.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, repository.ObjectInfo{}, err
	}
	data, exists := store.objects[key]
	if !exists {
		return nil, repository.ObjectInfo{}, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), repository.ObjectInfo{Key: key, Size: int64(len(data)), ModifiedAt: store.times[key]}, nil
}

func (store *remoteMemoryStore) List(ctx context.Context, prefix string) ([]repository.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []repository.ObjectInfo
	for key, data := range store.objects {
		if prefix == "" || key == prefix || strings.HasPrefix(key, strings.TrimSuffix(prefix, "/")+"/") {
			result = append(result, repository.ObjectInfo{Key: key, Size: int64(len(data)), ModifiedAt: store.times[key]})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result, nil
}

func (store *remoteMemoryStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := store.objects[key]; !exists {
		return os.ErrNotExist
	}
	delete(store.objects, key)
	delete(store.times, key)
	return nil
}

type contextTestReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader contextTestReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}
