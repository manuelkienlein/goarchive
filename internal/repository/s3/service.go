package s3repo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

const metadataKey = "repository.json"

type storeFactory func(context.Context, app.RepositoryRequest) (repository.Store, error)

type Service struct {
	open storeFactory
	now  func() time.Time
}

func NewService() *Service {
	return &Service{open: openRequestStore, now: time.Now}
}

func openRequestStore(ctx context.Context, request app.RepositoryRequest) (repository.Store, error) {
	return New(ctx, Config{
		Bucket:     request.S3.Bucket,
		Prefix:     request.S3.Prefix,
		Region:     request.S3.Region,
		Endpoint:   request.S3.Endpoint,
		PathStyle:  request.S3.PathStyle,
		WorkingDir: request.WorkingDir,
		Progress:   request.Progress,
	})
}

func (service *Service) Initialize(ctx context.Context, request app.RepositoryRequest) (repository.Metadata, error) {
	if err := validateRequest(request); err != nil {
		return repository.Metadata{}, err
	}
	store, err := service.open(ctx, request)
	if err != nil {
		return repository.Metadata{}, err
	}
	objects, err := store.List(ctx, "")
	if err != nil {
		return repository.Metadata{}, fmt.Errorf("check S3 repository destination: %w", err)
	}
	if len(objects) != 0 {
		return repository.Metadata{}, fmt.Errorf("S3 repository destination is not empty: found %d objects", len(objects))
	}
	id, err := randomID()
	if err != nil {
		return repository.Metadata{}, fmt.Errorf("create repository id: %w", err)
	}
	metadata := repository.Metadata{
		SchemaVersion: repository.CurrentMetadataVersion,
		ID:            id,
		Name:          request.Name,
		Description:   request.Description,
		CreatedAt:     service.now().UTC(),
	}
	data, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return repository.Metadata{}, fmt.Errorf("encode repository metadata: %w", err)
	}
	data = append(data, '\n')
	if _, err := store.Put(ctx, repository.PutObject{
		Key:         metadataKey,
		Body:        strings.NewReader(string(data)),
		Size:        int64(len(data)),
		ContentType: "application/json",
	}); err != nil {
		return repository.Metadata{}, fmt.Errorf("write repository metadata: %w", err)
	}
	return metadata, nil
}

func (service *Service) Check(ctx context.Context, request app.RepositoryRequest) (app.RepositoryStatus, error) {
	if err := validateRequest(request); err != nil {
		return app.RepositoryStatus{}, err
	}
	store, err := service.open(ctx, request)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	metadata, err := readMetadata(ctx, store)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	if metadata.Name != request.Name {
		return app.RepositoryStatus{}, fmt.Errorf("repository name is %q, configured as %q", metadata.Name, request.Name)
	}
	objects, err := store.List(ctx, "")
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	status := app.RepositoryStatus{Metadata: metadata}
	for _, object := range objects {
		if object.Key == metadataKey {
			continue
		}
		status.Objects++
		status.Bytes += object.Size
	}
	return status, nil
}

func (service *Service) Delete(ctx context.Context, request app.DeleteRepositoryRequest) (app.RepositoryStatus, error) {
	status, err := service.Check(ctx, request.Repository)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	if status.Objects != 0 && !request.Force {
		return app.RepositoryStatus{}, fmt.Errorf("repository contains %d objects; use --force to delete archived data", status.Objects)
	}
	store, err := service.open(ctx, request.Repository)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	objects, err := store.List(ctx, "")
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	tracker := progress.NewTracker(request.Repository.Progress, progress.PhaseDelete, request.Repository.Name, int64(len(objects)))
	for _, object := range objects {
		if object.Key == metadataKey {
			continue
		}
		if err := store.Delete(ctx, object.Key); err != nil {
			return app.RepositoryStatus{}, err
		}
		tracker.Add(1)
	}
	if err := store.Delete(ctx, metadataKey); err != nil {
		return app.RepositoryStatus{}, err
	}
	tracker.Add(1)
	tracker.Done()
	return status, nil
}

func validateRequest(request app.RepositoryRequest) error {
	if strings.TrimSpace(request.Name) == "" {
		return errors.New("repository name must not be empty")
	}
	if request.Backend != "s3" {
		return fmt.Errorf("S3 service cannot handle backend %q", request.Backend)
	}
	if strings.TrimSpace(request.S3.Bucket) == "" {
		return errors.New("S3 bucket must not be empty")
	}
	return nil
}

func readMetadata(ctx context.Context, store repository.Store) (repository.Metadata, error) {
	reader, info, err := store.Open(ctx, metadataKey)
	if err != nil {
		return repository.Metadata{}, fmt.Errorf("read repository metadata: %w", err)
	}
	defer reader.Close()
	if info.Size > 1024*1024 {
		return repository.Metadata{}, fmt.Errorf("repository metadata is too large: %d bytes", info.Size)
	}
	var metadata repository.Metadata
	decoder := json.NewDecoder(io.LimitReader(reader, 1024*1024+1))
	if err := decoder.Decode(&metadata); err != nil {
		return repository.Metadata{}, fmt.Errorf("decode repository metadata: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return repository.Metadata{}, errors.New("decode repository metadata: unexpected trailing JSON value")
		}
		return repository.Metadata{}, fmt.Errorf("decode repository metadata: %w", err)
	}
	if err := metadata.Validate(); err != nil {
		return repository.Metadata{}, fmt.Errorf("validate repository metadata: %w", err)
	}
	return metadata, nil
}

func randomID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}
