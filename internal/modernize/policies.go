package modernize

import (
	"fmt"
	"mime"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/inspection"
)

const (
	ProfileArchive    = "archive"
	ProfileCompatible = "compatible"
	ProfileBalanced   = "balanced"
	ProfileCompact    = "compact"

	ModeDirectory = "directory"
	ModeSuffix    = "suffix"
	ModeReplace   = "replace"

	SafetyLossless    = "lossless"
	SafetyDecodedLoss = "decoded-lossless"
	SafetyLossy       = "lossy"
	SafetyReview      = "review"
)

type policy struct {
	category      string
	targetFormat  string
	targetProfile string
	safety        string
	rationale     string
}

func normalizeProfile(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ProfileCompatible, nil
	}
	switch value {
	case ProfileArchive, ProfileCompatible, ProfileBalanced, ProfileCompact:
		return value, nil
	default:
		return "", fmt.Errorf("unknown modernization profile %q (use archive, compatible, balanced, or compact)", value)
	}
}

func normalizeMode(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ModeDirectory, nil
	}
	switch value {
	case ModeDirectory, ModeSuffix, ModeReplace:
		return value, nil
	case "in-place", "inplace":
		return ModeReplace, nil
	default:
		return "", fmt.Errorf("unknown output mode %q (use directory, suffix, or replace)", value)
	}
}

