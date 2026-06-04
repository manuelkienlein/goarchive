package modernize

import "time"

const (
	provenanceFileName      = "modernization.json"
	provenanceSchemaVersion = 3
)

type provenanceManifest struct {
	SchemaVersion int               `json:"schema_version"`
	CreatedAt     time.Time         `json:"created_at"`
	Tool          provenanceTool    `json:"tool"`
	Profile       string            `json:"profile"`
	Policy        provenancePolicy  `json:"policy"`
	Mode          string            `json:"mode"`
	KeepOriginals bool              `json:"keep_originals"`
	Sources       []string          `json:"sources"`
	Entries       []provenanceEntry `json:"entries"`
	Statistics    provenanceStats   `json:"statistics"`
}

type provenancePolicy struct {
	Name             string            `json:"name,omitempty"`
	CompressionLevel int               `json:"compression_level"`
	VideoCodec       string            `json:"video_codec"`
	VideoContainer   string            `json:"video_container"`
	Rules            map[string]string `json:"rules,omitempty"`
	ExcludeFormats   []string          `json:"exclude_formats,omitempty"`
	PDFAICCProfile   string            `json:"pdfa_icc_profile,omitempty"`
	StrictPDFA       bool              `json:"strict_pdfa"`
}

type provenanceTool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type provenanceEntry struct {
	Operation    string              `json:"operation"`
	SourcePath   string              `json:"source_path"`
	TargetPath   string              `json:"target_path"`
	SourceFormat string              `json:"source_format"`
	TargetFormat string              `json:"target_format"`
	Converter    provenanceConverter `json:"converter"`
	Input        provenanceFile      `json:"input"`
	Output       provenanceFile      `json:"output"`
	Validation   []string            `json:"validation"`
}

type provenanceConverter struct {
	Name       string            `json:"name"`
	Version    string            `json:"version"`
	Parameters map[string]string `json:"parameters"`
}

type provenanceFile struct {
	Size      int64             `json:"size"`
	Checksums map[string]string `json:"checksums"`
}

type provenanceStats struct {
	Converted   int64 `json:"converted"`
	Copied      int64 `json:"copied"`
	Skipped     int64 `json:"skipped"`
	InputBytes  int64 `json:"input_bytes"`
	OutputBytes int64 `json:"output_bytes"`
}
