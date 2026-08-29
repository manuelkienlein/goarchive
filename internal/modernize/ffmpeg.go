package modernize

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ffmpegPreset string

const (
	ffmpegImagePNG    ffmpegPreset = "image-png"
	ffmpegFLAC        ffmpegPreset = "flac"
	ffmpegM4AAAC      ffmpegPreset = "m4a-aac"
	ffmpegMKVFFV1     ffmpegPreset = "mkv-ffv1"
	ffmpegMP4CopyH264 ffmpegPreset = "mp4-copy-h264"
	ffmpegMP4CopyHEVC ffmpegPreset = "mp4-copy-hevc"
	ffmpegMP4CopyAV1  ffmpegPreset = "mp4-copy-av1"
	ffmpegMP4H264     ffmpegPreset = "mp4-h264"
	ffmpegMP4HEVC     ffmpegPreset = "mp4-hevc"
	ffmpegMP4AV1      ffmpegPreset = "mp4-av1"
	ffmpegWebMAV1     ffmpegPreset = "webm-av1"
)

type ffmpegConverter struct {
	runner      commandRunner
	preset      ffmpegPreset
	compression compressionSettings
	validation  string
}

func newFFmpegConverter(runner commandRunner, preset ffmpegPreset) converter {
	return newFFmpegConverterWithOptions(runner, preset, compressionForLevel(defaultCompressionLevel), ValidationFull)
}

func newFFmpegConverterWithCompression(runner commandRunner, preset ffmpegPreset, compression compressionSettings) converter {
	return newFFmpegConverterWithOptions(runner, preset, compression, ValidationFull)
}

func newFFmpegConverterWithOptions(runner commandRunner, preset ffmpegPreset, compression compressionSettings, validation string) converter {
	return ffmpegConverter{runner: runner, preset: preset, compression: compression, validation: validation}
}

func (value ffmpegConverter) Name() string    { return "ffmpeg-" + string(value.preset) }
func (value ffmpegConverter) Version() string { return "4" }

func (value ffmpegConverter) TargetFormat() string {
	switch value.preset {
	case ffmpegImagePNG:
		return "png"
	case ffmpegFLAC:
		return "flac"
	case ffmpegM4AAAC:
		return "m4a"
	case ffmpegMKVFFV1:
		return "mkv"
	case ffmpegMP4CopyH264, ffmpegMP4CopyHEVC, ffmpegMP4CopyAV1, ffmpegMP4H264, ffmpegMP4HEVC, ffmpegMP4AV1:
		return "mp4"
	case ffmpegWebMAV1:
		return "webm"
	default:
		return "bin"
	}
}

