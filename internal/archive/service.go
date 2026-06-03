// Package archive implements local archive creation and discovery.
package archive

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"GoArchive/internal/app"
	"GoArchive/internal/manifest"
	"GoArchive/internal/repository"
	localrepo "GoArchive/internal/repository/local"
)

const maxManifestReadSize = 64 * 1024 * 1024

var archiveIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}$`)

type Service struct {
	now           func() time.Time
	afterArtifact func(int) error
}

func NewService() *Service {
	return &Service{now: time.Now}
}

func (s *Service) Create(ctx context.Context, request app.CreateArchiveRequest) (manifest.Manifest, error) {
	if err := validateArchiveRepository(request.Repository); err != nil {
		return manifest.Manifest{}, err
	}
	if len(request.Paths) == 0 {
		return manifest.Manifest{}, errors.New("at least one source path is required")
	}
	if request.Repository.Backend != "local" {
		return manifest.Manifest{}, fmt.Errorf("create archive using backend %q: %w", request.Repository.Backend, app.ErrNotImplemented)
	}
	if request.Repository.Format != "zip" {
		return manifest.Manifest{}, fmt.Errorf("archive format %q: %w", request.Repository.Format, app.ErrNotImplemented)
	}

	if _, err := localrepo.NewService().Check(ctx, repositoryRequest(request.Repository)); err != nil {
		return manifest.Manifest{}, fmt.Errorf("check repository before archive creation: %w", err)
	}
	store, err := localrepo.NewStore(request.Repository.Location)
	if err != nil {
		return manifest.Manifest{}, err
	}
	partSize, err := parseByteSize(request.Repository.PartSize)
	if err != nil {
		return manifest.Manifest{}, fmt.Errorf("parse part_size: %w", err)
	}

	inventory, err := inventorySources(ctx, request.Paths, store.Root())
	if err != nil {
		return manifest.Manifest{}, err
	}
	createdAt := s.now().UTC()
	archiveID, err := newArchiveID(createdAt)
	if err != nil {
		return manifest.Manifest{}, fmt.Errorf("create archive id: %w", err)
	}
	toolVersion := request.ToolVersion
	if toolVersion == "" {
		toolVersion = "unknown"
	}
	result := manifest.Manifest{
		SchemaVersion: manifest.CurrentSchemaVersion,
		ArchiveID:     archiveID,
		Name:          request.Name,
		Repository:    request.Repository.Name,
		CreatedAt:     createdAt,
		Tool:          manifest.Tool{Name: "goarchive", Version: toolVersion},
		Sources:       inventory.sources,
		Entries:       inventory.entries,
		Statistics:    inventory.statistics,
	}

	archivePrefix := path.Join("archives", createdAt.Format("2006"), createdAt.Format("01"), archiveID)
	parts := groupFiles(inventory.files, partSize)
	for index, files := range parts {
		artifact, err := writePart(ctx, store, archivePrefix, index+1, files, &result, request.Repository)
		if err != nil {
			return manifest.Manifest{}, err
		}
		result.Artifacts = append(result.Artifacts, artifact)
		if s.afterArtifact != nil {
			if err := s.afterArtifact(index + 1); err != nil {
				return manifest.Manifest{}, fmt.Errorf("after artifact %d: %w", index+1, err)
			}
		}
	}
	if err := result.Validate(); err != nil {
		return manifest.Manifest{}, fmt.Errorf("validate generated manifest: %w", err)
	}
	if err := publishManifest(ctx, store, archivePrefix, result); err != nil {
		return manifest.Manifest{}, err
	}
	return result, nil
}

func (*Service) List(ctx context.Context, target app.ArchiveRepository) ([]manifest.Manifest, error) {
	if err := validateArchiveRepository(target); err != nil {
		return nil, err
	}
	if target.Backend != "local" {
		return nil, fmt.Errorf("list archives using backend %q: %w", target.Backend, app.ErrNotImplemented)
	}
	if _, err := localrepo.NewService().Check(ctx, repositoryRequest(target)); err != nil {
		return nil, fmt.Errorf("check repository before listing archives: %w", err)
	}
	store, err := localrepo.NewStore(target.Location)
	if err != nil {
		return nil, err
	}
	objects, err := store.List(ctx, "archives")
	if err != nil {
		return nil, err
	}

	var archives []manifest.Manifest
	for _, object := range objects {
		if path.Base(object.Key) != "manifest.json" {
			continue
		}
		value, err := readManifest(ctx, store, object.Key)
		if err != nil {
			return nil, err
		}
		if value.Repository != target.Name {
			return nil, fmt.Errorf("manifest %q belongs to repository %q, expected %q", object.Key, value.Repository, target.Name)
		}
		archives = append(archives, value)
	}
	sort.Slice(archives, func(i, j int) bool { return archives[i].CreatedAt.Before(archives[j].CreatedAt) })
	return archives, nil
}

func (*Service) Delete(ctx context.Context, request app.DeleteArchiveRequest) (app.DeleteArchiveResult, error) {
	value, archivePrefix, store, err := loadArchive(ctx, request.Repository, request.ArchiveID)
	if err != nil {
		return app.DeleteArchiveResult{}, err
	}
	if err := verifyObjectLayout(ctx, store, archivePrefix, value); err != nil {
		return app.DeleteArchiveResult{}, err
	}

	result := app.DeleteArchiveResult{Artifacts: int64(len(value.Artifacts))}
	for _, artifact := range value.Artifacts {
		result.ArtifactBytes += artifact.Size
	}

	// Removing the manifest first unpublishes the archive before its data parts
	// disappear. A failed cleanup can leave orphaned parts, but never a listed
	// archive that appears complete while its data is already missing.
	if err := store.Delete(ctx, path.Join(archivePrefix, "manifest.json")); err != nil {
		return app.DeleteArchiveResult{}, fmt.Errorf("delete archive manifest: %w", err)
	}
	for _, artifact := range value.Artifacts {
		if err := store.Delete(ctx, path.Join(archivePrefix, artifact.Key)); err != nil {
			return app.DeleteArchiveResult{}, fmt.Errorf("archive %q was unpublished but deleting artifact %q failed: %w", request.ArchiveID, artifact.Key, err)
		}
	}
	return result, nil
}

func validateArchiveRepository(target app.ArchiveRepository) error {
	if strings.TrimSpace(target.Name) == "" {
		return errors.New("repository name must not be empty")
	}
	if strings.TrimSpace(target.Backend) == "" {
		return errors.New("repository backend must not be empty")
	}
	if strings.TrimSpace(target.Location) == "" {
		return errors.New("repository location must not be empty")
	}
	if strings.TrimSpace(target.Format) == "" {
		return errors.New("archive format must not be empty")
	}
	return nil
}

func repositoryRequest(target app.ArchiveRepository) app.RepositoryRequest {
	return app.RepositoryRequest{Name: target.Name, Backend: target.Backend, Location: target.Location}
}

func publishManifest(ctx context.Context, store *localrepo.Store, archivePrefix string, value manifest.Manifest) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	data = append(data, '\n')
	key := path.Join(archivePrefix, "manifest.json")
	if _, err := store.Put(ctx, repository.PutObject{
		Key:         key,
		Body:        strings.NewReader(string(data)),
		Size:        int64(len(data)),
		ContentType: "application/json",
	}); err != nil {
		return fmt.Errorf("publish manifest %q: %w", key, err)
	}
	return nil
}

func readManifest(ctx context.Context, store *localrepo.Store, key string) (manifest.Manifest, error) {
	reader, info, err := store.Open(ctx, key)
	if err != nil {
		return manifest.Manifest{}, err
	}
	defer reader.Close()
	if info.Size > maxManifestReadSize {
		return manifest.Manifest{}, fmt.Errorf("manifest %q is too large: %d bytes", key, info.Size)
	}

	var value manifest.Manifest
	decoder := json.NewDecoder(io.LimitReader(reader, maxManifestReadSize+1))
	if err := decoder.Decode(&value); err != nil {
		return manifest.Manifest{}, fmt.Errorf("decode manifest %q: %w", key, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return manifest.Manifest{}, fmt.Errorf("decode manifest %q: unexpected trailing JSON value", key)
		}
		return manifest.Manifest{}, fmt.Errorf("decode manifest %q: %w", key, err)
	}
	if err := value.Validate(); err != nil {
		return manifest.Manifest{}, fmt.Errorf("validate manifest %q: %w", key, err)
	}
	return value, nil
}

func loadArchive(
	ctx context.Context,
	target app.ArchiveRepository,
	archiveID string,
) (manifest.Manifest, string, *localrepo.Store, error) {
	if err := validateArchiveRepository(target); err != nil {
		return manifest.Manifest{}, "", nil, err
	}
	if target.Backend != "local" {
		return manifest.Manifest{}, "", nil, fmt.Errorf("read archive using backend %q: %w", target.Backend, app.ErrNotImplemented)
	}
	if !archiveIDPattern.MatchString(archiveID) {
		return manifest.Manifest{}, "", nil, fmt.Errorf("invalid archive id %q", archiveID)
	}
	if _, err := localrepo.NewService().Check(ctx, repositoryRequest(target)); err != nil {
		return manifest.Manifest{}, "", nil, fmt.Errorf("check repository before reading archive: %w", err)
	}
	store, err := localrepo.NewStore(target.Location)
	if err != nil {
		return manifest.Manifest{}, "", nil, err
	}
	prefix := path.Join("archives", archiveID[:4], archiveID[4:6], archiveID)
	value, err := readManifest(ctx, store, path.Join(prefix, "manifest.json"))
	if err != nil {
		return manifest.Manifest{}, "", nil, err
	}
	if value.ArchiveID != archiveID {
		return manifest.Manifest{}, "", nil, fmt.Errorf("manifest archive_id is %q, expected %q", value.ArchiveID, archiveID)
	}
	if value.Repository != target.Name {
		return manifest.Manifest{}, "", nil, fmt.Errorf("manifest belongs to repository %q, expected %q", value.Repository, target.Name)
	}
	return value, prefix, store, nil
}

func newArchiveID(createdAt time.Time) (string, error) {
	random := make([]byte, 6)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return createdAt.Format("20060102T150405Z") + "-" + hex.EncodeToString(random), nil
}
