package localrepo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manuelkienlein/goarchive/internal/repository"
)

func TestStorePutOpenAndList(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	contents := "archive payload"
	wantHash := sha256.Sum256([]byte(contents))

	info, err := store.Put(context.Background(), repository.PutObject{
		Key:       "archives/2026/data/part-0001.zip",
		Body:      strings.NewReader(contents),
		Size:      int64(len(contents)),
		Checksums: map[string]string{"SHA256": hex.EncodeToString(wantHash[:])},
	})
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if info.Size != int64(len(contents)) || info.Checksums["sha256"] != hex.EncodeToString(wantHash[:]) {
		t.Errorf("Put() info = %#v", info)
	}

	reader, opened, err := store.Open(context.Background(), info.Key)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != contents || opened.Size != info.Size {
		t.Errorf("opened data = %q, info = %#v", data, opened)
	}

	objects, err := store.List(context.Background(), "archives/2026")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(objects) != 1 || objects[0].Key != info.Key {
		t.Errorf("List() = %#v", objects)
	}
	empty, err := store.List(context.Background(), "archives/other")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Errorf("List(other) = %#v, want empty", empty)
	}
}

func TestStoreRefusesToOverwriteImmutableObject(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	object := repository.PutObject{Key: "object.bin", Body: strings.NewReader("first"), Size: 5}
	if _, err := store.Put(context.Background(), object); err != nil {
		t.Fatal(err)
	}

	_, err = store.Put(context.Background(), repository.PutObject{Key: "object.bin", Body: strings.NewReader("second"), Size: 6})
	if !errors.Is(err, ErrObjectExists) {
		t.Fatalf("second Put() error = %v, want ErrObjectExists", err)
	}
	reader, _, err := store.Open(context.Background(), "object.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first" {
		t.Errorf("object was overwritten with %q", data)
	}
}

func TestStoreDeleteRemovesObjectAndEmptyDirectories(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	key := "archives/2026/08/archive/data/part-0001.zip"
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key:  key,
		Body: strings.NewReader("data"),
		Size: 4,
	}); err != nil {
		t.Fatal(err)
	}

	if err := store.Delete(context.Background(), key); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "archives")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty object directories were not pruned: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Errorf("repository root was deleted: %v", err)
	}
	if err := store.Delete(context.Background(), key); err == nil {
		t.Fatal("Delete() succeeded for a missing object")
	}
}

func TestStoreRejectsInvalidSizeAndChecksum(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}

	_, err = store.Put(context.Background(), repository.PutObject{
		Key:  "wrong-size.bin",
		Body: strings.NewReader("data"),
		Size: 100,
	})
	if err == nil {
		t.Fatal("Put() with wrong size succeeded")
	}
	_, err = store.Put(context.Background(), repository.PutObject{
		Key:       "wrong-hash.bin",
		Body:      strings.NewReader("data"),
		Size:      4,
		Checksums: map[string]string{"sha256": "wrong"},
	})
	if err == nil {
		t.Fatal("Put() with wrong checksum succeeded")
	}
	for _, name := range []string{"wrong-size.bin", "wrong-hash.bin"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("invalid object %q was published", name)
		}
	}
}

func TestStoreRejectsUnsafeKeys(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", ".", "../outside", "data/../../outside", "/absolute", "data\\object"} {
		_, err := store.Put(context.Background(), repository.PutObject{Key: key, Body: strings.NewReader(""), Size: 0})
		if err == nil {
			t.Errorf("Put(%q) error = nil, want unsafe-key error", key)
		}
	}
}

func TestStoreRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}

	_, err = store.Put(context.Background(), repository.PutObject{
		Key:  "linked/object.bin",
		Body: strings.NewReader("data"),
		Size: 4,
	})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Put() error = %v, want symlink error", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "object.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("object escaped repository through symlink")
	}
	if _, err := store.List(context.Background(), ""); err == nil {
		t.Fatal("List() accepted repository symlink")
	}
	if err := store.Delete(context.Background(), "linked/object.bin"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Delete() error = %v, want symlink error", err)
	}
}

func TestStoreHonorsCanceledContext(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = store.Put(ctx, repository.PutObject{Key: "object.bin", Body: strings.NewReader("data"), Size: 4})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Put() error = %v, want context.Canceled", err)
	}
}
