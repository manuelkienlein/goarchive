package modernize

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"GoArchive/internal/app"
	internalprogress "GoArchive/internal/progress"

	"golang.org/x/image/bmp"
)

func TestPlanBuildsConservativeRecommendations(t *testing.T) {
	inspector := &fakeInspector{groups: []app.FormatGroup{
		{Format: "bmp", MediaType: "image/bmp", Files: 2, Bytes: 100},
		{Format: "png", MediaType: "image/png", Files: 3, Bytes: 200},
		{Format: "wav", MediaType: "audio/wav", Files: 1, Bytes: 50},
		{Format: "doc", MediaType: "application/msword", Files: 1, Bytes: 75},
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
	if bySource["doc"].Safety != SafetyReview {
		t.Errorf("Office recommendation = %#v", bySource["doc"])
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
		TargetFormat: " AVIF ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Recommendations) != 1 || plan.Recommendations[0].TargetFormat != "avif" || plan.Recommendations[0].Safety != SafetyReview || plan.Skipped != 1 {
		t.Errorf("Plan() = %#v", plan)
	}
}

func TestExecuteConvertsBMPToValidatedPNGWithProvenance(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "photos")
	if err := os.MkdirAll(filepath.Join(source, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	originalPath := filepath.Join(source, "nested", "legacy.data")
	original := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	original.Set(0, 0, color.NRGBA{R: 255, A: 255})
	original.Set(1, 0, color.NRGBA{G: 255, A: 255})
	original.Set(0, 1, color.NRGBA{B: 255, A: 255})
	original.Set(1, 1, color.NRGBA{R: 120, G: 80, B: 40, A: 255})
	writeBMP(t, originalPath, original)
	if err := os.WriteFile(filepath.Join(source, "current.txt"), []byte("leave me alone"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalBytes, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}

	service := New()
	service.now = func() time.Time { return time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC) }
	target := filepath.Join(workspace, "modernized")
	progressEvents := make(map[internalprogress.Phase]internalprogress.Event)
	var conversionDetails []string
	result, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:         []string{source},
		TargetDir:     target,
		ToolVersion:   "test-version",
		KeepOriginals: true,
		Progress: internalprogress.ReporterFunc(func(event internalprogress.Event) {
			progressEvents[event.Phase] = event
			if event.Phase == internalprogress.PhaseConvert && event.Detail != "" {
				conversionDetails = append(conversionDetails, event.Detail)
			}
		}),
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.Converted != 1 || result.Skipped != 1 || result.InputBytes != int64(len(originalBytes)) || result.OutputBytes == 0 {
		t.Errorf("Execute() result = %#v", result)
	}
	for phase, want := range map[internalprogress.Phase]int64{
		internalprogress.PhaseScan:    4,
		internalprogress.PhaseDetect:  2,
		internalprogress.PhaseConvert: int64(len(originalBytes)),
		internalprogress.PhasePublish: 1,
	} {
		event := progressEvents[phase]
		if !event.Done || event.Current != want {
			t.Errorf("%s progress = %#v, want current=%d and done", phase, event, want)
		}
	}
	if event := progressEvents[internalprogress.PhaseConvert]; event.Total != int64(len(originalBytes)) {
		t.Errorf("conversion progress total = %d, want %d", event.Total, len(originalBytes))
	}
	for _, want := range []string{"hashing source:", "converting:", "validating:", "rechecking source:", "hashing output:", "publishing:"} {
		found := false
		for _, detail := range conversionDetails {
			if strings.HasPrefix(detail, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("conversion details %#v do not contain %q", conversionDetails, want)
		}
	}

	outputPath := filepath.Join(target, "photos", "nested", "legacy.png")
	output, err := os.Open(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	converted, err := png.Decode(output)
	closeErr := output.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if err := comparePixels(context.Background(), original, converted); err != nil {
		t.Fatalf("converted pixels: %v", err)
	}
	unchanged, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != string(originalBytes) {
		t.Error("source BMP changed")
	}

	manifestBytes, err := os.ReadFile(result.ProvenancePath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest provenanceManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != 1 || manifest.Tool.Version != "test-version" || !manifest.KeepOriginals || len(manifest.Entries) != 1 {
		t.Errorf("provenance = %#v", manifest)
	}
	entry := manifest.Entries[0]
	if entry.TargetPath != "photos/nested/legacy.png" || entry.SourceFormat != "bmp" || entry.TargetFormat != "png" {
		t.Errorf("provenance entry = %#v", entry)
	}
	if entry.Converter.Name != "goarchive-bmp-png" || entry.Converter.Version != "1" || entry.Converter.Parameters["png_compression"] != "default" {
		t.Errorf("converter provenance = %#v", entry.Converter)
	}
	if len(entry.Input.Checksums["sha256"]) != 64 || len(entry.Output.Checksums["sha256"]) != 64 {
		t.Errorf("checksums = input:%q output:%q", entry.Input.Checksums["sha256"], entry.Output.Checksums["sha256"])
	}
}

func TestExecuteRollsBackPublishedOutputsWhenAConversionFails(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBMP(t, filepath.Join(source, "a-good.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	writeBMP(t, filepath.Join(source, "z-fails.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	target := filepath.Join(workspace, "target")
	service := New()
	key := converterKey{sourceMediaType: "image/bmp", targetFormat: "png"}
	service.converters[key] = failOnSourceConverter{
		converter: service.converters[key],
		baseName:  "z-fails.bmp",
	}

	_, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:         []string{source},
		TargetDir:     target,
		KeepOriginals: true,
	})
	if err == nil || !strings.Contains(err.Error(), "forced conversion failure") {
		t.Fatalf("Execute() error = %v, want forced conversion failure", err)
	}
	for _, unexpected := range []string{
		filepath.Join(target, "source", "a-good.png"),
		filepath.Join(target, provenanceFileName),
	} {
		if _, statErr := os.Lstat(unexpected); !os.IsNotExist(statErr) {
			t.Errorf("partial output %q remains after failure", unexpected)
		}
	}
}

type failOnSourceConverter struct {
	converter
	baseName string
}

func (value failOnSourceConverter) Convert(ctx context.Context, source string, destination io.Writer) error {
	if filepath.Base(source) == value.baseName {
		return errors.New("forced conversion failure")
	}
	return value.converter.Convert(ctx, source, destination)
}

func TestExecuteRejectsUnsafeOrDestructiveTargets(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBMP(t, filepath.Join(source, "photo.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))

	tests := []struct {
		name    string
		request app.ModernizeRequest
		want    string
	}{
		{
			name: "target overlaps source",
			request: app.ModernizeRequest{
				Paths:         []string{source},
				TargetDir:     filepath.Join(source, "converted"),
				KeepOriginals: true,
			},
			want: "overlaps source",
		},
		{
			name: "source deletion",
			request: app.ModernizeRequest{
				Paths:         []string{source},
				TargetDir:     filepath.Join(workspace, "target"),
				KeepOriginals: false,
			},
			want: "source deletion is not supported",
		},
		{
			name: "unsupported override",
			request: app.ModernizeRequest{
				Paths:         []string{source},
				TargetDir:     filepath.Join(workspace, "target"),
				TargetFormat:  "avif",
				KeepOriginals: true,
			},
			want: "no converter is registered for bmp -> avif",
		},
		{
			name: "dry run belongs to planning",
			request: app.ModernizeRequest{
				Paths:         []string{source},
				TargetDir:     filepath.Join(workspace, "target"),
				DryRun:        true,
				KeepOriginals: true,
			},
			want: "cannot be combined with dry-run planning",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := New().Execute(context.Background(), test.request)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Execute() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestExecuteDoesNotOverwriteExistingTarget(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "photo.bmp")
	writeBMP(t, source, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	target := filepath.Join(workspace, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(target, "photo.png")
	if err := os.WriteFile(output, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:         []string{source},
		TargetDir:     target,
		KeepOriginals: true,
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("Execute() error = %v, want existing-target error", err)
	}
	contents, readErr := os.ReadFile(output)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(contents) != "existing" {
		t.Errorf("existing output was changed to %q", contents)
	}
}

func TestExecuteRejectsTargetReachedThroughFollowedDirectorySymlink(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	external := filepath.Join(workspace, "external")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(external, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBMP(t, filepath.Join(external, "photo.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	if err := os.Symlink(external, filepath.Join(source, "linked")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	_, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:          []string{source},
		TargetDir:      filepath.Join(external, "target"),
		KeepOriginals:  true,
		FollowSymlinks: true,
	})
	if err == nil || !strings.Contains(err.Error(), "overlaps traversed source directory") {
		t.Fatalf("Execute() error = %v, want followed-directory overlap error", err)
	}
}

func writeBMP(t *testing.T, filePath string, value image.Image) {
	t.Helper()
	file, err := os.Create(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := bmp.Encode(file, value); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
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