func (value ffmpegConverter) Parameters() map[string]string {
	switch value.preset {
	case ffmpegImagePNG:
		return map[string]string{"backend": "ffmpeg", "image_codec": "png", "frames": "1", "lossy": "false-after-decode"}
	case ffmpegFLAC:
		return map[string]string{"backend": "ffmpeg", "audio_codec": "flac", "compression_level": "8", "lossy": "false"}
	case ffmpegM4AAAC:
		return map[string]string{"backend": "ffmpeg", "audio_codec": "aac", "audio_bitrate": "192k", "lossy": "true"}
	case ffmpegMKVFFV1:
		return map[string]string{"backend": "ffmpeg", "container": "matroska", "video_codec": "ffv1", "audio_codec": "flac", "lossy": "false-after-decode"}
	case ffmpegMP4CopyH264:
		return map[string]string{"backend": "ffmpeg", "container": "mp4", "video_codec": "copy-h264", "audio_codec": "copy", "lossy": "false"}
	case ffmpegMP4CopyHEVC:
		return map[string]string{"backend": "ffmpeg", "container": "mp4", "video_codec": "copy-hevc", "audio_codec": "copy", "video_tag": "hvc1", "lossy": "false"}
	case ffmpegMP4CopyAV1:
		return map[string]string{"backend": "ffmpeg", "container": "mp4", "video_codec": "copy-av1", "audio_codec": "copy", "video_tag": "av01", "lossy": "false"}
	case ffmpegMP4H264:
		return map[string]string{
			"backend": "ffmpeg", "container": "mp4", "video_codec": "libx264",
			"compression_level": strconv.Itoa(value.compression.Level),
			"pixel_format":      "yuv420p", "profile": "high",
			"crf": strconv.Itoa(value.compression.H264CRF), "preset": value.compression.H26xPreset,
			"audio_codec": "aac", "audio_bitrate": "160k",
			"encoding_speed": value.compression.EncodingSpeed,
			"validation":     value.validation, "size_policy": "smaller-than-source", "lossy": "true",
		}
	case ffmpegMP4HEVC:
		return map[string]string{
			"backend": "ffmpeg", "container": "mp4", "video_codec": "libx265",
			"compression_level": strconv.Itoa(value.compression.Level),
			"pixel_format":      "yuv420p",
			"crf":               strconv.Itoa(value.compression.HEVCCRF), "preset": value.compression.H26xPreset,
			"audio_codec": "aac", "audio_bitrate": "160k", "video_tag": "hvc1",
			"encoding_speed": value.compression.EncodingSpeed,
			"validation":     value.validation, "size_policy": "smaller-than-source", "lossy": "true",
		}
	case ffmpegMP4AV1, ffmpegWebMAV1:
		container := "webm"
		audioCodec := "libopus"
		audioBitrate := "128k"
		videoTag := ""
		if value.preset == ffmpegMP4AV1 {
			container = "mp4"
			audioCodec = "aac"
			audioBitrate = "160k"
			videoTag = "av01"
		}
		parameters := map[string]string{
			"backend": "ffmpeg", "container": container, "video_codec": "libsvtav1",
			"compression_level": strconv.Itoa(value.compression.Level),
			"pixel_format":      "yuv420p",
			"crf":               strconv.Itoa(value.compression.AV1CRF),
			"preset":            strconv.Itoa(value.compression.AV1Preset),
			"audio_codec":       audioCodec, "audio_bitrate": audioBitrate,
			"encoding_speed": value.compression.EncodingSpeed,
			"validation":     value.validation, "size_policy": "smaller-than-source", "lossy": "true",
		}
		if videoTag != "" {
			parameters["video_tag"] = videoTag
		}
		return parameters
	default:
		return map[string]string{}
	}
}

func (value ffmpegConverter) ValidationSteps() []string {
	steps := []string{"ffprobe-structure", "expected-codecs-and-tags"}
	if value.validation == ValidationFull {
		steps = append(steps, "full-decode")
	}
	return steps
}

func (value ffmpegConverter) Availability(ctx context.Context) converterAvailability {
	var missing []string
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := value.runner.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) != 0 {
		return converterAvailability{Missing: missing}
	}
	requiredEncoders := value.requiredEncoders()
	if len(requiredEncoders) == 0 {
		return converterAvailability{Available: true}
	}
	encoders, err := value.runner.Run(ctx, "ffmpeg", "-hide_banner", "-encoders")
	if err != nil {
		return converterAvailability{Missing: []string{"FFmpeg encoder inventory"}}
	}
	for _, encoder := range requiredEncoders {
		pattern := regexp.MustCompile(`(?m)^\s*[A-Z.]{6}\s+` + regexp.QuoteMeta(encoder) + `\s`)
		if !pattern.Match(encoders) {
			missing = append(missing, "FFmpeg encoder "+encoder)
		}
	}
	return converterAvailability{Available: len(missing) == 0, Missing: missing}
}

