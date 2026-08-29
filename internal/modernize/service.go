// Package modernize analyzes file-format risk and performs explicit,
// validated migrations into archival or space-efficient target formats.
package modernize

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/inspection"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

type Service struct {
	runner    commandRunner
	now       func() time.Time
	publisher provenancePublisher
}

func New() *Service {
	return &Service{runner: osCommandRunner{}, now: time.Now, publisher: publishProvenance}
}

type analyzedFile struct {
	path         string
	info         os.FileInfo
	detected     inspection.FileFormat
	videoCodecs  []string
	audioCodecs  []string
	policy       policy
	converter    converter
	availability converterAvailability
}

type scannedFile struct {
	path     string
	info     os.FileInfo
	detected inspection.FileFormat
}

type scanResult struct {
	profile             string
	allFiles            []scannedFile
	files               []analyzedFile
	walkedDirectories   []string
	plan                app.ModernizePlan
	recommendationIndex map[string]int
}

func (service *Service) Plan(ctx context.Context, request app.ModernizeRequest) (app.ModernizePlan, error) {
	result, err := service.scan(ctx, request)
	if err != nil {
		return app.ModernizePlan{}, err
	}
	return result.plan, nil
}

func (service *Service) scan(ctx context.Context, request app.ModernizeRequest) (scanResult, error) {
	if service.runner == nil {
		return scanResult{}, fmt.Errorf("modernization command runner is not configured")
	}
	profile, err := normalizeProfile(request.Profile)
	if err != nil {
		return scanResult{}, err
	}
	compression, err := normalizeCompression(request.CompressionLevel)
	if err != nil {
		return scanResult{}, err
	}
	encodingSpeed, err := normalizeEncodingSpeed(request.EncodingSpeed)
	if err != nil {
		return scanResult{}, err
	}
	compression = applyEncodingSpeed(compression, encodingSpeed)
	validationLevel, err := normalizeValidationLevel(request.ValidationLevel)
	if err != nil {
		return scanResult{}, err
	}
	video, err := resolveVideoOptions(
		profile,
		request.VideoCodec,
		request.VideoContainer,
		request.CompressionLevel != 0,
	)
	if err != nil {
		return scanResult{}, err
	}
	overrides, err := normalizeRuleOverrides(request.Rules)
	if err != nil {
		return scanResult{}, err
	}
	excluded, excludedFormats, err := normalizeExcludedFormats(request.ExcludeFormats)
	if err != nil {
		return scanResult{}, err
	}
	pdfICCProfile, err := normalizeExplicitPath(request.PDFICCProfile)
	if err != nil {
		return scanResult{}, fmt.Errorf("resolve PDF/A ICC profile: %w", err)
	}
	registry := defaultConverters(service.runner, pdfICCProfile, request.StrictPDFA, compression, validationLevel)
	availabilityCache := make(map[string]converterAvailability)
	result := scanResult{
		profile:             profile,
		recommendationIndex: make(map[string]int),
	}
	result.plan.Policy = app.ModernizePolicySummary{
		Name:             request.PolicyName,
		Profile:          profile,
		CompressionLevel: compression.Level,
		VideoCodec:       video.codec,
		VideoContainer:   video.container,
		EncodingSpeed:    encodingSpeed,
		ValidationLevel:  validationLevel,
		StrictOSMetadata: request.StrictOSMetadata,
		Rules:            cloneRules(overrides),
		ExcludeFormats:   excludedFormats,
		PDFAICCProfile:   pdfICCProfile,
		StrictPDFA:       request.StrictPDFA,
	}
	detectTracker := progress.NewTracker(request.Progress, progress.PhaseDetect, "format and codec analysis", 0)
	skip := func(path string, info os.FileInfo) (bool, error) {
		if request.StrictOSMetadata || !inspection.IsOSMetadata(path, info) {
			return false, nil
		}
		result.plan.IgnoredMetadata++
		return true, nil
	}
	walked, err := inspection.WalkFilesWithProgressFiltered(ctx, request.Paths, request.FollowSymlinks, request.Progress, skip, func(path string, info os.FileInfo) error {
		result.plan.ScannedFiles++
		result.plan.ScannedBytes += info.Size()
		detectTracker.SetDetail(path)
		detected, err := inspection.DetectFormat(path)
		if err != nil {
			return err
		}
		detectTracker.Add(1)
		result.allFiles = append(result.allFiles, scannedFile{path: path, info: info, detected: detected})
		if _, found := excluded[strings.ToLower(detected.Format)]; found {
			result.plan.Excluded++
			return nil
		}
		if normalizedMediaType(detected.MediaType) == "application/pdf" && pdfClaimsPDFA(path) {
			result.plan.Current++
			return nil
		}
		var videoCodecs, audioCodecs []string
		if isVideo(normalizedMediaType(detected.MediaType)) {
			var probed bool
			videoCodecs, audioCodecs, probed = probeMediaCodecs(ctx, service.runner, path)
			if probed && len(videoCodecs) == 0 && normalizedMediaType(detected.MediaType) == "video/x-ms-asf" {
				detected.Format = "wma"
				detected.MediaType = "audio/x-ms-wma"
			}
		}
		if _, found := excluded[strings.ToLower(detected.Format)]; found {
			result.plan.Excluded++
			return nil
		}
		selected, found := policyFor(profile, detected, videoCodecs, audioCodecs)
		sourceMediaType := normalizedMediaType(detected.MediaType)
		if isVideo(sourceMediaType) && video.manual {
			selected, found = policyForVideoOptions(video, detected, videoCodecs, audioCodecs)
		}
		var selectedConverter converter
		var registered bool
		if found {
			selectedConverter, registered = registry[converterKey{
				sourceMediaType: sourceMediaType,
				targetProfile:   selected.targetProfile,
			}]
		}
		if override, overridden := overrides[strings.ToLower(detected.Format)]; overridden {
			targetProfile := resolveTargetAlias(normalizedMediaType(detected.MediaType), override)
			selectedConverter, registered = registry[converterKey{
				sourceMediaType: sourceMediaType,
				targetProfile:   targetProfile,
			}]
			if !registered {
				return fmt.Errorf("rule %s=%s has no registered converter for media type %s", detected.Format, override, detected.MediaType)
			}
			if !found {
				selected = policy{
					category:  categoryForMediaType(sourceMediaType),
					rationale: "An explicit user rule selects a conversion for a format that the active profile otherwise considers current.",
				}
			}
			selected.targetProfile = targetProfile
			selected.targetFormat = selectedConverter.TargetFormat()
			selected.safety = SafetyReview
			selected.rationale = "A user rule overrides the built-in profile. Validate the result for this collection before applying it broadly. " + selected.rationale
			found = true
		}
		selected = describeCompression(selected, compression)
		if !found {
			if detected.Format == "unknown" || sourceMediaType == "application/octet-stream" {
				result.plan.Unknown++
			} else {
				result.plan.Current++
			}
			return nil
		}

		availability := converterAvailability{Missing: []string{"no automatic converter"}}
		if registered {
			cacheKey := selectedConverter.Name()
			if cached, exists := availabilityCache[cacheKey]; exists {
				availability = cached
			} else {
				availability = selectedConverter.Availability(ctx)
				availabilityCache[cacheKey] = availability
			}
		}
		item := analyzedFile{
			path:         path,
			info:         info,
			detected:     detected,
			videoCodecs:  videoCodecs,
			audioCodecs:  audioCodecs,
			policy:       selected,
			converter:    selectedConverter,
			availability: availability,
		}
		result.files = append(result.files, item)
		result.plan.Candidates++
		result.plan.CandidateBytes += info.Size()
		if availability.Available {
			result.plan.Ready++
		} else {
			result.plan.Unavailable++
		}
		result.addRecommendation(item)
		return nil
	})
	if err != nil {
		return scanResult{}, err
	}
	detectTracker.Done()
	result.walkedDirectories = walked.PhysicalDirectories
	sort.Slice(result.allFiles, func(i, j int) bool { return result.allFiles[i].path < result.allFiles[j].path })
	sort.Slice(result.files, func(i, j int) bool { return result.files[i].path < result.files[j].path })
	sort.Slice(result.plan.Recommendations, func(i, j int) bool {
		left, right := result.plan.Recommendations[i], result.plan.Recommendations[j]
		if left.Category != right.Category {
			return left.Category < right.Category
		}
		if left.SourceFormat != right.SourceFormat {
			return left.SourceFormat < right.SourceFormat
		}
		return left.TargetProfile < right.TargetProfile
	})
	return result, nil
}

