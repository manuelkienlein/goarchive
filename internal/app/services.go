// Package app contains use-case boundaries called by the CLI. Concrete
// implementations will orchestrate scanning, packaging, repositories, and
// converters without putting business logic into Cobra commands.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/manuelkienlein/goarchive/internal/manifest"
	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"
)

var ErrNotImplemented = errors.New("feature is scaffolded but not implemented yet")

type Services struct {
	Archives     ArchiveService
	Inspector    InspectionService
	Inventory    InventoryService
	Modernizer   ModernizationService
	Repositories RepositoryService
}

type RepositoryRequest struct {
	Name        string
	Description string
	Backend     string
	Location    string
	WorkingDir  string
	S3          S3Repository
	Progress    progress.Reporter
}

type S3Repository struct {
	Bucket    string
	Prefix    string
	Region    string
	Endpoint  string
	PathStyle bool
}

type RepositoryStatus struct {
	Metadata repository.Metadata
	Objects  int64
	Bytes    int64
}

type DeleteRepositoryRequest struct {
	Repository RepositoryRequest
	Force      bool
}

type RepositoryService interface {
	Initialize(context.Context, RepositoryRequest) (repository.Metadata, error)
	Check(context.Context, RepositoryRequest) (RepositoryStatus, error)
	Delete(context.Context, DeleteRepositoryRequest) (RepositoryStatus, error)
}

type CreateArchiveRequest struct {
	Repository  ArchiveRepository
	Name        string
	Paths       []string
	ToolVersion string
	Progress    progress.Reporter
}

type ArchiveRepository struct {
	Name             string
	Backend          string
	Location         string
	Format           string
	Compression      string
	CompressionLevel int
	PartSize         string
	WorkingDir       string
	S3               S3Repository
}

type RestoreArchiveRequest struct {
	Repository ArchiveRepository
	ArchiveID  string
	TargetDir  string
	Verify     bool
	Overwrite  bool
	Progress   progress.Reporter
}

type VerifyArchiveRequest struct {
	Repository    ArchiveRepository
	ArchiveID     string
	ArtifactsOnly bool
	Progress      progress.Reporter
}

type VerifyArchiveResult struct {
	Artifacts     int64
	ArtifactBytes int64
	Files         int64
	FileBytes     int64
}

type DeleteArchiveRequest struct {
	Repository ArchiveRepository
	ArchiveID  string
	Progress   progress.Reporter
}

type DeleteArchiveResult struct {
	Artifacts     int64
	ArtifactBytes int64
}

type ArchiveService interface {
	Create(context.Context, CreateArchiveRequest) (manifest.Manifest, error)
	Delete(context.Context, DeleteArchiveRequest) (DeleteArchiveResult, error)
	List(context.Context, ArchiveRepository) ([]manifest.Manifest, error)
	Verify(context.Context, VerifyArchiveRequest) (VerifyArchiveResult, error)
	Restore(context.Context, RestoreArchiveRequest) error
}

type InspectRequest struct {
	Paths          []string
	FollowSymlinks bool
	Checksums      bool
	Progress       progress.Reporter
}

type Statistics struct {
	Files          int64
	Directories    int64
	Symlinks       int64
	Other          int64
	Bytes          int64
	HashedFiles    int64
	DuplicateFiles int64
	DuplicateBytes int64
	ByExtension    map[string]FileGroup
}

type FileGroup struct {
	Files int64
	Bytes int64
}

type FormatGroup struct {
	Format    string
	MediaType string
	Files     int64
	Bytes     int64
}

type InspectionService interface {
	Statistics(context.Context, InspectRequest) (Statistics, error)
	Formats(context.Context, InspectRequest) ([]FormatGroup, error)
}

type InventoryRequest struct {
	Paths               []string
	FollowSymlinks      bool
	IgnoreHidden        bool
	ExcludePaths        []string
	IncludePathPatterns []string
	ExcludePathPatterns []string
	ExcludeNames        []string
	ExcludeDirectories  []string
	IgnoreFiles         []string
	ContinueOnError     bool
	Filter              InventoryFilter
	Progress            progress.Reporter
}

type InventoryFilter struct {
	Types          []string
	ExcludeTypes   []string
	MinimumSize    int64
	MaximumSize    int64
	DuplicatesOnly bool
	UniqueOnly     bool
}

type InventoryEntry struct {
	Path                 string
	Directory            string
	Name                 string
	Extension            string
	Size                 int64
	Type                 string
	Format               string
	MediaType            string
	Checksum             string
	Duplicate            bool
	DuplicateCopies      int
	DuplicateGroup       string
	DuplicateWastedBytes int64
	OldestCopy           string
	NewestCopy           string
	KeeperCandidate      bool
	ModifiedAt           string
	Mode                 string
}

type InventoryResult struct {
	Entries       []InventoryEntry
	Errors        []InventoryError
	ScannedFiles  int64
	ScannedBytes  int64
	ExportedBytes int64
}

type InventoryError struct {
	Path      string
	Operation string
	Message   string
}

type InventoryService interface {
	Inventory(context.Context, InventoryRequest) (InventoryResult, error)
}

type ModernizeRequest struct {
	Paths            []string
	PolicyName       string
	Profile          string
	Mode             string
	TargetDir        string
	Suffix           string
	ReportPath       string
	Rules            map[string]string
	ExcludeFormats   []string
	PDFICCProfile    string
	StrictPDFA       bool
	CompressionLevel int
	VideoCodec       string
	VideoContainer   string
	EncodingSpeed    string
	ValidationLevel  string
	Jobs             int
	ToolVersion      string
	Confirmed        bool
	FollowSymlinks   bool
	StrictOSMetadata bool
	Progress         progress.Reporter
}

type ModernizeResult struct {
	Converted       int64
	Copied          int64
	Skipped         int64
	InputBytes      int64
	OutputBytes     int64
	BytesDelta      int64
	ProvenancePath  string
	IgnoredMetadata int64
	Timings         ModernizeTimings
}

// ModernizeTimings exposes coarse phase durations without changing the
// durable modernization.json schema.
type ModernizeTimings struct {
	Total   time.Duration
	Scan    time.Duration
	Stage   time.Duration
	Verify  time.Duration
	Publish time.Duration
}

type ModernizePlan struct {
	Policy          ModernizePolicySummary
	ScannedFiles    int64
	ScannedBytes    int64
	Candidates      int64
	CandidateBytes  int64
	Ready           int64
	Unavailable     int64
	Current         int64
	Unknown         int64
	Excluded        int64
	IgnoredMetadata int64
	Recommendations []ModernizeRecommendation
}

// ModernizePolicySummary describes the fully resolved policy used by a scan
// or run. It records built-in defaults as well as configuration, policy-file,
// and command-line overrides without exposing converter implementation details.
type ModernizePolicySummary struct {
	Name             string
	Profile          string
	CompressionLevel int
	VideoCodec       string
	VideoContainer   string
	EncodingSpeed    string
	ValidationLevel  string
	StrictOSMetadata bool
	Rules            map[string]string
	ExcludeFormats   []string
	PDFAICCProfile   string
	StrictPDFA       bool
}

type ModernizeRecommendation struct {
	Category      string
	SourceFormat  string
	MediaType     string
	SourceCodecs  []string
	TargetFormat  string
	TargetProfile string
	Profile       string
	Safety        string
	Rationale     string
	Converter     string
	Available     bool
	Missing       []string
	Files         int64
	Bytes         int64
}

type ModernizationService interface {
	Plan(context.Context, ModernizeRequest) (ModernizePlan, error)
	Execute(context.Context, ModernizeRequest) (ModernizeResult, error)
}
