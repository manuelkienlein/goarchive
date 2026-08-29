package modernize

import (
	"fmt"
	"strings"
)

const defaultCompressionLevel = 5

const (
	EncodingSpeedFast     = "fast"
	EncodingSpeedBalanced = "balanced"
	EncodingSpeedSlow     = "slow"

	ValidationFull     = "full"
	ValidationStandard = "standard"
)

type compressionSettings struct {
	Level         int
	H264CRF       int
	HEVCCRF       int
	AV1CRF        int
	H26xPreset    string
	AV1Preset     int
	ImageQuality  int
	ImageMethod   int
	EncodingSpeed string
}

func normalizeCompression(requested int) (compressionSettings, error) {
	if requested == 0 {
		requested = defaultCompressionLevel
	}
	if requested < 1 || requested > 9 {
		return compressionSettings{}, fmt.Errorf("compression level must be between 1 and 9")
	}
	return compressionForLevel(requested), nil
}

func compressionForLevel(level int) compressionSettings {
	h264CRF := [...]int{0, 16, 18, 20, 21, 22, 25, 28, 32, 36}
	hevcCRF := [...]int{0, 18, 20, 22, 24, 27, 30, 33, 37, 41}
	av1CRF := [...]int{0, 18, 21, 24, 27, 30, 34, 38, 43, 48}
	imageQuality := [...]int{0, 95, 90, 85, 80, 75, 68, 60, 50, 40}
	imageMethod := [...]int{0, 4, 4, 5, 5, 5, 6, 6, 6, 6}
	return compressionSettings{
		Level:         level,
		H264CRF:       h264CRF[level],
		HEVCCRF:       hevcCRF[level],
		AV1CRF:        av1CRF[level],
		H26xPreset:    "medium",
		AV1Preset:     6,
		ImageQuality:  imageQuality[level],
		ImageMethod:   imageMethod[level],
		EncodingSpeed: EncodingSpeedBalanced,
	}
}

func normalizeEncodingSpeed(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", EncodingSpeedBalanced:
		return EncodingSpeedBalanced, nil
	case EncodingSpeedFast:
		return EncodingSpeedFast, nil
	case EncodingSpeedSlow:
		return EncodingSpeedSlow, nil
	default:
		return "", fmt.Errorf("unknown encoding speed %q (use fast, balanced, or slow)", value)
	}
}

func applyEncodingSpeed(settings compressionSettings, speed string) compressionSettings {
	settings.EncodingSpeed = speed
	switch speed {
	case EncodingSpeedFast:
		settings.H26xPreset = "fast"
		settings.AV1Preset = 8
	case EncodingSpeedSlow:
		settings.H26xPreset = "slow"
		settings.AV1Preset = 4
	default:
		settings.H26xPreset = "medium"
		settings.AV1Preset = 6
	}
	return settings
}

func normalizeValidationLevel(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", ValidationFull:
		return ValidationFull, nil
	case ValidationStandard:
		return ValidationStandard, nil
	default:
		return "", fmt.Errorf("unknown validation level %q (use full or standard)", value)
	}
}

func describeCompression(selected policy, compression compressionSettings) policy {
	var detail string
	switch selected.targetProfile {
	case "webp-lossy":
		detail = fmt.Sprintf(
			"Compact compression level %d uses WebP quality %d and encoder method %d. ",
			compression.Level,
			compression.ImageQuality,
			compression.ImageMethod,
		)
	case "mp4-h264":
		detail = fmt.Sprintf(
			"Compression level %d uses H.264 CRF %d with %s encoding (preset %s). ",
			compression.Level,
			compression.H264CRF,
			compression.EncodingSpeed,
			compression.H26xPreset,
		)
	case "mp4-hevc":
		detail = fmt.Sprintf(
			"Compression level %d uses HEVC CRF %d with %s encoding (preset %s). ",
			compression.Level,
			compression.HEVCCRF,
			compression.EncodingSpeed,
			compression.H26xPreset,
		)
	case "webm-av1", "mp4-av1":
		detail = fmt.Sprintf(
			"Compression level %d uses AV1 CRF %d with %s encoding (SVT-AV1 preset %d). ",
			compression.Level,
			compression.AV1CRF,
			compression.EncodingSpeed,
			compression.AV1Preset,
		)
	}
	selected.rationale = detail + selected.rationale
	return selected
}
