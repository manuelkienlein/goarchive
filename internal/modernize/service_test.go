package modernize

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/inspection"
	"github.com/manuelkienlein/goarchive/internal/progress"

	"golang.org/x/image/bmp"
)

func TestPlanReportsRiskReadinessAndCurrentFiles(t *testing.T) {
	directory := t.TempDir()
	writeBMP(t, filepath.Join(directory, "legacy.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	writeWAV(t, filepath.Join(directory, "recording.wav"))
	if err := os.WriteFile(filepath.Join(directory, "current.txt"), []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := New()
	service.runner = missingCommandRunner{}

	plan, err := service.Plan(context.Background(), app.ModernizeRequest{Paths: []string{directory}})
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	if plan.ScannedFiles != 3 || plan.Candidates != 2 || plan.Ready != 1 || plan.Unavailable != 1 || plan.Current != 1 {
		t.Fatalf("Plan() = %#v", plan)
	}
	bySource := make(map[string]app.ModernizeRecommendation)
	for _, recommendation := range plan.Recommendations {
		bySource[recommendation.SourceFormat] = recommendation
	}
	if recommendation := bySource["bmp"]; recommendation.TargetProfile != "png" || !recommendation.Available || recommendation.Safety != SafetyLossless {
		t.Errorf("BMP recommendation = %#v", recommendation)
	}
	if recommendation := bySource["wav"]; recommendation.TargetProfile != "m4a-aac" || recommendation.Available || !containsString(recommendation.Missing, "ffmpeg") {
		t.Errorf("WAV recommendation = %#v", recommendation)
	}
}

func TestPlanIgnoresOSMetadataByDefaultAndCanIncludeItStrictly(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "current.txt"), []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".env"), []byte("ARCHIVE=true"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".DS_Store"), []byte("finder metadata"), 0o600); err != nil {
		t.Fatal(err)
	}
	metadataDirectory := filepath.Join(directory, ".Spotlight-V100")
	if err := os.Mkdir(metadataDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(metadataDirectory, "index"), []byte("metadata"), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err := New().Plan(context.Background(), app.ModernizeRequest{Paths: []string{directory}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ScannedFiles != 2 || plan.IgnoredMetadata != 2 {
		t.Fatalf("default metadata plan = %#v", plan)
	}
	strict, err := New().Plan(context.Background(), app.ModernizeRequest{
		Paths: []string{directory}, StrictOSMetadata: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strict.ScannedFiles != 4 || strict.IgnoredMetadata != 0 {
		t.Fatalf("strict metadata plan = %#v", strict)
	}
}

func TestPlanProfilesAndRulesSelectExplicitTargets(t *testing.T) {
	directory := t.TempDir()
	writeWAV(t, filepath.Join(directory, "recording.wav"))
	service := New()
	service.runner = missingCommandRunner{}

	plan, err := service.Plan(context.Background(), app.ModernizeRequest{
		Paths:   []string{directory},
		Profile: ProfileBalanced,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Recommendations[0].TargetProfile; got != "m4a-aac" {
		t.Fatalf("balanced target = %q, want m4a-aac", got)
	}
	plan, err = service.Plan(context.Background(), app.ModernizeRequest{
		Paths: []string{directory},
		Rules: map[string]string{"wav": "flac"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Recommendations[0].TargetProfile; got != "flac" {
		t.Fatalf("rule target = %q, want flac", got)
	}
	_, err = service.Plan(context.Background(), app.ModernizeRequest{
		Paths: []string{directory},
		Rules: map[string]string{"wav": "unknown"},
	})
	if err == nil || !strings.Contains(err.Error(), "no registered converter") {
		t.Fatalf("unknown rule error = %v", err)
	}
}

func TestVideoProfilesKeepArchivalAndMassConversionDistinct(t *testing.T) {
	detected := inspection.FileFormat{Format: "avi", MediaType: "video/x-msvideo"}
	archive, found := policyFor(ProfileArchive, detected, []string{"mpeg4"}, []string{"mp3"})
	if !found || archive.targetProfile != "mkv-ffv1" || archive.safety != SafetyDecodedLoss {
		t.Fatalf("archive policy = %#v, found=%v", archive, found)
	}
	compatible, found := policyFor(ProfileCompatible, detected, []string{"mpeg4"}, []string{"mp3"})
	if !found || compatible.targetProfile != "mp4-h264" || compatible.safety != SafetyLossy {
		t.Fatalf("compatible policy = %#v, found=%v", compatible, found)
	}
	balanced, found := policyFor(ProfileBalanced, detected, []string{"mpeg4"}, []string{"mp3"})
	if !found || balanced.targetProfile != "mp4-hevc" || balanced.safety != SafetyLossy {
		t.Fatalf("balanced policy = %#v, found=%v", balanced, found)
	}
	if profile, err := normalizeProfile(""); err != nil || profile != ProfileCompatible {
		t.Fatalf("default profile = %q, %v", profile, err)
	}
}

func TestOfficePoliciesUseNativeAndApplicationAwareConverters(t *testing.T) {
	rtf := inspection.FileFormat{Format: "rtf", MediaType: "text/rtf"}
	selected, found := policyFor(ProfileCompatible, rtf, nil, nil)
	if !found || selected.targetFormat != "odt" || selected.targetProfile != "odt" || selected.safety != SafetyReview {
		t.Fatalf("RTF policy = %#v, found=%v", selected, found)
	}
	if strings.Contains(selected.rationale, "no automatic converter") {
		t.Fatalf("RTF rationale still reports no converter: %q", selected.rationale)
	}

	wordMediaType := "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	if got := resolveTargetAlias(wordMediaType, "pdf"); got != "office-pdf" {
		t.Errorf("DOCX PDF alias = %q, want office-pdf", got)
	}
	if got := resolveTargetAlias(wordMediaType, "odf"); got != "odt" {
		t.Errorf("DOCX ODF alias = %q, want odt", got)
	}
	if got := resolveTargetAlias("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "open-document"); got != "ods" {
		t.Errorf("XLSX open-document alias = %q, want ods", got)
	}
	if got := resolveTargetAlias("application/vnd.openxmlformats-officedocument.presentationml.presentation", "odf"); got != "odp" {
		t.Errorf("PPTX ODF alias = %q, want odp", got)
	}
	if got := resolveTargetAlias("application/pdf", "pdf"); got != "pdfa-2b" {
		t.Errorf("ordinary PDF alias = %q, want pdfa-2b", got)
	}

	registry := defaultConverters(missingCommandRunner{}, "", false, compressionForLevel(5), ValidationFull)
	for _, target := range []string{"odt", "docx", "office-pdf"} {
		if _, registered := registry[converterKey{sourceMediaType: wordMediaType, targetProfile: target}]; !registered {
			t.Errorf("DOCX target %q is not registered", target)
		}
	}
	if selected := registry[converterKey{sourceMediaType: "text/rtf", targetProfile: "odt"}]; selected.Name() != "goarchive-rtf-odt-native" {
		t.Errorf("RTF ODT converter = %q", selected.Name())
	}
	if selected := registry[converterKey{sourceMediaType: "text/rtf", targetProfile: "office-pdf"}]; selected.Name() != "goarchive-rtf-pdf-native" {
		t.Errorf("RTF PDF converter = %q", selected.Name())
	}
	if selected := registry[converterKey{sourceMediaType: wordMediaType, targetProfile: "office-pdf"}]; selected.Name() != "docx2pdf-go-native" {
		t.Errorf("DOCX PDF converter = %q", selected.Name())
	}
}

func TestRTFToODTConversionUsesNativeBackendWithoutLibreOffice(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.rtf")
	if err := os.WriteFile(source, []byte(`{\rtf1\ansi\deff0 {\fonttbl {\f0 Liberation Serif;}}\f0 Hello archive.}`), 0o600); err != nil {
		t.Fatal(err)
	}
	service := New()
	service.runner = missingCommandRunner{}
	report := filepath.Join(workspace, "report.json")

	plan, err := service.Plan(context.Background(), app.ModernizeRequest{Paths: []string{source}})
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	if len(plan.Recommendations) != 1 {
		t.Fatalf("RTF plan = %#v", plan)
	}
	recommendation := plan.Recommendations[0]
	if recommendation.TargetProfile != "odt" || recommendation.TargetFormat != "odt" || recommendation.Converter != "goarchive-rtf-odt-native" || !recommendation.Available || recommendation.Safety != SafetyReview {
		t.Fatalf("RTF recommendation = %#v", recommendation)
	}

	result, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeSuffix,
		Suffix:     "_archive",
		ReportPath: report,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.Converted != 1 || result.Copied != 0 {
		t.Fatalf("RTF result = %#v", result)
	}
	target := filepath.Join(workspace, "legacy_archive.odt")
	if detected, err := inspection.DetectFormat(target); err != nil || detected.Format != "odt" {
		t.Fatalf("ODT output = %#v, %v", detected, err)
	}
	contents, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var manifest provenanceManifest
	if err := json.Unmarshal(contents, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Entries) != 1 || manifest.Entries[0].Converter.Name != "goarchive-rtf-odt-native" || manifest.Entries[0].TargetFormat != "odt" {
		t.Fatalf("RTF provenance = %#v", manifest.Entries)
	}
}

func TestRTFToPDFRuleUsesNativeBackendWithoutLibreOffice(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "Ivan Anschreiben.rtf")
	if err := os.WriteFile(source, []byte(`{\rtf1\ansi\deff0 {\fonttbl {\f0 Arial;}}\f0\b Bewerbung\b0\par Sehr geehrte Damen und Herren,\par mit freundlichen Gr\'fc\'dfen.}`), 0o600); err != nil {
		t.Fatal(err)
	}
	service := New()
	service.runner = missingCommandRunner{}
	result, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeSuffix,
		Rules:      map[string]string{"rtf": "pdf"},
		ReportPath: filepath.Join(workspace, "report.json"),
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.Converted != 1 {
		t.Fatalf("RTF result = %#v", result)
	}
	target := filepath.Join(workspace, "Ivan Anschreiben_archive.pdf")
	if detected, err := inspection.DetectFormat(target); err != nil || detected.Format != "pdf" {
		t.Fatalf("PDF output = %#v, %v", detected, err)
	}
}

func TestLibreOfficeConverterUsesIsolatedProfileWhenSelected(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.rtf")
	destination := filepath.Join(workspace, "legacy.odt")
	if err := os.WriteFile(source, []byte(`{\rtf1\ansi LibreOffice backend.}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &libreOfficeTestRunner{}
	selected := libreOfficeConverter{
		runner:          runner,
		sourceExtension: "rtf",
		family:          libreOfficeWriter,
		target:          libreOfficeTarget{profile: "odt", format: "odt", filter: "writer8"},
	}
	if err := selected.Convert(context.Background(), source, destination); err != nil {
		t.Fatal(err)
	}
	if err := selected.Validate(context.Background(), source, destination); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("LibreOffice calls = %#v", runner.calls)
	}
	arguments := strings.Join(runner.calls[0], "\x00")
	for _, expected := range []string{"--headless", "-env:UserInstallation=file:", "--convert-to\x00odt:writer8", ".rtf"} {
		if !strings.Contains(arguments, expected) {
			t.Errorf("LibreOffice arguments %q do not contain %q", arguments, expected)
		}
	}
}

func TestDOCXCanBeConvertedToPDFOrODTWithRules(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "current.docx")
	writeOfficePackage(t, source, "docx")

	for _, test := range []struct {
		name, rule, targetProfile, targetFormat, converter string
	}{
		{name: "PDF", rule: "pdf", targetProfile: "office-pdf", targetFormat: "pdf", converter: "docx2pdf-go-native"},
		{name: "ODT", rule: "odt", targetProfile: "odt", targetFormat: "odt", converter: "libreoffice-writer-odt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &libreOfficeTestRunner{}
			service := New()
			if test.rule == "pdf" {
				service.runner = missingCommandRunner{}
			} else {
				service.runner = runner
			}
			plan, err := service.Plan(context.Background(), app.ModernizeRequest{
				Paths: []string{source},
				Rules: map[string]string{"docx": test.rule},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Recommendations) != 1 || plan.Recommendations[0].TargetProfile != test.targetProfile || plan.Recommendations[0].TargetFormat != test.targetFormat || plan.Recommendations[0].Converter != test.converter || !plan.Recommendations[0].Available {
				t.Fatalf("DOCX %s plan = %#v", test.rule, plan)
			}
			result, err := service.Execute(context.Background(), app.ModernizeRequest{
				Paths:      []string{source},
				Rules:      map[string]string{"docx": test.rule},
				Mode:       ModeSuffix,
				Suffix:     "_" + strings.ToLower(test.name),
				ReportPath: filepath.Join(workspace, "report-"+strings.ToLower(test.name)+".json"),
			})
			if err != nil {
				t.Fatalf("DOCX %s Execute() error = %v", test.rule, err)
			}
			if result.Converted != 1 {
				t.Fatalf("DOCX %s result = %#v", test.rule, result)
			}
			target := filepath.Join(workspace, "current_"+strings.ToLower(test.name)+"."+test.targetFormat)
			if detected, err := inspection.DetectFormat(target); err != nil || detected.Format != test.targetFormat {
				t.Fatalf("DOCX %s output = %#v, %v", test.rule, detected, err)
			}
		})
	}
}

func TestLibreOfficeAvailabilityReportsMissingAndBrokenCommand(t *testing.T) {
	selected := libreOfficeConverter{
		runner:          missingCommandRunner{},
		sourceExtension: "doc",
		family:          libreOfficeWriter,
		target:          libreOfficeTarget{profile: "docx", format: "docx", filter: "Office Open XML Text"},
	}
	if availability := selected.Availability(context.Background()); availability.Available || !containsString(availability.Missing, "LibreOffice (soffice)") {
		t.Fatalf("missing LibreOffice availability = %#v", availability)
	}
	selected = libreOfficeConverter{
		runner:          brokenLibreOfficeRunner{},
		sourceExtension: "rtf",
		family:          libreOfficeWriter,
		target:          libreOfficeTarget{profile: "odt", format: "odt", filter: "writer8"},
	}
	if availability := selected.Availability(context.Background()); availability.Available || !containsString(availability.Missing, "working LibreOffice command") {
		t.Fatalf("broken LibreOffice availability = %#v", availability)
	}
}

func TestVideoOptionsKeepProfileDefaultsAndAllowManualTargets(t *testing.T) {
	for _, test := range []struct {
		profile   string
		codec     string
		container string
	}{
		{profile: ProfileCompatible, codec: VideoCodecH264, container: VideoContainerMP4},
		{profile: ProfileBalanced, codec: VideoCodecHEVC, container: VideoContainerMP4},
		{profile: ProfileCompact, codec: VideoCodecAV1, container: VideoContainerWebM},
		{profile: ProfileArchive, codec: VideoCodecFFV1, container: VideoContainerMKV},
	} {
		options, err := resolveVideoOptions(test.profile, "", "", false)
		if err != nil || options.codec != test.codec || options.container != test.container || options.manual {
			t.Errorf("%s defaults = %#v, %v", test.profile, options, err)
		}
	}

	hevc, err := resolveVideoOptions(ProfileCompatible, "h265", "mp4", true)
	if err != nil || hevc.codec != VideoCodecHEVC || hevc.container != VideoContainerMP4 || !hevc.manual || !hevc.compressionExplicit {
		t.Fatalf("manual HEVC options = %#v, %v", hevc, err)
	}
	compactMP4, err := resolveVideoOptions(ProfileCompact, "", "mp4", false)
	if err != nil || compactMP4.targetProfile() != "mp4-av1" || !compactMP4.manual {
		t.Fatalf("compact MP4 options = %#v, %v", compactMP4, err)
	}
	av1Default, err := resolveVideoOptions(ProfileCompatible, "av1", "", false)
	if err != nil || av1Default.targetProfile() != "webm-av1" {
		t.Fatalf("AV1 container default = %#v, %v", av1Default, err)
	}
	for _, test := range []struct {
		codec, container string
		compressed       bool
	}{
		{codec: "hevc", container: "webm"},
		{codec: "ffv1", container: "mp4"},
		{codec: "ffv1", container: "mkv", compressed: true},
		{codec: "unknown", container: "mp4"},
	} {
		if _, err := resolveVideoOptions(ProfileCompatible, test.codec, test.container, test.compressed); err == nil {
			t.Errorf("invalid video options codec=%q container=%q compressed=%v were accepted", test.codec, test.container, test.compressed)
		}
	}
}

func TestManualVideoPolicyHonorsCodecContainerAndCompressionIntent(t *testing.T) {
	legacy := inspection.FileFormat{Format: "avi", MediaType: "video/x-msvideo"}
	av1MP4 := videoOptions{codec: VideoCodecAV1, container: VideoContainerMP4, manual: true, compressionExplicit: true}
	selected, found := policyForVideoOptions(av1MP4, legacy, []string{"mpeg4"}, []string{"mp3"})
	if !found || selected.targetProfile != "mp4-av1" || selected.safety != SafetyLossy {
		t.Fatalf("AV1 MP4 policy = %#v, found=%v", selected, found)
	}

	mov := inspection.FileFormat{Format: "mov", MediaType: "video/quicktime"}
	hevcMP4 := videoOptions{codec: VideoCodecHEVC, container: VideoContainerMP4, manual: true}
	selected, found = policyForVideoOptions(hevcMP4, mov, []string{"hevc"}, []string{"aac"})
	if !found || selected.targetProfile != "mp4-copy-hevc" || selected.safety != SafetyLossless {
		t.Fatalf("HEVC MP4 copy policy = %#v, found=%v", selected, found)
	}

	hevcMP4.compressionExplicit = true
	selected, found = policyForVideoOptions(hevcMP4, inspection.FileFormat{Format: "mp4", MediaType: "video/mp4"}, []string{"hevc"}, []string{"aac"})
	if !found || selected.targetProfile != "mp4-hevc" || selected.safety != SafetyLossy {
		t.Fatalf("explicit HEVC recompression policy = %#v, found=%v", selected, found)
	}

	currentAV1 := inspection.FileFormat{Format: "mp4", MediaType: "video/mp4"}
	if selected, found := policyForVideoOptions(
		videoOptions{codec: VideoCodecAV1, container: VideoContainerMP4, manual: true},
		currentAV1,
		[]string{"av1"},
		[]string{"aac"},
	); found {
		t.Fatalf("already matching AV1 MP4 policy = %#v", selected)
	}
}

func TestCompactProfileCompressesCommonStillImagesToWebP(t *testing.T) {
	detected := inspection.FileFormat{Format: "png", MediaType: "image/png"}
	if selected, found := policyFor(ProfileCompatible, detected, nil, nil); found {
		t.Fatalf("compatible PNG policy = %#v, want current", selected)
	}
	selected, found := policyFor(ProfileCompact, detected, nil, nil)
	if !found || selected.targetProfile != "webp-lossy" || selected.targetFormat != "webp" || selected.safety != SafetyLossy {
		t.Fatalf("compact PNG policy = %#v, found=%v", selected, found)
	}
	if got := resolveTargetAlias("image/png", "webp"); got != "webp-lossy" {
		t.Fatalf("WebP target alias = %q", got)
	}

	directory := t.TempDir()
	writeBMP(t, filepath.Join(directory, "photo.bmp"), image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	service := New()
	service.runner = missingCommandRunner{}
	plan, err := service.Plan(context.Background(), app.ModernizeRequest{
		Paths:            []string{directory},
		Profile:          ProfileCompact,
		CompressionLevel: 7,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Recommendations) != 1 || plan.Recommendations[0].TargetProfile != "webp-lossy" ||
		plan.Recommendations[0].Converter != "goarchive-webp-lossy-level-7" ||
		!strings.Contains(plan.Recommendations[0].Rationale, "level 7 uses WebP quality 60") {
		t.Fatalf("compact level 7 plan = %#v", plan)
	}
}

func TestCompressionLevelsMapCodecsAndRejectInvalidValues(t *testing.T) {
	defaultSettings, err := normalizeCompression(0)
	if err != nil || defaultSettings.Level != 5 {
		t.Fatalf("default compression settings = %#v, %v", defaultSettings, err)
	}
	light, err := normalizeCompression(1)
	if err != nil {
		t.Fatal(err)
	}
	strong, err := normalizeCompression(9)
	if err != nil {
		t.Fatal(err)
	}
	if light.H264CRF >= strong.H264CRF || light.HEVCCRF >= strong.HEVCCRF || light.AV1CRF >= strong.AV1CRF ||
		light.ImageQuality <= strong.ImageQuality {
		t.Fatalf("compression mapping does not get stronger: light=%#v strong=%#v", light, strong)
	}
	fast := applyEncodingSpeed(strong, EncodingSpeedFast)
	slow := applyEncodingSpeed(strong, EncodingSpeedSlow)
	if fast.H26xPreset != "fast" || fast.AV1Preset != 8 || slow.H26xPreset != "slow" || slow.AV1Preset != 4 {
		t.Fatalf("encoding speed mapping = fast:%#v slow:%#v", fast, slow)
	}
	parameters := newFFmpegConverterWithCompression(missingCommandRunner{}, ffmpegWebMAV1, strong).Parameters()
	if parameters["compression_level"] != "9" || parameters["crf"] != "48" || parameters["preset"] != "6" || parameters["encoding_speed"] != "balanced" {
		t.Fatalf("AV1 parameters = %#v", parameters)
	}
	hevcParameters := newFFmpegConverterWithCompression(missingCommandRunner{}, ffmpegMP4HEVC, strong).Parameters()
	if hevcParameters["compression_level"] != "9" || hevcParameters["crf"] != "41" || hevcParameters["preset"] != "medium" || hevcParameters["encoding_speed"] != "balanced" {
		t.Fatalf("HEVC parameters = %#v", hevcParameters)
	}
	for _, level := range []int{-1, 10} {
		if _, err := normalizeCompression(level); err == nil {
			t.Errorf("compression level %d was accepted", level)
		}
	}
}

func TestExecuteDirectoryCreatesValidatedMirrorAndProvenance(t *testing.T) {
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
	currentPath := filepath.Join(source, "current.txt")
	if err := os.WriteFile(currentPath, []byte("leave me alone"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "modernized")
	service := New()
	service.now = func() time.Time { return time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC) }

	result, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:       []string{source},
		PolicyName:  "test-policy",
		Mode:        ModeDirectory,
		TargetDir:   target,
		ToolVersion: "test-version",
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.Converted != 1 || result.Copied != 1 || result.Skipped != 0 || result.OutputBytes == 0 {
		t.Fatalf("Execute() result = %#v", result)
	}
	outputPath := filepath.Join(target, "photos", "nested", "legacy.png")
	output, err := os.Open(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	converted, decodeErr := png.Decode(output)
	closeErr := output.Close()
	if decodeErr != nil || closeErr != nil {
		t.Fatalf("decode output = %v; close = %v", decodeErr, closeErr)
	}
	if err := comparePixels(context.Background(), original, converted); err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(filepath.Join(target, "photos", "current.txt"))
	if err != nil || string(copied) != "leave me alone" {
		t.Fatalf("copied current file = %q, %v", copied, err)
	}
	if _, err := os.Stat(originalPath); err != nil {
		t.Fatalf("source was changed: %v", err)
	}

	manifestBytes, err := os.ReadFile(result.ProvenancePath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest provenanceManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != 3 || manifest.Profile != ProfileCompatible || manifest.Mode != ModeDirectory || !manifest.KeepOriginals {
		t.Errorf("manifest = %#v", manifest)
	}
	if manifest.Policy.CompressionLevel != 5 || manifest.Policy.VideoCodec != VideoCodecH264 || manifest.Policy.VideoContainer != VideoContainerMP4 {
		t.Errorf("manifest policy = %#v", manifest.Policy)
	}
	if manifest.Policy.Name != "test-policy" {
		t.Errorf("manifest policy name = %q", manifest.Policy.Name)
	}
	if manifest.Statistics.Converted != 1 || manifest.Statistics.Copied != 1 || len(manifest.Entries) != 2 {
		t.Errorf("manifest statistics = %#v", manifest.Statistics)
	}
}

func TestExecuteDirectoryStagesOutsideTargetAndIgnoresFinderMetadata(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBMP(t, filepath.Join(source, "legacy.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	if err := os.WriteFile(filepath.Join(source, ".DS_Store"), []byte("source finder metadata"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "modernized")
	if err := os.Mkdir(target, 0o711); err != nil {
		t.Fatal(err)
	}
	var targetVisibleDuringStaging bool
	lastProgress := make(map[progress.Phase]progress.Event)
	reporter := progress.ReporterFunc(func(event progress.Event) {
		lastProgress[event.Phase] = event
		if event.Phase != progress.PhaseModernize && event.Phase != progress.PhaseModernizeFile && event.Phase != progress.PhaseVerify {
			return
		}
		if _, err := os.Lstat(target); err == nil {
			targetVisibleDuringStaging = true
		}
	})

	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths: []string{source}, Mode: ModeDirectory, TargetDir: target, Progress: reporter,
	})
	if err != nil {
		t.Fatal(err)
	}
	if targetVisibleDuringStaging {
		t.Fatal("directory target was visible before atomic publish")
	}
	if result.Converted != 1 || result.IgnoredMetadata != 1 || result.Timings.Total <= 0 {
		t.Fatalf("result = %#v", result)
	}
	for _, phase := range []progress.Phase{progress.PhasePrepare, progress.PhaseModernize, progress.PhaseModernizeFile, progress.PhaseVerify, progress.PhasePublish} {
		if event := lastProgress[phase]; !event.Done || event.Total <= 0 || event.Current != event.Total {
			t.Errorf("final %s progress = %#v", phase, event)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "source", "legacy.png")); err != nil {
		t.Fatalf("published output missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "source", ".DS_Store")); !os.IsNotExist(err) {
		t.Fatalf("OS metadata was published: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o711 {
		t.Fatalf("target mode = %v, want %v", info.Mode().Perm(), os.FileMode(0o711))
	}
	staging, err := filepath.Glob(filepath.Join(workspace, ".goarchive-modernize-modernized-*"))
	if err != nil || len(staging) != 0 {
		t.Fatalf("staging leftovers = %v, %v", staging, err)
	}
}

func TestExecuteDirectoryIncludesOSMetadataInStrictMode(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "current.txt"), []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	metadata := []byte("finder metadata")
	if err := os.WriteFile(filepath.Join(source, ".DS_Store"), metadata, 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "modernized")
	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:            []string{source},
		Mode:             ModeDirectory,
		TargetDir:        target,
		StrictOSMetadata: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Copied != 2 || result.IgnoredMetadata != 0 {
		t.Fatalf("strict result = %#v", result)
	}
	copied, err := os.ReadFile(filepath.Join(target, "source", ".DS_Store"))
	if err != nil || string(copied) != string(metadata) {
		t.Fatalf("strict metadata output = %q, %v", copied, err)
	}
}

func TestExecuteDirectoryRejectsTargetCreatedDuringStaging(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBMP(t, filepath.Join(source, "legacy.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	target := filepath.Join(workspace, "modernized")
	created := false
	reporter := progress.ReporterFunc(func(event progress.Event) {
		if created || event.Phase != progress.PhaseVerify || event.Done {
			return
		}
		created = true
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatalf("create competing target: %v", err)
		}
		if err := os.WriteFile(filepath.Join(target, ".DS_Store"), []byte("finder"), 0o600); err != nil {
			t.Fatalf("create competing metadata: %v", err)
		}
	})

	_, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths: []string{source}, Mode: ModeDirectory, TargetDir: target, Progress: reporter,
	})
	if err == nil || !strings.Contains(err.Error(), "was created while staging") {
		t.Fatalf("Execute() error = %v", err)
	}
	contents, readErr := os.ReadFile(filepath.Join(target, ".DS_Store"))
	if readErr != nil || string(contents) != "finder" {
		t.Fatalf("competing target was changed: %q, %v", contents, readErr)
	}
	staging, globErr := filepath.Glob(filepath.Join(workspace, ".goarchive-modernize-modernized-*"))
	if globErr != nil || len(staging) != 0 {
		t.Fatalf("staging leftovers = %v, %v", staging, globErr)
	}
}

func TestExecuteRejectsNonEmptyDirectoryTargetBeforeScanningSources(t *testing.T) {
	workspace := t.TempDir()
	target := filepath.Join(workspace, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	var progressEvents int
	_, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:     []string{filepath.Join(workspace, "missing-source")},
		Mode:      ModeDirectory,
		TargetDir: target,
		Progress: progress.ReporterFunc(func(progress.Event) {
			progressEvents++
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "must be empty") {
		t.Fatalf("Execute() error = %v", err)
	}
	if progressEvents != 0 {
		t.Fatalf("scan emitted %d progress events before target rejection", progressEvents)
	}
}

func TestExecuteSuffixKeepsSourceAndAddsSuffix(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.bmp")
	writeBMP(t, source, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	report := filepath.Join(workspace, "report.json")

	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Profile:    ProfileArchive,
		Mode:       ModeSuffix,
		Suffix:     "_archive",
		ReportPath: report,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 || result.Copied != 0 {
		t.Fatalf("result = %#v", result)
	}
	for _, path := range []string{source, filepath.Join(workspace, "legacy_archive.png"), report} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %q: %v", path, err)
		}
	}
}

func TestExecuteReplaceRequiresConfirmationAndCommitsNewExtension(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.bmp")
	writeBMP(t, source, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	request := app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeReplace,
		ReportPath: filepath.Join(workspace, "report.json"),
	}
	if _, err := New().Execute(context.Background(), request); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("unconfirmed replace error = %v", err)
	}
	request.Confirmed = true
	result, err := New().Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 {
		t.Fatalf("result = %#v", result)
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatalf("old source still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "legacy.png")); err != nil {
		t.Fatalf("replacement missing: %v", err)
	}
}

func TestExecuteReplaceRollsBackWhenProvenancePublishFails(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.bmp")
	writeBMP(t, source, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	service := New()
	service.publisher = func(context.Context, string, provenanceManifest) error {
		return errors.New("forced provenance failure")
	}
	_, err = service.Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeReplace,
		Confirmed:  true,
		ReportPath: filepath.Join(workspace, "report.json"),
	})
	if err == nil || !strings.Contains(err.Error(), "forced provenance failure") {
		t.Fatalf("Execute() error = %v", err)
	}
	restored, err := os.ReadFile(source)
	if err != nil || string(restored) != string(original) {
		t.Fatalf("source was not restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "legacy.png")); !os.IsNotExist(err) {
		t.Fatalf("replacement remains after rollback: %v", err)
	}
}

func TestExecuteDirectoryRollsBackOutputsWhenProvenancePublishFails(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.bmp")
	writeBMP(t, source, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	target := filepath.Join(workspace, "target")
	service := New()
	service.publisher = func(context.Context, string, provenanceManifest) error {
		return errors.New("forced provenance failure")
	}
	_, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:     []string{source},
		Mode:      ModeDirectory,
		TargetDir: target,
	})
	if err == nil || !strings.Contains(err.Error(), "forced provenance failure") {
		t.Fatalf("Execute() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "legacy.png")); !os.IsNotExist(err) {
		t.Fatalf("published output remains after rollback: %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("source changed: %v", err)
	}
}

func TestExecuteRejectsDirectoryCollisionBeforePublishing(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBMP(t, filepath.Join(source, "same.bmp"), image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	file, err := os.Create(filepath.Join(source, "same.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "target")
	_, err = New().Execute(context.Background(), app.ModernizeRequest{
		Paths:     []string{source},
		Mode:      ModeDirectory,
		TargetDir: target,
	})
	if err == nil || !strings.Contains(err.Error(), "both map to target") {
		t.Fatalf("collision error = %v", err)
	}
	entries, readErr := os.ReadDir(target)
	if readErr == nil && len(entries) != 0 {
		t.Fatalf("target contains partial output: %#v", entries)
	}
}

func TestExecuteRefusesUnavailableRequiredBackend(t *testing.T) {
	directory := t.TempDir()
	writeWAV(t, filepath.Join(directory, "recording.wav"))
	service := New()
	service.runner = missingCommandRunner{}
	_, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:     []string{directory},
		Mode:      ModeDirectory,
		TargetDir: filepath.Join(directory, "..", "target"),
	})
	if err == nil || !strings.Contains(err.Error(), "missing ffmpeg") {
		t.Fatalf("unavailable backend error = %v", err)
	}
}

func TestExecuteWAVToValidatedFLACWithFFmpeg(t *testing.T) {
	runner := osCommandRunner{}
	selected := newFFmpegConverter(runner, ffmpegFLAC)
	if availability := selected.Availability(context.Background()); !availability.Available {
		t.Skipf("FFmpeg FLAC backend unavailable: %v", availability.Missing)
	}
	workspace := t.TempDir()
	source := filepath.Join(workspace, "recording.wav")
	writeWAV(t, source)
	report := filepath.Join(workspace, "report.json")
	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Profile:    ProfileArchive,
		Mode:       ModeSuffix,
		ReportPath: report,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 {
		t.Fatalf("result = %#v", result)
	}
	output := filepath.Join(workspace, "recording_archive.flac")
	if _, err := os.Stat(output); err != nil {
		t.Fatalf("FLAC output missing: %v", err)
	}
	if err := selected.Validate(context.Background(), source, output); err != nil {
		t.Fatalf("FLAC validation = %v", err)
	}
}

func TestWebPCompressionLevelControlsLossyImageOutput(t *testing.T) {
	runner := osCommandRunner{}
	light := newWebPConverter(runner, compressionForLevel(1))
	strong := newWebPConverter(runner, compressionForLevel(9))
	if availability := light.Availability(context.Background()); !availability.Available {
		t.Skipf("WebP image backend unavailable: %v", availability.Missing)
	}

	workspace := t.TempDir()
	source := filepath.Join(workspace, "photo.bmp")
	fixture := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			fixture.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*13 + y*7) % 256),
				G: uint8((x*x + y*3) % 256),
				B: uint8((x*5 + y*y) % 256),
				A: 255,
			})
		}
	}
	writeBMP(t, source, fixture)

	lightOutput := filepath.Join(workspace, "light.webp")
	strongOutput := filepath.Join(workspace, "strong.webp")
	for _, conversion := range []struct {
		name        string
		converter   converter
		destination string
	}{
		{name: "level 1", converter: light, destination: lightOutput},
		{name: "level 9", converter: strong, destination: strongOutput},
	} {
		if err := conversion.converter.Convert(context.Background(), source, conversion.destination); err != nil {
			t.Fatalf("%s conversion = %v", conversion.name, err)
		}
		if err := conversion.converter.Validate(context.Background(), source, conversion.destination); err != nil {
			t.Fatalf("%s validation = %v", conversion.name, err)
		}
	}
	lightInfo, err := os.Stat(lightOutput)
	if err != nil {
		t.Fatal(err)
	}
	strongInfo, err := os.Stat(strongOutput)
	if err != nil {
		t.Fatal(err)
	}
	if strongInfo.Size() >= lightInfo.Size() {
		t.Fatalf("strong compression did not reduce image size: level 1=%d, level 9=%d", lightInfo.Size(), strongInfo.Size())
	}
	if parameters := strong.Parameters(); parameters["compression_level"] != "9" || parameters["quality"] != "40" {
		t.Fatalf("strong WebP parameters = %#v", parameters)
	}
}

func TestGhostscriptCreatesPDFWithPDFA2Metadata(t *testing.T) {
	runner := osCommandRunner{}
	if _, err := runner.LookPath("gs"); err != nil {
		t.Skip("Ghostscript is unavailable")
	}
	converter := pdfaConverter{runner: runner}
	if _, err := converter.resolveICCProfile(context.Background()); err != nil {
		t.Skipf("PDF/A ICC profile unavailable: %v", err)
	}
	workspace := t.TempDir()
	postscript := filepath.Join(workspace, "input.ps")
	if err := os.WriteFile(postscript, []byte("%!PS\n/Helvetica findfont 18 scalefont setfont\n72 720 moveto (GoArchive PDF-A test) show\nshowpage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(workspace, "input.pdf")
	if _, err := runner.Run(context.Background(), "gs", "-q", "-dBATCH", "-dNOPAUSE", "-sDEVICE=pdfwrite", "-sOutputFile="+source, postscript); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "archive.pdf")
	if err := converter.Convert(context.Background(), source, target); err != nil {
		t.Fatalf("PDF/A conversion = %v", err)
	}
	if !pdfClaimsPDFA(target) {
		t.Fatal("converted PDF does not contain PDF/A identification metadata")
	}
	if _, err := runner.Run(context.Background(), "gs", "-q", "-dNOPAUSE", "-dBATCH", "-dSAFER", "-sDEVICE=nullpage", target); err != nil {
		t.Fatalf("decode converted PDF = %v", err)
	}
	if err := converter.Validate(context.Background(), source, target); err != nil {
		t.Fatalf("integrated PDF/A validation = %v", err)
	}
	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeSuffix,
		ReportPath: filepath.Join(workspace, "report.json"),
	})
	if err != nil {
		t.Fatalf("PDF/A CLI workflow = %v", err)
	}
	if result.Converted != 1 {
		t.Fatalf("PDF/A result = %#v", result)
	}
	if err := converter.Validate(context.Background(), source, filepath.Join(workspace, "input_archive.pdf")); err != nil {
		t.Fatalf("published PDF/A validation = %v", err)
	}
}

func TestPDFAAvailabilityOnlyRequiresVeraPDFInStrictMode(t *testing.T) {
	iccProfile := filepath.Join(t.TempDir(), "srgb.icc")
	if err := os.WriteFile(iccProfile, []byte("test profile"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := pdfAvailabilityRunner{}
	if availability := (pdfaConverter{runner: runner, iccProfile: iccProfile}).Availability(context.Background()); !availability.Available {
		t.Fatalf("default PDF/A converter unavailable = %v", availability.Missing)
	}
	availability := (pdfaConverter{runner: runner, iccProfile: iccProfile, strict: true}).Availability(context.Background())
	if availability.Available || !containsString(availability.Missing, "verapdf") {
		t.Fatalf("strict PDF/A availability = %#v", availability)
	}
}

func TestValidateVeraPDFReportRequiresOneCompliantJob(t *testing.T) {
	valid := []byte(`<report><jobs><job><validationReport isCompliant="true"/></job></jobs></report>`)
	if err := validateVeraPDFReport(valid); err != nil {
		t.Fatalf("valid report = %v", err)
	}
	for _, invalid := range [][]byte{
		[]byte(`<report><jobs><job><validationReport isCompliant="false"/></job></jobs></report>`),
		[]byte(`<report><jobs/></report>`),
		[]byte(`not xml`),
	} {
		if err := validateVeraPDFReport(invalid); err == nil {
			t.Fatalf("invalid report %q was accepted", invalid)
		}
	}
}

func TestExecuteLegacyVideoToValidatedFFV1WithFFmpeg(t *testing.T) {
	runner := osCommandRunner{}
	selected := newFFmpegConverter(runner, ffmpegMKVFFV1)
	if availability := selected.Availability(context.Background()); !availability.Available {
		t.Skipf("FFmpeg FFV1 backend unavailable: %v", availability.Missing)
	}
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.avi")
	if _, err := runner.Run(
		context.Background(),
		"ffmpeg",
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "color=c=red:s=16x16:d=0.2:r=5",
		"-c:v", "mpeg4", source,
	); err != nil {
		t.Skipf("could not create FFmpeg video fixture: %v", err)
	}
	report := filepath.Join(workspace, "report.json")
	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Profile:    ProfileArchive,
		Mode:       ModeSuffix,
		ReportPath: report,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 {
		t.Fatalf("result = %#v", result)
	}
	output := filepath.Join(workspace, "legacy_archive.mkv")
	if err := selected.Validate(context.Background(), source, output); err != nil {
		t.Fatalf("FFV1 validation = %v", err)
	}
}

func TestCompatibleProfileCompressesLegacyVideoToH264MP4(t *testing.T) {
	runner := osCommandRunner{}
	selected := newFFmpegConverter(runner, ffmpegMP4H264)
	if availability := selected.Availability(context.Background()); !availability.Available {
		t.Skipf("FFmpeg H.264 backend unavailable: %v", availability.Missing)
	}
	workspace := t.TempDir()
	source := filepath.Join(workspace, "legacy.avi")
	if _, err := runner.Run(
		context.Background(),
		"ffmpeg",
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "testsrc=size=128x72:rate=20:duration=2",
		"-c:v", "rawvideo", "-pix_fmt", "yuv420p", source,
	); err != nil {
		t.Skipf("could not create raw AVI fixture: %v", err)
	}
	result, err := New().Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeSuffix,
		ReportPath: filepath.Join(workspace, "report.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 || result.OutputBytes >= result.InputBytes {
		t.Fatalf("compatible result = %#v", result)
	}
	output := filepath.Join(workspace, "legacy_archive.mp4")
	if err := selected.Validate(context.Background(), source, output); err != nil {
		t.Fatalf("H.264 MP4 validation = %v", err)
	}
}

func TestManualVideoTargetsCreateCompressedMP4WithRequestedLevel(t *testing.T) {
	runner := osCommandRunner{}
	settings := compressionForLevel(7)
	for _, test := range []struct {
		name       string
		codec      string
		preset     ffmpegPreset
		wantCodec  string
		wantTag    string
		wantCRF    string
		wantPreset string
	}{
		{name: "HEVC", codec: VideoCodecHEVC, preset: ffmpegMP4HEVC, wantCodec: "hevc", wantTag: "hvc1", wantCRF: "33", wantPreset: "medium"},
		{name: "AV1", codec: VideoCodecAV1, preset: ffmpegMP4AV1, wantCodec: "av1", wantTag: "av01", wantCRF: "38", wantPreset: "6"},
	} {
		t.Run(test.name, func(t *testing.T) {
			selected := newFFmpegConverterWithCompression(runner, test.preset, settings)
			if availability := selected.Availability(context.Background()); !availability.Available {
				t.Skipf("FFmpeg %s MP4 backend unavailable: %v", test.name, availability.Missing)
			}
			workspace := t.TempDir()
			source := filepath.Join(workspace, "legacy.avi")
			if _, err := runner.Run(
				context.Background(),
				"ffmpeg",
				"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
				"-f", "lavfi", "-i", "testsrc=size=160x90:rate=20:duration=2",
				"-c:v", "rawvideo", "-pix_fmt", "yuv420p", source,
			); err != nil {
				t.Skipf("could not create raw AVI fixture: %v", err)
			}
			report := filepath.Join(workspace, "report.json")
			service := New()
			plan, err := service.Plan(context.Background(), app.ModernizeRequest{
				Paths:            []string{source},
				VideoCodec:       test.codec,
				VideoContainer:   VideoContainerMP4,
				CompressionLevel: 7,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Recommendations) != 1 || plan.Recommendations[0].TargetProfile != "mp4-"+test.codec ||
				!strings.Contains(plan.Recommendations[0].Rationale, "level 7") {
				t.Fatalf("manual %s plan = %#v", test.name, plan)
			}
			result, err := service.Execute(context.Background(), app.ModernizeRequest{
				Paths:            []string{source},
				Mode:             ModeSuffix,
				ReportPath:       report,
				VideoCodec:       test.codec,
				VideoContainer:   VideoContainerMP4,
				CompressionLevel: 7,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Converted != 1 || result.OutputBytes >= result.InputBytes {
				t.Fatalf("manual %s result = %#v", test.name, result)
			}
			output := filepath.Join(workspace, "legacy_archive.mp4")
			if err := selected.Validate(context.Background(), source, output); err != nil {
				t.Fatalf("%s MP4 validation = %v", test.name, err)
			}
			manifestBytes, err := os.ReadFile(report)
			if err != nil {
				t.Fatal(err)
			}
			var manifest provenanceManifest
			if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
				t.Fatal(err)
			}
			if len(manifest.Entries) != 1 {
				t.Fatalf("%s manifest = %#v", test.name, manifest)
			}
			parameters := manifest.Entries[0].Converter.Parameters
			if parameters["compression_level"] != "7" || parameters["crf"] != test.wantCRF ||
				parameters["preset"] != test.wantPreset || parameters["container"] != "mp4" {
				t.Fatalf("%s provenance parameters = %#v", test.name, parameters)
			}
			if codecs, _, ok := probeMediaCodecs(context.Background(), runner, output); !ok || !containsString(codecs, test.wantCodec) {
				t.Fatalf("%s output codecs = %v, probed=%v", test.name, codecs, ok)
			}
			tagOutput, err := runner.Run(
				context.Background(),
				"ffprobe", "-v", "error", "-select_streams", "v:0",
				"-show_entries", "stream=codec_tag_string", "-of", "default=noprint_wrappers=1:nokey=1", output,
			)
			if err != nil || strings.TrimSpace(string(tagOutput)) != test.wantTag {
				t.Fatalf("%s video tag = %q, %v", test.name, strings.TrimSpace(string(tagOutput)), err)
			}
		})
	}
}

func TestCompatibleMOVCopiesModernStreamsIntoPlayableMP4(t *testing.T) {
	runner := osCommandRunner{}
	selected := newFFmpegConverter(runner, ffmpegMP4CopyH264)
	if availability := selected.Availability(context.Background()); !availability.Available {
		t.Skipf("FFmpeg MP4 remux backend unavailable: %v", availability.Missing)
	}
	workspace := t.TempDir()
	source := filepath.Join(workspace, "camera.mov")
	if _, err := runner.Run(
		context.Background(),
		"ffmpeg",
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "testsrc=size=64x64:rate=10:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", source,
	); err != nil {
		t.Skipf("could not create H.264/AAC MOV fixture: %v", err)
	}
	service := New()
	plan, err := service.Plan(context.Background(), app.ModernizeRequest{Paths: []string{source}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Recommendations) != 1 || plan.Recommendations[0].TargetProfile != "mp4-copy-h264" || plan.Recommendations[0].Safety != SafetyLossless {
		t.Fatalf("MOV plan = %#v", plan)
	}
	result, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Mode:       ModeSuffix,
		ReportPath: filepath.Join(workspace, "report.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 {
		t.Fatalf("MOV result = %#v", result)
	}
	output := filepath.Join(workspace, "camera_archive.mp4")
	if err := selected.Validate(context.Background(), source, output); err != nil {
		t.Fatalf("remuxed MP4 validation = %v", err)
	}
	sourceInfo, sourceErr := os.Stat(source)
	outputInfo, outputErr := os.Stat(output)
	if sourceErr != nil || outputErr != nil {
		t.Fatalf("stat MOV/MP4: source=%v, output=%v", sourceErr, outputErr)
	}
	if outputInfo.Size() >= sourceInfo.Size()*2 {
		t.Fatalf("remux unexpectedly inflated file: source=%d, output=%d", sourceInfo.Size(), outputInfo.Size())
	}
}

func TestLossyVideoValidationRejectsOutputLargerThanSource(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(workspace, "source.mov")
	destination := filepath.Join(workspace, "destination.mp4")
	if err := os.WriteFile(source, []byte("small"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("needlessly much larger"), 0o600); err != nil {
		t.Fatal(err)
	}
	selected := newFFmpegConverter(mediaValidationRunner{}, ffmpegMP4HEVC)
	err := selected.Validate(context.Background(), source, destination)
	if err == nil || !strings.Contains(err.Error(), "is not smaller") {
		t.Fatalf("size validation error = %v", err)
	}
}

func TestAudioOnlyASFIsModernizedAsWMAAudio(t *testing.T) {
	runner := osCommandRunner{}
	selected := newFFmpegConverter(runner, ffmpegFLAC)
	if availability := selected.Availability(context.Background()); !availability.Available {
		t.Skipf("FFmpeg FLAC backend unavailable: %v", availability.Missing)
	}
	workspace := t.TempDir()
	source := filepath.Join(workspace, "recording.wma")
	if _, err := runner.Run(
		context.Background(),
		"ffmpeg",
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", "0.2",
		"-c:a", "wmav2", source,
	); err != nil {
		t.Skipf("could not create WMA fixture: %v", err)
	}
	service := New()
	plan, err := service.Plan(context.Background(), app.ModernizeRequest{Paths: []string{source}, Profile: ProfileArchive})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Recommendations) != 1 || plan.Recommendations[0].SourceFormat != "wma" || plan.Recommendations[0].Category != "audio" || plan.Recommendations[0].TargetProfile != "flac" {
		t.Fatalf("WMA plan = %#v", plan)
	}
	result, err := service.Execute(context.Background(), app.ModernizeRequest{
		Paths:      []string{source},
		Profile:    ProfileArchive,
		Mode:       ModeSuffix,
		ReportPath: filepath.Join(workspace, "report.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted != 1 {
		t.Fatalf("WMA result = %#v", result)
	}
	if err := selected.Validate(context.Background(), source, filepath.Join(workspace, "recording_archive.flac")); err != nil {
		t.Fatalf("WMA/FLAC validation = %v", err)
	}
}

type missingCommandRunner struct{}

func (missingCommandRunner) LookPath(name string) (string, error) {
	return "", errors.New(name + " unavailable")
}

func (missingCommandRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("unavailable")
}

type pdfAvailabilityRunner struct{}

func (pdfAvailabilityRunner) LookPath(name string) (string, error) {
	if name == "gs" {
		return "/test/gs", nil
	}
	return "", errors.New(name + " unavailable")
}

func (pdfAvailabilityRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("unexpected command")
}

type mediaValidationRunner struct{}

func (mediaValidationRunner) LookPath(name string) (string, error) {
	return "/test/" + name, nil
}

func (mediaValidationRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name == "ffprobe" {
		return []byte(`{"streams":[{"codec_name":"hevc","codec_type":"video","codec_tag_string":"hvc1"}]}`), nil
	}
	return nil, nil
}

type libreOfficeTestRunner struct {
	calls [][]string
}

type brokenLibreOfficeRunner struct{}

func (brokenLibreOfficeRunner) LookPath(string) (string, error) {
	return "/test/soffice", nil
}

func (brokenLibreOfficeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("LibreOffice failed to start")
}

func (*libreOfficeTestRunner) LookPath(name string) (string, error) {
	if name == "soffice" {
		return "/test/soffice", nil
	}
	return "", errors.New(name + " unavailable")
}

func (runner *libreOfficeTestRunner) Run(_ context.Context, name string, arguments ...string) ([]byte, error) {
	if len(arguments) == 2 && arguments[0] == "--headless" && arguments[1] == "--version" {
		return []byte("LibreOffice test"), nil
	}
	runner.calls = append(runner.calls, append([]string{name}, arguments...))
	var outputDirectory, target string
	for index, argument := range arguments {
		switch argument {
		case "--outdir":
			if index+1 < len(arguments) {
				outputDirectory = arguments[index+1]
			}
		case "--convert-to":
			if index+1 < len(arguments) {
				target, _, _ = strings.Cut(arguments[index+1], ":")
			}
		}
	}
	if outputDirectory == "" || target == "" {
		return nil, errors.New("missing LibreOffice conversion arguments")
	}
	outputPath := filepath.Join(outputDirectory, "source."+target)
	switch target {
	case "pdf":
		if err := os.WriteFile(outputPath, []byte("%PDF-1.7\n1 0 obj<</Type/Catalog>>endobj\n%%EOF\n"), 0o600); err != nil {
			return nil, err
		}
	case "odt", "ods", "odp", "docx", "xlsx", "pptx":
		if err := writeOfficePackageFile(outputPath, target); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported test target %q", target)
	}
	return []byte("convert source to " + outputPath), nil
}

func writeOfficePackage(t *testing.T, path, format string) {
	t.Helper()
	if err := writeOfficePackageFile(path, format); err != nil {
		t.Fatal(err)
	}
}

func writeOfficePackageFile(path, format string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(file)
	entries := map[string]string{}
	switch format {
	case "odt":
		entries["mimetype"] = "application/vnd.oasis.opendocument.text"
		entries["content.xml"] = `<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"/>`
	case "ods":
		entries["mimetype"] = "application/vnd.oasis.opendocument.spreadsheet"
		entries["content.xml"] = `<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"/>`
	case "odp":
		entries["mimetype"] = "application/vnd.oasis.opendocument.presentation"
		entries["content.xml"] = `<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"/>`
	case "docx":
		entries["[Content_Types].xml"] = `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`
		entries["word/document.xml"] = `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"/>`
	case "xlsx":
		entries["[Content_Types].xml"] = `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`
		entries["xl/workbook.xml"] = `<workbook/>`
	case "pptx":
		entries["[Content_Types].xml"] = `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/></Types>`
		entries["ppt/presentation.xml"] = `<presentation/>`
	default:
		archive.Close()
		file.Close()
		return fmt.Errorf("unsupported office package %q", format)
	}
	for name, contents := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			archive.Close()
			file.Close()
			return err
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			archive.Close()
			file.Close()
			return err
		}
	}
	if err := archive.Close(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func writeBMP(t *testing.T, path string, value image.Image) {
	t.Helper()
	file, err := os.Create(path)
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

func writeWAV(t *testing.T, path string) {
	t.Helper()
	const samples = 800
	dataSize := samples * 2
	data := make([]byte, 44+dataSize)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(36+dataSize))
	copy(data[8:12], "WAVE")
	copy(data[12:16], "fmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], 8000)
	binary.LittleEndian.PutUint32(data[28:32], 16000)
	binary.LittleEndian.PutUint16(data[32:34], 2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(dataSize))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
