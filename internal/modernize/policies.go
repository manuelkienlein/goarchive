package modernize

import (
	"mime"
	"strings"
)

const (
	SafetyLossless = "lossless-content"
	SafetyReview   = "review"
)

type policy struct {
	targetFormat string
	profile      string
	safety       string
	rationale    string
}

var defaultPolicies = buildDefaultPolicies()

func buildDefaultPolicies() map[string]policy {
	policies := map[string]policy{
		"video/x-msvideo": {
			targetFormat: "mkv",
			profile:      "archival-video",
			safety:       SafetyReview,
			rationale:    "AVI is a legacy container; codecs and metadata require review before remuxing or transcoding.",
		},
		"image/bmp": {
			targetFormat: "png",
			profile:      "lossless-raster",
			safety:       SafetyLossless,
			rationale:    "PNG preserves raster pixels losslessly and usually stores them more compactly than BMP.",
		},
		"image/vnd.adobe.photoshop": {
			targetFormat: "tiff",
			profile:      "archival-image",
			safety:       SafetyReview,
			rationale:    "TIFF is broadly documented, but Photoshop layers and editing metadata may not map losslessly.",
		},
		"video/quicktime": {
			targetFormat: "mkv",
			profile:      "archival-video",
			safety:       SafetyReview,
			rationale:    "Legacy QuickTime containers need codec and metadata review before archival migration.",
		},
		"application/vnd.rar": {
			targetFormat: "zip",
			profile:      "open-archive-container",
			safety:       SafetyReview,
			rationale:    "Repacking into ZIP improves tool availability, but archive metadata and encrypted entries need review.",
		},
		"text/rtf": {
			targetFormat: "odt",
			profile:      "open-document",
			safety:       SafetyReview,
			rationale:    "ODT is an open document format; layout, fields, and embedded objects must be checked after conversion.",
		},
		"audio/wav": {
			targetFormat: "flac",
			profile:      "lossless-audio",
			safety:       SafetyLossless,
			rationale:    "FLAC preserves PCM audio losslessly with checksums and substantially better compression than WAV.",
		},
	}

	officePolicy := policy{
		targetFormat: "odf-or-ooxml",
		profile:      "office-open-format",
		safety:       SafetyReview,
		rationale:    "Legacy Microsoft Office documents need application-aware inspection before conversion to ODF or OOXML.",
	}
	for _, mediaType := range []string{
		"application/msword",
		"application/vnd.ms-excel",
		"application/vnd.ms-powerpoint",
		"application/vnd.ms-publisher",
		"application/x-ole-storage",
	} {
		policies[mediaType] = officePolicy
	}
	return policies
}

func policyForMediaType(value string) (policy, bool) {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(value))
	if err != nil {
		return policy{}, false
	}
	selected, found := defaultPolicies[strings.ToLower(mediaType)]
	return selected, found
}