func (value ffmpegConverter) requiredEncoders() []string {
	switch value.preset {
	case ffmpegImagePNG:
		return []string{"png"}
	case ffmpegFLAC:
		return []string{"flac"}
	case ffmpegM4AAAC:
		return []string{"aac"}
	case ffmpegMKVFFV1:
		return []string{"ffv1", "flac"}
	case ffmpegMP4H264:
		return []string{"libx264", "aac"}
	case ffmpegMP4HEVC:
		return []string{"libx265", "aac"}
	case ffmpegMP4AV1:
		return []string{"libsvtav1", "aac"}
	case ffmpegWebMAV1:
		return []string{"libsvtav1", "libopus"}
	default:
		return nil
	}
}

func (value ffmpegConverter) Convert(ctx context.Context, source, destination string) error {
	return value.ConvertWithProgress(ctx, source, destination, nil)
}

func (value ffmpegConverter) ConvertWithProgress(ctx context.Context, source, destination string, report converterProgressFunc) error {
	if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("prepare FFmpeg destination: %w", err)
	}
	arguments := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	duration := time.Duration(0)
	streaming, canStream := value.runner.(streamingCommandRunner)
	if report != nil && canStream {
		duration, _ = probeMediaDuration(ctx, value.runner, source)
		arguments = append(arguments, "-progress", "pipe:1", "-nostats")
	}
	arguments = append(arguments, "-i", source)
	switch value.preset {
	case ffmpegImagePNG:
		arguments = append(arguments, "-map", "0:v:0", "-frames:v", "1", "-c:v", "png")
	case ffmpegFLAC:
		arguments = append(arguments, "-map", "0:a:0", "-map_metadata", "0", "-vn", "-c:a", "flac", "-compression_level", "8")
	case ffmpegM4AAAC:
		arguments = append(arguments, "-map", "0:a:0", "-map_metadata", "0", "-vn", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart")
	case ffmpegMKVFFV1:
		arguments = append(arguments, "-map", "0:v:0", "-map", "0:a?", "-map", "0:s?", "-map_metadata", "0", "-c:v", "ffv1", "-level", "3", "-coder", "1", "-context", "1", "-g", "1", "-slicecrc", "1", "-c:a", "flac", "-c:s", "copy")
	case ffmpegMP4CopyH264:
		arguments = append(arguments, "-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0", "-c", "copy", "-movflags", "+faststart")
	case ffmpegMP4CopyHEVC:
		arguments = append(arguments, "-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0", "-c", "copy", "-tag:v", "hvc1", "-movflags", "+faststart")
	case ffmpegMP4CopyAV1:
		arguments = append(arguments, "-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0", "-c", "copy", "-tag:v", "av01", "-movflags", "+faststart")
	case ffmpegMP4H264:
		arguments = append(arguments, "-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-profile:v", "high", "-crf", strconv.Itoa(value.compression.H264CRF), "-preset", value.compression.H26xPreset, "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart")
	case ffmpegMP4HEVC:
		arguments = append(arguments, "-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0", "-c:v", "libx265", "-pix_fmt", "yuv420p", "-crf", strconv.Itoa(value.compression.HEVCCRF), "-preset", value.compression.H26xPreset, "-tag:v", "hvc1", "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart")
	case ffmpegMP4AV1:
		arguments = append(
			arguments,
			"-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0",
			"-c:v", "libsvtav1", "-pix_fmt", "yuv420p",
			"-crf", strconv.Itoa(value.compression.AV1CRF),
			"-preset", strconv.Itoa(value.compression.AV1Preset),
			"-tag:v", "av01",
			"-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart",
		)
	case ffmpegWebMAV1:
		arguments = append(
			arguments,
			"-map", "0:v:0", "-map", "0:a?", "-map_metadata", "0",
			"-c:v", "libsvtav1", "-pix_fmt", "yuv420p",
			"-crf", strconv.Itoa(value.compression.AV1CRF),
			"-preset", strconv.Itoa(value.compression.AV1Preset),
			"-c:a", "libopus", "-b:a", "128k",
		)
	default:
		return fmt.Errorf("unsupported FFmpeg preset %q", value.preset)
	}
	arguments = append(arguments, destination)
	var err error
	if report != nil && canStream {
		_, err = streaming.RunStreaming(ctx, "ffmpeg", arguments, ffmpegProgressReporter(duration, report))
	} else {
		_, err = value.runner.Run(ctx, "ffmpeg", arguments...)
	}
	if err != nil {
		return fmt.Errorf("transcode with %s: %w", value.preset, err)
	}
	if report != nil {
		report(1)
	}
	return nil
}

