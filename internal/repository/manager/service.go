// Package manager dispatches repository lifecycle operations to the selected
// storage backend.
package manager

import (
	"context"
	"fmt"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/repository"
	localrepo "github.com/manuelkienlein/goarchive/internal/repository/local"
	s3repo "github.com/manuelkienlein/goarchive/internal/repository/s3"
)

type Service struct {
	local app.RepositoryService
	s3    app.RepositoryService
}

func NewService() *Service {
	return &Service{local: localrepo.NewService(), s3: s3repo.NewService()}
}

func (service *Service) Initialize(ctx context.Context, request app.RepositoryRequest) (repository.Metadata, error) {
	selected, err := service.backend(request.Backend)
	if err != nil {
		return repository.Metadata{}, err
	}
	return selected.Initialize(ctx, request)
}

func (service *Service) Check(ctx context.Context, request app.RepositoryRequest) (app.RepositoryStatus, error) {
	selected, err := service.backend(request.Backend)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	return selected.Check(ctx, request)
}

func (service *Service) Delete(ctx context.Context, request app.DeleteRepositoryRequest) (app.RepositoryStatus, error) {
	selected, err := service.backend(request.Repository.Backend)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	return selected.Delete(ctx, request)
}

func (service *Service) backend(name string) (app.RepositoryService, error) {
	switch name {
	case "local":
		return service.local, nil
	case "s3":
		return service.s3, nil
	default:
		return nil, fmt.Errorf("unsupported repository backend %q", name)
	}
}
