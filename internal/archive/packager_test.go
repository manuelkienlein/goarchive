package archive

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

func TestWritePartCompletesPackagingBeforeStoreReturns(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source.txt")
	payload := []byte("archive payload")
	if err := os.WriteFile(sourcePath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		t.Fatal(err)
	}

	store := &blockingPutStore{bodyRead: make(chan struct{}), release: make(chan struct{})}
	var mu sync.Mutex
	var events []progress.Event
	reporter := progress.ReporterFunc(func(event progress.Event) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	})
	value := manifest.Manifest{Entries: []manifest.Entry{{}}}
	result := make(chan error, 1)
	go func() {
		_, err := writePart(
			context.Background(),
			store,
			"archives/test",
			1,
			[]sourceFile{{
				localPath: sourcePath, archivePath: "source.txt", manifestIndex: 0,
				size: info.Size(), modifiedAt: info.ModTime(), mode: info.Mode(),
			}},
			&value,
			app.ArchiveRepository{Backend: "local", Format: "zip", Compression: "store"},
			reporter,
		)
		result <- err
	}()

	select {
	case <-store.bodyRead:
	case <-time.After(2 * time.Second):
		t.Fatal("store did not finish reading the ZIP stream")
	}
	mu.Lock()
	packagingDone := false
	localStoreDone := false
	for _, event := range events {
		if event.Phase == progress.PhasePackage && event.Done {
			packagingDone = true
		}
		if event.Phase == progress.PhaseUpload && event.Done {
			localStoreDone = true
		}
	}
	mu.Unlock()
	if !packagingDone {
		t.Fatal("packaging was not completed before the store returned")
	}
	if localStoreDone {
		t.Fatal("local store was reported as completed before it returned")
	}

	close(store.release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	for _, event := range events {
		if event.Phase == progress.PhaseUpload && event.Done {
			localStoreDone = true
			break
		}
	}
	mu.Unlock()
	if !localStoreDone {
		t.Fatal("successful local store did not report completion")
	}
}

type blockingPutStore struct {
	bodyRead chan struct{}
	release  chan struct{}
}

func (store *blockingPutStore) Put(ctx context.Context, object repository.PutObject) (repository.ObjectInfo, error) {
	data, err := io.ReadAll(object.Body)
	if err != nil {
		return repository.ObjectInfo{}, err
	}
	close(store.bodyRead)
	select {
	case <-ctx.Done():
		return repository.ObjectInfo{}, ctx.Err()
	case <-store.release:
	}
	return repository.ObjectInfo{Key: object.Key, Size: int64(len(data))}, nil
}

func (*blockingPutStore) Open(context.Context, string) (io.ReadCloser, repository.ObjectInfo, error) {
	return nil, repository.ObjectInfo{}, os.ErrNotExist
}

func (*blockingPutStore) List(context.Context, string) ([]repository.ObjectInfo, error) {
	return nil, nil
}

func (*blockingPutStore) Delete(context.Context, string) error {
	return nil
}
