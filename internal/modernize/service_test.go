package modernize

import (
	"context"
	"errors"
	"testing"

	"GoArchive/internal/app"
)

func TestPlanBuildsConservativeRecommendations(t *testing.T) {
	inspector := &fakeInspector{groups: []app.FormatGroup{
		{Format: "bmp", MediaType: "image/bmp", Files: 2, Bytes: 100},
		{Format: "png", MediaType: "image/png", Files: 3, Bytes: 200},
		{Format: "wav", MediaType: "audio/wav", Files: 1, Bytes: 50},
		{Format: "ole-compound", MediaType: "application/x-ole-storage", Files: 1, Bytes: 75},
	}}
	service := NewWithInspector(inspector)

	plan, err := service.Plan(context.Background(), app.ModernizeRequest{
		Paths:          []string{"source"},
		FollowSymlinks: true,
	})
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	if plan.Candidates != 4 || plan.Skipped != 3 || plan.InputBytes != 225 {
		t.Errorf("Plan() = %#v", plan)
	}
	if len(plan.Recommendations) != 3 {
		t.Fatalf("Recommendations = %#v", plan.Recommendations)
	}
	bySource := make(map[string]app.ModernizeRecommendation)
	for _, recommendation := range plan.Recommendations {
		bySource[recommendation.SourceFormat] = recommendation
	}
	if bySource["bmp"].TargetFormat != "png" || bySource["bmp"].Safety != SafetyLossless {
		t.Errorf("BMP recommendation = %#v", bySource["bmp"])
	}
	if bySource["wav"].TargetFormat != "flac" || bySource["wav"].Safety != SafetyLossless {
		t.Errorf("WAV recommendation = %#v", bySource["wav"])
	}
	if bySource["ole-compound"].Safety != SafetyReview {
		t.Errorf("OLE recommendation = %#v", bySource["ole-compound"])
	}
	if !inspector.request.FollowSymlinks {
		t.Error("Plan() did not forward FollowSymlinks")
	}
}

func TestPlanAppliesTargetFormatOverrideOnlyToCandidates(t *testing.T) {
	service := NewWithInspector(&fakeInspector{groups: []app.FormatGroup{
		{Format: "bmp", MediaType: "image/bmp", Files: 1, Bytes: 10},
		{Format: "png", MediaType: "image/png", Files: 1, Bytes: 20},
	}})

	plan, err := service.Plan(context.Background(), app.ModernizeRequest{
		Paths:        []string{"source"},
		TargetFormat: "avif",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Recommendations) != 1 || plan.Recommendations[0].TargetFormat != "avif" || plan.Recommendations[0].Safety != SafetyReview || plan.Skipped != 1 {
		t.Errorf("Plan() = %#v", plan)
	}
}

func TestExecuteRemainsExplicitlyUnavailable(t *testing.T) {
	err := New().Execute(context.Background(), app.ModernizeRequest{})
	if !errors.Is(err, app.ErrNotImplemented) {
		t.Fatalf("Execute() error = %v, want ErrNotImplemented", err)
	}
}

type fakeInspector struct {
	groups  []app.FormatGroup
	err     error
	request app.InspectRequest
}

func (*fakeInspector) Statistics(context.Context, app.InspectRequest) (app.Statistics, error) {
	return app.Statistics{}, nil
}

func (inspector *fakeInspector) Formats(_ context.Context, request app.InspectRequest) ([]app.FormatGroup, error) {
	inspector.request = request
	return inspector.groups, inspector.err
}
