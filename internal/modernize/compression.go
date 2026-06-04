package modernize

import (
	"fmt"
)

const defaultCompressionLevel = 5

type compressionSettings struct {
	Level        int
	H264CRF      int
	HEVCCRF      int
	AV1CRF       int
	H26xPreset   string
	AV1Preset    int
	ImageQuality int
	ImageMethod  int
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
	h26xPreset := [...]string{"", "medium", "medium", "medium", "medium", "medium", "slow", "slow", "slow", "slower"}
	av1Preset := [...]int{0, 8, 8, 7, 7, 6, 6, 5, 5, 4}
	imageQuality := [...]int{0, 95, 90, 85, 80, 75, 68, 60, 50, 40}
	imageMethod := [...]int{0, 4, 4, 5, 5, 5, 6, 6, 6, 6}
	return compressionSettings{
		Level:        level,
		H264CRF:      h264CRF[level],
		HEVCCRF:      hevcCRF[level],
		AV1CRF:       av1CRF[level],
		H26xPreset:   h26xPreset[level],
		AV1Preset:    av1Preset[level],
		ImageQuality: imageQuality[level],
		ImageMethod:  imageMethod[level],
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
			"Compression level %d uses H.264 CRF %d and preset %s. ",
			compression.Level,
			compression.H264CRF,
			compression.H26xPreset,
		)
	case "mp4-hevc":
		detail = fmt.Sprintf(
			"Compression level %d uses HEVC CRF %d and preset %s. ",
			compression.Level,
			compression.HEVCCRF,
			compression.H26xPreset,
		)
	case "webm-av1", "mp4-av1":
		detail = fmt.Sprintf(
			"Compression level %d uses AV1 CRF %d and SVT-AV1 preset %d. ",
			compression.Level,
			compression.AV1CRF,
			compression.AV1Preset,
		)
	}
	selected.rationale = detail + selected.rationale
	return selected
}