func policyFor(profile string, detected inspection.FileFormat, videoCodecs, audioCodecs []string) (policy, bool) {
	mediaType := normalizedMediaType(detected.MediaType)
	if profile == ProfileCompact && isCompactRaster(mediaType) {
		return policy{
			category:      "image",
			targetFormat:  "webp",
			targetProfile: "webp-lossy",
			safety:        SafetyLossy,
			rationale:     "Lossy WebP provides substantially better compression than many legacy and common still-image formats. Pixel dimensions and decodability are validated, and GoArchive rejects an output that is not smaller than its source. Embedded metadata and some color-management information are not preserved.",
		}, true
	}
	switch mediaType {
	case "image/bmp", "image/x-ms-bmp":
		return policy{
			category:      "image",
			targetFormat:  "png",
			targetProfile: "png",
			safety:        SafetyLossless,
			rationale:     "BMP is uncompressed or weakly compressed. PNG preserves every raster pixel losslessly and is broadly supported.",
		}, true
	case "image/x-tga", "image/x-targa", "image/x-pcx", "image/x-sgi", "image/x-sun-raster", "image/x-xpixmap", "image/x-portable-bitmap", "image/x-portable-graymap", "image/x-portable-pixmap":
		return policy{
			category:      "image",
			targetFormat:  "png",
			targetProfile: "png",
			safety:        SafetyDecodedLoss,
			rationale:     "This legacy raster format has limited current tooling. PNG preserves the decoded pixels losslessly; color profiles, palettes, resource forks, and format-specific metadata still require review.",
		}, true
	case "image/vnd.adobe.photoshop":
		return policy{
			category:      "image",
			targetFormat:  "tiff-or-psd",
			targetProfile: "manual-layered-image",
			safety:        SafetyReview,
			rationale:     "PSD is application-oriented rather than a preservation master. A flattened TIFF or PNG loses layers, masks, and editing state, so GoArchive reports it but does not convert it automatically.",
		}, true
	case "application/pdf":
		return policy{
			category:      "document",
			targetFormat:  "pdf",
			targetProfile: "pdfa-2b",
			safety:        SafetyReview,
			rationale:     "Ordinary PDF does not guarantee embedded fonts, color intent, or long-term constraints. PDF/A-2b targets reliable visual reproduction; links, annotations, forms, signatures, and other non-page content require review.",
		}, true
	case "application/postscript":
		return policy{
			category:      "document",
			targetFormat:  "pdf",
			targetProfile: "pdfa-2b",
			safety:        SafetyReview,
			rationale:     "PostScript depends on an interpreter and may execute complex procedures. PDF/A-2b captures the rendered pages in a constrained document, but interactive behavior and non-page semantics are not preserved.",
		}, true
	}

	if isUncompressedAudio(mediaType) {
		if profile == ProfileArchive {
			return policy{
				category:      "audio",
				targetFormat:  "flac",
				targetProfile: "flac",
				safety:        SafetyLossless,
				rationale:     "Uncompressed or legacy audio is stored as FLAC. PCM samples remain lossless while file size is usually reduced substantially.",
			}, true
		}
		return policy{
			category:      "audio",
			targetFormat:  "m4a",
			targetProfile: "m4a-aac",
			safety:        SafetyLossy,
			rationale:     "AAC in an MPEG-4 audio container provides much smaller files and broad playback support, but it is lossy. Use the archive profile when sample-perfect preservation matters.",
		}, true
	}
	if mediaType == "audio/x-ms-wma" {
		if profile == ProfileArchive {
			return policy{
				category:      "audio",
				targetFormat:  "flac",
				targetProfile: "flac",
				safety:        SafetyDecodedLoss,
				rationale:     "WMA has limited long-term openness. FLAC preserves the decoded samples without another lossy step, but cannot recover information already discarded by WMA and may be larger.",
			}, true
		}
		return policy{
			category:      "audio",
			targetFormat:  "m4a",
			targetProfile: "m4a-aac",
			safety:        SafetyLossy,
			rationale:     "AAC in M4A improves playback availability, but transcoding WMA introduces another lossy generation. Keep the original when quality or evidential integrity matters.",
		}, true
	}

	if isVideo(mediaType) {
		if profile != ProfileCompact && !legacyVideo(detected.Format, videoCodecs) {
			return policy{}, false
		}
		switch profile {
		case ProfileArchive:
			return policy{
				category:      "video",
				targetFormat:  "mkv",
				targetProfile: "mkv-ffv1",
				safety:        SafetyDecodedLoss,
				rationale:     "Legacy video is decoded and stored as FFV1 with FLAC in Matroska. Frames are lossless after decoding, but original compressed bitstreams and some container-specific metadata cannot be reconstructed and output may be larger.",
			}, true
		case ProfileCompatible:
			if targetProfile, found := mp4CopyProfile(videoCodecs, audioCodecs, false); found {
				return policy{
					category:      "video",
					targetFormat:  "mp4",
					targetProfile: targetProfile,
					safety:        SafetyLossless,
					rationale:     "The H.264 video and compatible audio streams are copied unchanged into MP4. This preserves audiovisual quality and provides broad playback support across current operating systems, browsers, TVs, and mobile devices.",
				}, true
			}
			return policy{
				category:      "video",
				targetFormat:  "mp4",
				targetProfile: "mp4-h264",
				safety:        SafetyLossy,
				rationale:     "H.264/AVC with AAC in MP4 prioritizes broad playback support for mass conversion. GoArchive rejects the result if it is not smaller than the source. Transcoding is lossy and subtitles or auxiliary streams may need separate handling.",
			}, true
		case ProfileBalanced:
			if targetProfile, found := mp4CopyProfile(videoCodecs, audioCodecs, true); found {
				return policy{
					category:      "video",
					targetFormat:  "mp4",
					targetProfile: targetProfile,
					safety:        SafetyLossless,
					rationale:     "The video and audio streams already use modern MP4-compatible codecs. GoArchive copies them unchanged, preserving quality and elementary-stream size. HEVC receives the widely recognized hvc1 tag for compatible players, including Apple software.",
				}, true
			}
			return policy{
				category:      "video",
				targetFormat:  "mp4",
				targetProfile: "mp4-hevc",
				safety:        SafetyLossy,
				rationale:     "HEVC/H.265 tagged for Apple playback with AAC in MP4 improves compression and Finder/QuickTime compatibility compared with many legacy codecs. GoArchive rejects the result if it is not smaller than the source. Transcoding is lossy and subtitles or auxiliary streams may need separate handling.",
			}, true
		default:
			if allCodecsAre(videoCodecs, "av1") {
				return policy{}, false
			}
			return policy{
				category:      "video",
				targetFormat:  "webm",
				targetProfile: "webm-av1",
				safety:        SafetyLossy,
				rationale:     "AV1 with Opus in WebM is an open, modern high-compression target. Encoding is CPU intensive and transcoding is lossy.",
			}, true
		}
	}

	if mediaType == "text/rtf" || mediaType == "application/rtf" {
		return policy{
			category:      "document",
			targetFormat:  "odt",
			targetProfile: "odt",
			safety:        SafetyReview,
			rationale:     "The Pure-Go RTF converter preserves the supported document structure without an external Office installation. Colors, unusual control words, complex tables, freely positioned layout, embedded pictures, and OLE objects may not map completely and require comparison with the original.",
		}, true
	}
	if target, found := legacyDocumentTarget(mediaType); found {
		return policy{
			category:      "document",
			targetFormat:  target,
			targetProfile: target,
			safety:        SafetyReview,
			rationale:     "GoArchive can migrate this legacy office format with the selected native or application-aware converter. Layout, formulas, macros, embedded objects, links, and substituted fonts still require manual validation against the original.",
		}, true
	}
	if mediaType == "application/vnd.ms-publisher" || mediaType == "application/x-ole-storage" {
		return policy{
			category:      "document",
			targetFormat:  "application-aware-open-format",
			targetProfile: "manual-application-aware-open-format",
			safety:        SafetyReview,
			rationale:     "This compound office format needs an application-aware migration and semantic validation. GoArchive reports it, but no unambiguous automatic target is enabled.",
		}, true
	}
	if mediaType == "application/vnd.rar" || mediaType == "application/x-rar-compressed" {
		return policy{
			category:      "archive",
			targetFormat:  "zip-or-tar",
			targetProfile: "manual-open-archive",
			safety:        SafetyReview,
			rationale:     "RAR depends on a less open ecosystem. Repacking may change timestamps, permissions, comments, encryption, and recovery records, so it is reported for a deliberate archive-aware migration.",
		}, true
	}
	if target, found := advisoryLegacyTarget(mediaType); found {
		return policy{
			category:      "document",
			targetFormat:  target,
			targetProfile: "manual-" + target,
			safety:        SafetyReview,
			rationale:     "This format needs an application-aware migration and semantic validation. GoArchive reports it but deliberately does not flatten or reinterpret it automatically.",
		}, true
	}
	return policy{}, false
}