type ffprobeDocument struct {
	Streams []struct {
		CodecName      string `json:"codec_name"`
		CodecType      string `json:"codec_type"`
		CodecTagString string `json:"codec_tag_string"`
	} `json:"streams"`
}

func (value ffmpegConverter) Validate(ctx context.Context, source, destination string) error {
	return value.ValidateWithProgress(ctx, source, destination, nil)
}

func (value ffmpegConverter) ValidateWithProgress(ctx context.Context, source, destination string, report converterProgressFunc) error {
	output, err := value.runner.Run(ctx, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name,codec_tag_string", "-of", "json", destination)
	if err != nil {
		return fmt.Errorf("probe converted media: %w", err)
	}
	var document ffprobeDocument
	if err := json.Unmarshal(output, &document); err != nil {
		return fmt.Errorf("decode ffprobe response: %w", err)
	}
	want := value.expectedCodecs()
	got := make(map[string][]string)
	tags := make(map[string][]string)
	for _, stream := range document.Streams {
		got[stream.CodecType] = append(got[stream.CodecType], stream.CodecName)
		tags[stream.CodecType] = append(tags[stream.CodecType], stream.CodecTagString)
	}
	for kind, codec := range want {
		if !containsString(got[kind], codec) {
			return fmt.Errorf("media validation: expected %s codec %s, found %s", kind, codec, strings.Join(got[kind], ","))
		}
	}
	if wantTag := value.expectedVideoTag(); wantTag != "" && !containsString(tags["video"], wantTag) {
		return fmt.Errorf("media validation: expected video tag %s, found %s", wantTag, strings.Join(tags["video"], ","))
	}
	if value.validation == ValidationFull {
		arguments := []string{"-hide_banner", "-loglevel", "error", "-xerror", "-nostdin"}
		duration := time.Duration(0)
		streaming, canStream := value.runner.(streamingCommandRunner)
		if report != nil && canStream {
			duration, _ = probeMediaDuration(ctx, value.runner, destination)
			arguments = append(arguments, "-progress", "pipe:1", "-nostats")
		}
		arguments = append(arguments, "-i", destination, "-map", "0", "-f", "null", "-")
		if report != nil && canStream {
			_, err = streaming.RunStreaming(ctx, "ffmpeg", arguments, ffmpegProgressReporter(duration, report))
		} else {
			_, err = value.runner.Run(ctx, "ffmpeg", arguments...)
		}
		if err != nil {
			return fmt.Errorf("full decode validation: %w", err)
		}
	}
	if value.requiresSmallerOutput() {
		sourceInfo, sourceErr := os.Stat(source)
		destinationInfo, destinationErr := os.Stat(destination)
		if sourceErr != nil || destinationErr != nil {
			return fmt.Errorf("validate media sizes: source=%v, destination=%v", sourceErr, destinationErr)
		}
		if destinationInfo.Size() >= sourceInfo.Size() {
			return fmt.Errorf(
				"converted %s is not smaller than its source (%d >= %d bytes); no output was published",
				value.TargetFormat(), destinationInfo.Size(), sourceInfo.Size(),
			)
		}
	}
	if report != nil {
		report(1)
	}
	return nil
}

func probeMediaDuration(ctx context.Context, runner commandRunner, path string) (time.Duration, bool) {
	output, err := runner.Run(
		ctx,
		"ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	)
	if err != nil {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(output)), 64)
	if err != nil || seconds <= 0 {
		return 0, false
	}
	return time.Duration(seconds * float64(time.Second)), true
}

func ffmpegProgressReporter(duration time.Duration, report converterProgressFunc) func(string) {
	return func(line string) {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found {
			return
		}
		if key == "progress" && value == "end" {
			report(1)
			return
		}
		if key != "out_time_us" || duration <= 0 {
			return
		}
		microseconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil || microseconds < 0 {
			return
		}
		fraction := float64(time.Duration(microseconds)*time.Microsecond) / float64(duration)
		if fraction > 1 {
			fraction = 1
		}
		report(fraction)
	}
}

func (value ffmpegConverter) expectedVideoTag() string {
	switch value.preset {
	case ffmpegMP4CopyHEVC, ffmpegMP4HEVC:
		return "hvc1"
	case ffmpegMP4CopyAV1, ffmpegMP4AV1:
		return "av01"
	default:
		return ""
	}
}

func (value ffmpegConverter) requiresSmallerOutput() bool {
	return value.preset == ffmpegMP4H264 || value.preset == ffmpegMP4HEVC || value.preset == ffmpegMP4AV1 || value.preset == ffmpegWebMAV1
}

func (value ffmpegConverter) expectedCodecs() map[string]string {
	switch value.preset {
	case ffmpegImagePNG:
		return map[string]string{"video": "png"}
	case ffmpegFLAC:
		return map[string]string{"audio": "flac"}
	case ffmpegM4AAAC:
		return map[string]string{"audio": "aac"}
	case ffmpegMKVFFV1:
		return map[string]string{"video": "ffv1"}
	case ffmpegMP4CopyH264:
		return map[string]string{"video": "h264"}
	case ffmpegMP4CopyHEVC:
		return map[string]string{"video": "hevc"}
	case ffmpegMP4CopyAV1:
		return map[string]string{"video": "av1"}
	case ffmpegMP4H264:
		return map[string]string{"video": "h264"}
	case ffmpegMP4HEVC:
		return map[string]string{"video": "hevc"}
	case ffmpegMP4AV1, ffmpegWebMAV1:
		return map[string]string{"video": "av1"}
	default:
		return map[string]string{}
	}
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func probeMediaCodecs(ctx context.Context, runner commandRunner, path string) ([]string, []string, bool) {
	if _, err := runner.LookPath("ffprobe"); err != nil {
		return nil, nil, false
	}
	output, err := runner.Run(ctx, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name", "-of", "json", path)
	if err != nil {
		return nil, nil, false
	}
	var document ffprobeDocument
	if json.Unmarshal(output, &document) != nil {
		return nil, nil, false
	}
	videoSeen := make(map[string]struct{})
	audioSeen := make(map[string]struct{})
	var videoCodecs, audioCodecs []string
	for _, stream := range document.Streams {
		if stream.CodecName == "" {
			continue
		}
		switch stream.CodecType {
		case "video":
			if _, found := videoSeen[stream.CodecName]; !found {
				videoSeen[stream.CodecName] = struct{}{}
				videoCodecs = append(videoCodecs, stream.CodecName)
			}
		case "audio":
			if _, found := audioSeen[stream.CodecName]; !found {
				audioSeen[stream.CodecName] = struct{}{}
				audioCodecs = append(audioCodecs, stream.CodecName)
			}
		}
	}
	sort.Strings(videoCodecs)
	sort.Strings(audioCodecs)
	return videoCodecs, audioCodecs, true
}

func displayMediaCodecs(videoCodecs, audioCodecs []string) []string {
	result := make([]string, 0, len(videoCodecs)+len(audioCodecs))
	for _, codec := range videoCodecs {
		result = append(result, "video:"+codec)
	}
	for _, codec := range audioCodecs {
		result = append(result, "audio:"+codec)
	}
	return result
}