func categoryForMediaType(mediaType string) string {
	switch {
	case strings.HasPrefix(mediaType, "image/"):
		return "image"
	case strings.HasPrefix(mediaType, "audio/"):
		return "audio"
	case isVideo(mediaType):
		return "video"
	case mediaType == "application/pdf" || strings.HasPrefix(mediaType, "text/"):
		return "document"
	default:
		return "file"
	}
}

func (result *scanResult) addRecommendation(item analyzedFile) {
	converterName := "advisory-only"
	if item.converter != nil {
		converterName = item.converter.Name()
	}
	sourceCodecs := displayMediaCodecs(item.videoCodecs, item.audioCodecs)
	codecKey := strings.Join(sourceCodecs, ",")
	key := strings.Join([]string{
		item.policy.category,
		item.detected.Format,
		item.detected.MediaType,
		codecKey,
		item.policy.targetProfile,
		item.policy.safety,
		converterName,
		fmt.Sprint(item.availability.Available),
		strings.Join(item.availability.Missing, ","),
	}, "\x00")
	if index, found := result.recommendationIndex[key]; found {
		recommendation := &result.plan.Recommendations[index]
		recommendation.Files++
		recommendation.Bytes += item.info.Size()
		return
	}
	recommendation := app.ModernizeRecommendation{
		Category:      item.policy.category,
		SourceFormat:  item.detected.Format,
		MediaType:     item.detected.MediaType,
		SourceCodecs:  sourceCodecs,
		TargetFormat:  item.policy.targetFormat,
		TargetProfile: item.policy.targetProfile,
		Profile:       result.profile,
		Safety:        item.policy.safety,
		Rationale:     item.policy.rationale,
		Converter:     converterName,
		Available:     item.availability.Available,
		Missing:       append([]string(nil), item.availability.Missing...),
		Files:         1,
		Bytes:         item.info.Size(),
	}
	result.recommendationIndex[key] = len(result.plan.Recommendations)
	result.plan.Recommendations = append(result.plan.Recommendations, recommendation)
}

