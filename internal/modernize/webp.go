package modernize

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	webpencoder "github.com/gen2brain/webp"
	webpdecoder "golang.org/x/image/webp"
)

type webpConverter struct {
	runner      commandRunner
	compression compressionSettings
}

func newWebPConverter(runner commandRunner, compression compressionSettings) converter {
	return webpConverter{runner: runner, compression: compression}
}

func (value webpConverter) Name() string {
	return "goarchive-webp-lossy-level-" + strconv.Itoa(value.compression.Level)
}

func (webpConverter) Version() string      { return "1" }
func (webpConverter) TargetFormat() string { return "webp" }

func (value webpConverter) Parameters() map[string]string {
	return map[string]string{
		"backend":           "goarchive-webp",
		"decoder":           "ffmpeg-png",
		"image_codec":       "webp-vp8",
		"compression_level": strconv.Itoa(value.compression.Level),
		"quality":           strconv.Itoa(value.compression.ImageQuality),
		"method":            strconv.Itoa(value.compression.ImageMethod),
		"alpha":             "preserve",
		"size_policy":       "smaller-than-source",
		"lossy":             "true",
	}
}

func (webpConverter) ValidationSteps() []string {
	return []string{"decode-source", "decode-webp", "dimensions", "smaller-than-source"}
}

func (value webpConverter) Availability(ctx context.Context) converterAvailability {
	if _, err := value.runner.LookPath("ffmpeg"); err != nil {
		return converterAvailability{Missing: []string{"ffmpeg"}}
	}
	encoders, err := value.runner.Run(ctx, "ffmpeg", "-hide_banner", "-encoders")
	if err != nil {
		return converterAvailability{Missing: []string{"FFmpeg encoder inventory"}}
	}
	if !regexp.MustCompile(`(?m)^\s*[A-Z.]{6}\s+png\s`).Match(encoders) {
		return converterAvailability{Missing: []string{"FFmpeg encoder png"}}
	}
	return converterAvailability{Available: true}
}

func (value webpConverter) Convert(ctx context.Context, source, destination string) error {
	decoded, err := value.decodeSource(ctx, source, destination)
	if err != nil {
		return err
	}
	if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("prepare WebP destination: %w", err)
	}
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open WebP destination: %w", err)
	}
	encodeErr := webpencoder.Encode(contextWriter{ctx: ctx, writer: output}, decoded, webpencoder.Options{
		Quality: value.compression.ImageQuality,
		Method:  value.compression.ImageMethod,
		Exact:   true,
	})
	closeErr := output.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode WebP: %w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close WebP destination: %w", closeErr)
	}
	return nil
}

func (value webpConverter) Validate(ctx context.Context, source, destination string) error {
	original, err := value.decodeSource(ctx, source, destination)
	if err != nil {
		return fmt.Errorf("decode source for WebP validation: %w", err)
	}
	output, err := os.Open(destination)
	if err != nil {
		return fmt.Errorf("open WebP for validation: %w", err)
	}
	converted, decodeErr := webpdecoder.Decode(contextReader{ctx: ctx, reader: output})
	closeErr := output.Close()
	if decodeErr != nil {
		return fmt.Errorf("decode WebP for validation: %w", decodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close WebP after validation: %w", closeErr)
	}
	if original.Bounds().Size() != converted.Bounds().Size() {
		return fmt.Errorf("WebP validation: dimensions changed from %v to %v", original.Bounds().Size(), converted.Bounds().Size())
	}
	sourceInfo, sourceErr := os.Stat(source)
	destinationInfo, destinationErr := os.Stat(destination)
	if sourceErr != nil || destinationErr != nil {
		return fmt.Errorf("validate WebP sizes: source=%v, destination=%v", sourceErr, destinationErr)
	}
	if destinationInfo.Size() >= sourceInfo.Size() {
		return fmt.Errorf(
			"converted WebP is not smaller than its source (%d >= %d bytes); no output was published",
			destinationInfo.Size(), sourceInfo.Size(),
		)
	}
	return nil
}

func (value webpConverter) decodeSource(ctx context.Context, source, destination string) (image.Image, error) {
	temporary, err := os.CreateTemp(filepath.Dir(destination), ".goarchive-webp-source-*.png")
	if err != nil {
		return nil, fmt.Errorf("create temporary image decode target: %w", err)
	}
	temporaryPath := temporary.Name()
	if closeErr := temporary.Close(); closeErr != nil {
		os.Remove(temporaryPath)
		return nil, fmt.Errorf("close temporary image decode target: %w", closeErr)
	}
	defer os.Remove(temporaryPath)
	if _, err := value.runner.Run(
		ctx,
		"ffmpeg",
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-i", source, "-map", "0:v:0", "-frames:v", "1", "-c:v", "png", temporaryPath,
	); err != nil {
		return nil, fmt.Errorf("decode image with FFmpeg: %w", err)
	}
	file, err := os.Open(temporaryPath)
	if err != nil {
		return nil, fmt.Errorf("open decoded PNG: %w", err)
	}
	decoded, decodeErr := png.Decode(contextReader{ctx: ctx, reader: file})
	closeErr := file.Close()
	if decodeErr != nil {
		return nil, fmt.Errorf("decode temporary PNG: %w", decodeErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close temporary PNG: %w", closeErr)
	}
	return decoded, nil
}
