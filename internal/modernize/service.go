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

	override := strings.ToLower(strings.TrimSpace(request.TargetFormat))
	plan := app.ModernizePlan{}
	for _, group := range groups {
		selected, exists := policyForMediaType(group.MediaType)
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
