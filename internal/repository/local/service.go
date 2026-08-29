package localrepo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

const metadataKey = "repository.json"

type Service struct{}

func NewService() *Service {
	return &Service{}
}

func (*Service) Initialize(ctx context.Context, request app.RepositoryRequest) (repository.Metadata, error) {
	if err := validateRequest(request); err != nil {
		return repository.Metadata{}, err
	}
	if request.Backend != "local" {
		return repository.Metadata{}, fmt.Errorf("initialize backend %q: %w", request.Backend, app.ErrNotImplemented)
	}
	if err := ctx.Err(); err != nil {
		return repository.Metadata{}, err
	}

	if err := ensureEmptyDirectory(request.Location); err != nil {
		return repository.Metadata{}, err
	}
	store, err := NewStore(request.Location)
	if err != nil {
		return repository.Metadata{}, err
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
		CreatedAt:     time.Now().UTC(),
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

func (*Service) Check(ctx context.Context, request app.RepositoryRequest) (app.RepositoryStatus, error) {
	if err := validateRequest(request); err != nil {
		return app.RepositoryStatus{}, err
	}
	if request.Backend != "local" {
		return app.RepositoryStatus{}, fmt.Errorf("check backend %q: %w", request.Backend, app.ErrNotImplemented)
	}

	store, err := NewStore(request.Location)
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
	if err := validateRepositoryDeletionLocation(request.Repository.Location); err != nil {
		return app.RepositoryStatus{}, err
	}
	status, err := service.Check(ctx, request.Repository)
	if err != nil {
		return app.RepositoryStatus{}, err
	}
	if status.Objects != 0 && !request.Force {
		return app.RepositoryStatus{}, fmt.Errorf("repository contains %d objects; use --force to delete archived data", status.Objects)
	}

	store, err := NewStore(request.Repository.Location)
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
	if err := os.Remove(store.Root()); err != nil {
		return app.RepositoryStatus{}, fmt.Errorf("delete repository directory %q: %w", store.Root(), err)
	}
	tracker.Done()
	return status, nil
}

func validateRepositoryDeletionLocation(location string) error {
	absolute, err := filepath.Abs(location)
	if err != nil {
		return fmt.Errorf("resolve repository deletion target %q: %w", location, err)
	}
	clean := filepath.Clean(absolute)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = filepath.Clean(resolved)
	}
	if filepath.Dir(clean) == clean {
		return fmt.Errorf("refusing to delete filesystem root %q as a repository", clean)
	}
	if userHome, err := os.UserHomeDir(); err == nil {
		home, err := filepath.Abs(userHome)
		if err == nil && clean == filepath.Clean(home) {
			return fmt.Errorf("refusing to delete user home %q as a repository", clean)
		}
	}
	return nil
}

func validateRequest(request app.RepositoryRequest) error {
	if strings.TrimSpace(request.Name) == "" {
		return errors.New("repository name must not be empty")
	}
	if strings.TrimSpace(request.Backend) == "" {
		return errors.New("repository backend must not be empty")
	}
	if strings.TrimSpace(request.Location) == "" {
		return errors.New("repository location must not be empty")
	}
	return nil
}

func ensureEmptyDirectory(directory string) error {
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(directory, 0o750); err != nil {
			return fmt.Errorf("create repository directory %q: %w", directory, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect repository directory %q: %w", directory, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("repository directory %q must not be a symlink", directory)
	}
	if !info.IsDir() {
		return fmt.Errorf("repository location %q is not a directory", directory)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read repository directory %q: %w", directory, err)
	}
	if len(entries) != 0 {
		return fmt.Errorf("repository directory %q is not empty", directory)
	}
	return nil
}

func readMetadata(ctx context.Context, store *Store) (repository.Metadata, error) {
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
