package modernize

import (
	"fmt"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/inspection"
)

const (
	VideoCodecH264 = "h264"
	VideoCodecHEVC = "hevc"
	VideoCodecAV1  = "av1"
	VideoCodecFFV1 = "ffv1"

	VideoContainerMP4  = "mp4"
	VideoContainerWebM = "webm"
	VideoContainerMKV  = "mkv"
)

type videoOptions struct {
	codec               string
	container           string
	manual              bool
	compressionExplicit bool
}

func resolveVideoOptions(profile, rawCodec, rawContainer string, compressionExplicit bool) (videoOptions, error) {
	defaultCodec, defaultContainer := profileVideoDefaults(profile)
	codec, err := normalizeVideoCodec(rawCodec)
	if err != nil {
		return videoOptions{}, err
	}
	container, err := normalizeVideoContainer(rawContainer)
	if err != nil {
		return videoOptions{}, err
	}
	if codec == "" {
		codec = defaultCodec
	}
	if container == "" {
		if strings.TrimSpace(rawCodec) != "" {
			container = defaultVideoContainer(codec)
		} else {
			container = defaultContainer
		}
	}
	if err := validateVideoCombination(codec, container); err != nil {
		return videoOptions{}, err
	}
	if compressionExplicit && codec == VideoCodecFFV1 {
		return videoOptions{}, fmt.Errorf("--compression-level cannot be used with lossless video codec ffv1")
	}
	return videoOptions{
		codec:               codec,
		container:           container,
		manual:              strings.TrimSpace(rawCodec) != "" || strings.TrimSpace(rawContainer) != "" || compressionExplicit,
		compressionExplicit: compressionExplicit,
	}, nil
}

func profileVideoDefaults(profile string) (string, string) {
	switch profile {
	case ProfileArchive:
		return VideoCodecFFV1, VideoContainerMKV
	case ProfileBalanced:
		return VideoCodecHEVC, VideoContainerMP4
	case ProfileCompact:
		return VideoCodecAV1, VideoContainerWebM
	default:
		return VideoCodecH264, VideoContainerMP4
	}
}

func normalizeVideoCodec(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", nil
	case "h264", "avc", "h.264":
		return VideoCodecH264, nil
	case "hevc", "h265", "h.265":
		return VideoCodecHEVC, nil
	case "av1":
		return VideoCodecAV1, nil
	case "ffv1":
		return VideoCodecFFV1, nil
	default:
		return "", fmt.Errorf("unknown video codec %q (use h264, hevc, av1, or ffv1)", value)
	}
}

func normalizeVideoContainer(value string) (string, error) {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), ".")) {
	case "":
		return "", nil
	case "mp4", "mpeg4":
		return VideoContainerMP4, nil
	case "webm":
		return VideoContainerWebM, nil
	case "mkv", "matroska":
		return VideoContainerMKV, nil
	default:
		return "", fmt.Errorf("unknown video container %q (use mp4, webm, or mkv)", value)
	}
}

func defaultVideoContainer(codec string) string {
	switch codec {
	case VideoCodecH264, VideoCodecHEVC:
		return VideoContainerMP4
	case VideoCodecAV1:
		return VideoContainerWebM
	default:
		return VideoContainerMKV
	}
}

func validateVideoCombination(codec, container string) error {
	valid := false
	switch container {
	case VideoContainerMP4:
		valid = codec == VideoCodecH264 || codec == VideoCodecHEVC || codec == VideoCodecAV1
	case VideoContainerWebM:
		valid = codec == VideoCodecAV1
	case VideoContainerMKV:
		valid = codec == VideoCodecFFV1
	}
	if valid {
		return nil
	}
	return fmt.Errorf("video codec %q cannot be used with container %q", codec, container)
}

func (value videoOptions) targetProfile() string {
	return value.container + "-" + value.codec
}

func policyForVideoOptions(value videoOptions, detected inspection.FileFormat, videoCodecs, audioCodecs []string) (policy, bool) {
	if !value.manual {
		return policy{}, false
	}
	if !value.compressionExplicit && sourceAlreadyMatchesVideoTarget(detected.Format, value, videoCodecs) {
		return policy{}, false
	}
	if !value.compressionExplicit && value.container == VideoContainerMP4 {
		if targetProfile, found := mp4CopyProfileForCodec(videoCodecs, audioCodecs, value.codec); found {
			return policy{
				category:      "video",
				targetFormat:  VideoContainerMP4,
				targetProfile: targetProfile,
				safety:        SafetyLossless,
				rationale:     "The requested video codec is already present and the streams are compatible with MP4. GoArchive copies them without audiovisual generation loss instead of transcoding them again.",
			}, true
		}
	}
	if value.codec == VideoCodecFFV1 {
		return policy{
			category:      "video",
			targetFormat:  VideoContainerMKV,
			targetProfile: "mkv-ffv1",
			safety:        SafetyDecodedLoss,
			rationale:     "FFV1 with FLAC in Matroska preserves decoded frames and audio losslessly. The output can be much larger and is intended as a preservation master rather than a general playback copy.",
		}, true
	}
	return policy{
		category:      "video",
		targetFormat:  value.container,
		targetProfile: value.targetProfile(),
		safety:        SafetyLossy,
		rationale:     videoTargetRationale(value),
	}, true
}

func sourceAlreadyMatchesVideoTarget(format string, target videoOptions, videoCodecs []string) bool {
	return strings.EqualFold(format, target.container) && allCodecsAre(videoCodecs, target.codec)
}

func videoTargetRationale(value videoOptions) string {
	switch value.targetProfile() {
	case "mp4-h264":
		return "H.264/AVC with AAC in MP4 prioritizes broad playback support. Transcoding is lossy, and GoArchive only publishes an output that is smaller than its source."
	case "mp4-hevc":
		return "HEVC/H.265 with AAC in MP4 uses the hvc1 tag for Apple Finder and QuickTime compatibility while improving compression over H.264. Transcoding is lossy, and GoArchive only publishes a smaller output."
	case "mp4-av1":
		return "AV1 with AAC in MP4 combines high compression with an ISO base media container. Playback support is less universal than H.264 or HEVC, especially on older devices. Transcoding is lossy, and GoArchive only publishes a smaller output."
	default:
		return "AV1 with Opus in WebM is an open, modern high-compression target. Encoding is CPU intensive and lossy, and GoArchive only publishes a smaller output."
	}
}

func mp4CopyProfileForCodec(videoCodecs, audioCodecs []string, codec string) (string, bool) {
	if len(videoCodecs) != 1 || !strings.EqualFold(videoCodecs[0], codec) ||
		!allCodecsIn(audioCodecs, "aac", "alac", "mp3", "ac3", "eac3") {
		return "", false
	}
	return "mp4-copy-" + codec, true
}