func normalizedMediaType(value string) string {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(value))
	if err != nil {
		return strings.ToLower(strings.TrimSpace(value))
	}
	return strings.ToLower(mediaType)
}

func isUncompressedAudio(mediaType string) bool {
	switch mediaType {
	case "audio/wav", "audio/x-wav", "audio/aiff", "audio/x-aiff", "audio/basic":
		return true
	default:
		return false
	}
}

func isCompactRaster(mediaType string) bool {
	switch mediaType {
	case "image/bmp", "image/x-ms-bmp", "image/jpeg", "image/png", "image/tiff",
		"image/x-tga", "image/x-targa", "image/x-pcx", "image/x-sgi", "image/x-sun-raster",
		"image/x-xpixmap", "image/x-portable-bitmap", "image/x-portable-graymap", "image/x-portable-pixmap":
		return true
	default:
		return false
	}
}

func isVideo(mediaType string) bool {
	return strings.HasPrefix(mediaType, "video/") || mediaType == "application/vnd.rn-realmedia" || mediaType == "application/vnd.rn-realmedia-vbr"
}

func legacyVideo(format string, codecs []string) bool {
	switch strings.ToLower(format) {
	case "avi", "wmv", "asf", "flv", "mpeg", "mpg", "mov", "3gp", "3g2", "rm", "rmvb":
		return true
	}
	legacyCodecs := map[string]struct{}{
		"cinepak": {}, "indeo3": {}, "indeo4": {}, "indeo5": {}, "msvideo1": {},
		"mpeg1video": {}, "mpeg2video": {}, "mpeg4": {}, "h261": {}, "h263": {},
		"flv1": {}, "vp6": {}, "vp6a": {}, "vp6f": {}, "wmv1": {}, "wmv2": {}, "wmv3": {},
	}
	for _, codec := range codecs {
		if _, found := legacyCodecs[strings.ToLower(codec)]; found {
			return true
		}
	}
	return false
}

func allCodecsAre(values []string, expected string) bool {
	if len(values) == 0 {
		return false
	}
	for _, value := range values {
		if !strings.EqualFold(value, expected) {
			return false
		}
	}
	return true
}

func mp4CopyProfile(videoCodecs, audioCodecs []string, allowHEVC bool) (string, bool) {
	if len(videoCodecs) != 1 || !allCodecsIn(audioCodecs, "aac", "alac", "mp3", "ac3", "eac3") {
		return "", false
	}
	switch strings.ToLower(videoCodecs[0]) {
	case "h264":
		return "mp4-copy-h264", true
	case "hevc":
		if allowHEVC {
			return "mp4-copy-hevc", true
		}
		return "", false
	default:
		return "", false
	}
}

func allCodecsIn(values []string, allowed ...string) bool {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, value := range allowed {
		allowedSet[value] = struct{}{}
	}
	for _, value := range values {
		if _, found := allowedSet[strings.ToLower(value)]; !found {
			return false
		}
	}
	return true
}

func legacyDocumentTarget(mediaType string) (string, bool) {
	switch mediaType {
	case "application/msword":
		return "docx", true
	case "application/vnd.ms-excel":
		return "xlsx", true
	case "application/vnd.ms-powerpoint":
		return "pptx", true
	default:
		return "", false
	}
}

func advisoryLegacyTarget(mediaType string) (string, bool) {
	switch mediaType {
	case "application/vnd.lotus-1-2-3":
		return "xlsx-or-ods", true
	case "application/x-shockwave-flash":
		return "media-or-html5", true
	case "application/x-mobipocket-ebook":
		return "epub", true
	case "application/vnd.ms-fontobject":
		return "woff2", true
	default:
		return "", false
	}
}

func resolveTargetAlias(sourceMediaType, value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "pdf":
		if officeFamilyForMediaType(sourceMediaType) != "" {
			return "office-pdf"
		}
		return "pdfa-2b"
	case "pdf-a", "pdfa", "pdfa-2", "pdfa-2b":
		return "pdfa-2b"
	case "open-document", "opendocument", "odf":
		switch officeFamilyForMediaType(sourceMediaType) {
		case libreOfficeWriter:
			return "odt"
		case libreOfficeCalc:
			return "ods"
		case libreOfficeImpress:
			return "odp"
		default:
			return value
		}
	case "m4a", "aac":
		return "m4a-aac"
	case "mp4":
		if strings.HasPrefix(sourceMediaType, "audio/") {
			return "m4a-aac"
		}
		return "mp4-h264"
	case "h264", "avc":
		return "mp4-h264"
	case "h265", "hevc":
		return "mp4-hevc"
	case "mkv", "ffv1":
		return "mkv-ffv1"
	case "webm", "av1":
		return "webm-av1"
	case "webp":
		return "webp-lossy"
	default:
		return value
	}
}
