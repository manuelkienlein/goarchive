package manager

import (
	"context"
	"strings"
	"testing"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

func TestServiceDispatchesLifecycleOperations(t *testing.T) {
	local := &fakeService{}
	remote := &fakeService{}
	service := &Service{local: local, s3: remote}
	ctx := context.Background()

	if _, err := service.Initialize(ctx, app.RepositoryRequest{Backend: "s3"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Check(ctx, app.RepositoryRequest{Backend: "local"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Delete(ctx, app.DeleteRepositoryRequest{Repository: app.RepositoryRequest{Backend: "s3"}}); err != nil {
		t.Fatal(err)
	}

	if local.checks != 1 || remote.initializations != 1 || remote.deletions != 1 {
		t.Errorf("dispatch counts: local=%#v remote=%#v", local, remote)
	}
}

func TestServiceRejectsUnknownBackend(t *testing.T) {
	service := &Service{local: &fakeService{}, s3: &fakeService{}}
	_, err := service.Check(context.Background(), app.RepositoryRequest{Backend: "ftp"})
	if err == nil || !strings.Contains(err.Error(), "unsupported repository backend") {
		t.Fatalf("Check() error = %v", err)
	}
}

type fakeService struct {
	initializations int
	checks          int
	deletions       int
}

func (service *fakeService) Initialize(context.Context, app.RepositoryRequest) (repository.Metadata, error) {
	service.initializations++
	return repository.Metadata{}, nil
}

func (service *fakeService) Check(context.Context, app.RepositoryRequest) (app.RepositoryStatus, error) {
	service.checks++
	return app.RepositoryStatus{}, nil
}

func (service *fakeService) Delete(context.Context, app.DeleteRepositoryRequest) (app.RepositoryStatus, error) {
	service.deletions++
	return app.RepositoryStatus{}, nil
}
