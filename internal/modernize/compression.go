package modernize

import (
	"fmt"
)

const defaultCompactCompressionLevel = 5

type compactCompression struct {
	Level        int
	VideoCRF     int
	VideoPreset  int
	ImageQuality int
	ImageMethod  int
}

func normalizeCompactCompression(profile string, requested int) (compactCompression, error) {
	if profile != ProfileCompact {
		if requested != 0 {
			return compactCompression{}, fmt.Errorf("--compression-level is only valid with --profile compact")
		}
		return compactCompressionForLevel(defaultCompactCompressionLevel), nil
	}
	if requested == 0 {
		requested = defaultCompactCompressionLevel
	}
	if requested < 1 || requested > 9 {
		return compactCompression{}, fmt.Errorf("compact compression level must be between 1 and 9")
	}
	return compactCompressionForLevel(requested), nil
}

func compactCompressionForLevel(level int) compactCompression {
	videoCRF := [...]int{0, 18, 21, 24, 27, 30, 34, 38, 43, 48}
	videoPreset := [...]int{0, 8, 8, 7, 7, 6, 6, 5, 5, 4}
	imageQuality := [...]int{0, 95, 90, 85, 80, 75, 68, 60, 50, 40}
	imageMethod := [...]int{0, 4, 4, 5, 5, 5, 6, 6, 6, 6}
	return compactCompression{
		Level:        level,
		VideoCRF:     videoCRF[level],
		VideoPreset:  videoPreset[level],
		ImageQuality: imageQuality[level],
		ImageMethod:  imageMethod[level],
	}
}

func describeCompactCompression(profile string, selected policy, compression compactCompression) policy {
	if profile != ProfileCompact {
		return selected
	}
	var detail string
	switch selected.targetProfile {
	case "webp-lossy":
		detail = fmt.Sprintf(
			"Compact compression level %d uses WebP quality %d and encoder method %d. ",
			compression.Level,
			compression.ImageQuality,
			compression.ImageMethod,
		)
	case "webm-av1":
		detail = fmt.Sprintf(
			"Compact compression level %d uses AV1 CRF %d and SVT-AV1 preset %d. ",
			compression.Level,
			compression.VideoCRF,
			compression.VideoPreset,
		)
	}
	selected.rationale = detail + selected.rationale
	return selected
}
