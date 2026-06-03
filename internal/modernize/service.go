// Package modernize plans conservative file-format migrations without changing
// source material. Converter execution remains a separate, explicit workflow.
package modernize

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"GoArchive/internal/app"
	"GoArchive/internal/inspection"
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

var defaultPolicies = map[string]policy{
	"avi": {
		targetFormat: "matroska",
		profile:      "archival-video",
		safety:       SafetyReview,
		rationale:    "AVI is a legacy container; codecs and metadata require review before remuxing or transcoding.",
	},
	"bmp": {
		targetFormat: "png",
		profile:      "lossless-raster",
		safety:       SafetyLossless,
		rationale:    "PNG preserves raster pixels losslessly and usually stores them more compactly than BMP.",
	},
	"ole-compound": {
		targetFormat: "odf-or-ooxml",
		profile:      "office-open-format",
		safety:       SafetyReview,
		rationale:    "Legacy OLE documents need application-aware inspection before conversion to ODF or OOXML.",
	},
	"photoshop": {
		targetFormat: "tiff",
		profile:      "archival-image",
		safety:       SafetyReview,
		rationale:    "TIFF is broadly documented, but Photoshop layers and editing metadata may not map losslessly.",
	},
	"quicktime": {
		targetFormat: "matroska",
		profile:      "archival-video",
		safety:       SafetyReview,
		rationale:    "Legacy QuickTime containers need codec and metadata review before archival migration.",
	},
	"rar": {
		targetFormat: "zip",
		profile:      "open-archive-container",
		safety:       SafetyReview,
		rationale:    "Repacking into ZIP improves tool availability, but archive metadata and encrypted entries need review.",
	},
	"rtf": {
		targetFormat: "odt",
		profile:      "open-document",
		safety:       SafetyReview,
		rationale:    "ODT is an open document format; layout, fields, and embedded objects must be checked after conversion.",
	},
	"wav": {
		targetFormat: "flac",
		profile:      "lossless-audio",
		safety:       SafetyLossless,
		rationale:    "FLAC preserves PCM audio losslessly with checksums and substantially better compression than WAV.",
	},
}

type Service struct {
	inspector  app.InspectionService
	converters converterRegistry
	now        func() time.Time
}

func New() *Service {
	return &Service{
		inspector:  inspection.New(),
		converters: defaultConverters(),
		now:        time.Now,
	}
}

func NewWithInspector(inspector app.InspectionService) *Service {
	return &Service{
		inspector:  inspector,
		converters: defaultConverters(),
		now:        time.Now,
	}
}

func (service *Service) Plan(ctx context.Context, request app.ModernizeRequest) (app.ModernizePlan, error) {
	if service.inspector == nil {
		return app.ModernizePlan{}, fmt.Errorf("modernization inspector is not configured")
	}
	groups, err := service.inspector.Formats(ctx, app.InspectRequest{
		Paths:          request.Paths,
		FollowSymlinks: request.FollowSymlinks,
		Progress:       request.Progress,
	})
	if err != nil {
		return app.ModernizePlan{}, err
	}

	override := strings.TrimSpace(request.TargetFormat)
	plan := app.ModernizePlan{}
	for _, group := range groups {
		selected, exists := defaultPolicies[group.Format]
		if !exists {
			plan.Skipped += group.Files
			continue
		}
		targetFormat := selected.targetFormat
		safety := selected.safety
		rationale := selected.rationale
		if override != "" {
			targetFormat = override
			if !strings.EqualFold(override, selected.targetFormat) {
				safety = SafetyReview
				rationale = "The user-selected target overrides the tested policy recommendation and requires manual validation. " + rationale
			}
		}
		plan.Candidates += group.Files
		plan.InputBytes += group.Bytes
		plan.Recommendations = append(plan.Recommendations, app.ModernizeRecommendation{
			SourceFormat: group.Format,
			MediaType:    group.MediaType,
			TargetFormat: targetFormat,
			Profile:      selected.profile,
			Safety:       safety,
			Rationale:    rationale,
			Files:        group.Files,
			Bytes:        group.Bytes,
		})
	}
	sort.Slice(plan.Recommendations, func(i, j int) bool {
		if plan.Recommendations[i].Safety != plan.Recommendations[j].Safety {
			return plan.Recommendations[i].Safety < plan.Recommendations[j].Safety
		}
		return plan.Recommendations[i].SourceFormat < plan.Recommendations[j].SourceFormat
	})
	return plan, nil
}