func normalizeRuleOverrides(values map[string]string) (map[string]string, error) {
	result := make(map[string]string, len(values))
	keys := make([]string, 0, len(values))
	for source := range values {
		keys = append(keys, source)
	}
	sort.Strings(keys)
	for _, rawSource := range keys {
		rawTarget := values[rawSource]
		source := normalizeFormatName(rawSource)
		target := strings.ToLower(strings.TrimSpace(rawTarget))
		if source == "" || target == "" {
			return nil, fmt.Errorf("invalid modernization rule %q=%q (source and target must not be empty)", rawSource, rawTarget)
		}
		if _, duplicate := result[source]; duplicate {
			return nil, fmt.Errorf("duplicate modernization rule for %q", source)
		}
		result[source] = target
	}
	return result, nil
}

func normalizeExcludedFormats(values []string) (map[string]struct{}, []string, error) {
	result := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := normalizeFormatName(raw)
		if value == "" {
			return nil, nil, errors.New("excluded format must not be empty")
		}
		result[value] = struct{}{}
	}
	normalized := make([]string, 0, len(result))
	for value := range result {
		normalized = append(normalized, value)
	}
	sort.Strings(normalized)
	return result, normalized, nil
}

func normalizeFormatName(value string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "."))
}

func cloneRules(values map[string]string) map[string]string {
	result := make(map[string]string, len(values))
	for source, target := range values {
		result[source] = target
	}
	return result
}

func normalizeExplicitPath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}
