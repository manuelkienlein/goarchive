package s3repo

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

func TestServiceInitializeCheckAndDelete(t *testing.T) {
	api := newFakeClient()
	store := testStore(t, api, options{
		partSize:           minimumMultipartPartSize,
		multipartThreshold: 1024,
		maxPartAttempts:    1,
		sleep:              noSleep,
	})
	service := &Service{
		open: func(context.Context, app.RepositoryRequest) (repository.Store, error) { return store, nil },
		now:  func() time.Time { return time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC) },
	}
	request := app.RepositoryRequest{
		Name: "s3-cold", Backend: "s3", Location: "s3://bucket/family",
		S3: app.S3Repository{Bucket: "bucket", Prefix: "family"},
	}

	metadata, err := service.Initialize(context.Background(), request)
	if err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if metadata.Name != request.Name || metadata.ID == "" || metadata.CreatedAt.IsZero() {
		t.Errorf("metadata = %#v", metadata)
	}
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "archives/data.bin", Body: strings.NewReader("data"), Size: 4,
	}); err != nil {
		t.Fatal(err)
	}
	status, err := service.Check(context.Background(), request)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if status.Metadata.ID != metadata.ID || status.Objects != 1 || status.Bytes != 4 {
		t.Errorf("status = %#v", status)
	}
	if _, err := service.Delete(context.Background(), app.DeleteRepositoryRequest{Repository: request}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("Delete() error = %v, want force error", err)
	}
	deleted, err := service.Delete(context.Background(), app.DeleteRepositoryRequest{Repository: request, Force: true})
	if err != nil {
		t.Fatalf("Delete(force) error = %v", err)
	}
	if deleted.Objects != 1 || len(api.objects) != 0 {
		t.Errorf("Delete(force) = %#v, remaining=%#v", deleted, api.objects)
	}
}

func TestServiceInitializeRequiresEmptyPrefix(t *testing.T) {
	api := newFakeClient()
	store := testStore(t, api, options{
		partSize: minimumMultipartPartSize, multipartThreshold: 1024, maxPartAttempts: 1, sleep: noSleep,
	})
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "existing", Body: strings.NewReader("data"), Size: 4,
	}); err != nil {
		t.Fatal(err)
	}
	service := &Service{
		open: func(context.Context, app.RepositoryRequest) (repository.Store, error) { return store, nil }, now: time.Now,
	}
	_, err := service.Initialize(context.Background(), app.RepositoryRequest{
		Name: "s3-cold", Backend: "s3", S3: app.S3Repository{Bucket: "bucket"},
	})
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("Initialize() error = %v, want non-empty error", err)
	}
}

func TestServiceRejectsWrongBackend(t *testing.T) {
	_, err := NewService().Initialize(context.Background(), app.RepositoryRequest{Name: "local", Backend: "local"})
	if err == nil || errors.Is(err, app.ErrNotImplemented) {
		t.Fatalf("Initialize() error = %v", err)
	}
}
