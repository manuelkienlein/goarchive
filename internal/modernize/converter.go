package modernize

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/image/bmp"
)

type converterAvailability struct {
	Available bool
	Missing   []string
}

type converter interface {
	Name() string
	Version() string
	TargetFormat() string
	Parameters() map[string]string
	ValidationSteps() []string
	Availability(context.Context) converterAvailability
	Convert(context.Context, string, string) error
	Validate(context.Context, string, string) error
}

type converterKey struct {
	sourceMediaType string
	targetProfile   string
}

type converterRegistry map[converterKey]converter

type commandRunner interface {
	LookPath(string) (string, error)
	Run(context.Context, string, ...string) ([]byte, error)
}

type osCommandRunner struct{}

func (osCommandRunner) LookPath(name string) (string, error) {
	return exec.LookPath(name)
}

func (osCommandRunner) Run(ctx context.Context, name string, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		if message == "" {
			return stdout.Bytes(), fmt.Errorf("%s: %w", name, err)
		}
		return stdout.Bytes(), fmt.Errorf("%s: %s: %w", name, message, err)
	}
	return stdout.Bytes(), nil
}

func defaultConverters(runner commandRunner, pdfICCProfile string, strictPDFA bool, compression compressionSettings) converterRegistry {
	registry := converterRegistry{}
	register := func(mediaTypes []string, profile string, selected converter) {
		for _, mediaType := range mediaTypes {
			registry[converterKey{sourceMediaType: mediaType, targetProfile: profile}] = selected
		}
	}

	register([]string{"image/bmp", "image/x-ms-bmp"}, "png", bmpPNGConverter{})
	register([]string{
		"image/x-tga", "image/x-targa", "image/x-pcx", "image/x-sgi", "image/x-sun-raster",
		"image/x-xpixmap", "image/x-portable-bitmap", "image/x-portable-graymap", "image/x-portable-pixmap",
	}, "png", newFFmpegConverter(runner, ffmpegImagePNG))
	register([]string{
		"image/bmp", "image/x-ms-bmp", "image/jpeg", "image/png", "image/tiff",
		"image/x-tga", "image/x-targa", "image/x-pcx", "image/x-sgi", "image/x-sun-raster",
		"image/x-xpixmap", "image/x-portable-bitmap", "image/x-portable-graymap", "image/x-portable-pixmap",
	}, "webp-lossy", newWebPConverter(runner, compression))
	audioTypes := []string{"audio/wav", "audio/x-wav", "audio/aiff", "audio/x-aiff", "audio/basic", "audio/x-ms-wma"}
	register(audioTypes, "flac", newFFmpegConverter(runner, ffmpegFLAC))
	register(audioTypes, "m4a-aac", newFFmpegConverter(runner, ffmpegM4AAAC))

	videoTypes := []string{
		"video/x-msvideo", "video/quicktime", "video/x-ms-wmv", "video/x-ms-asf",
		"video/x-flv", "video/mpeg", "video/mp4", "video/x-m4v", "video/webm", "video/matroska", "video/x-matroska",
		"video/3gpp", "video/3gpp2", "video/mj2", "application/vnd.rn-realmedia", "application/vnd.rn-realmedia-vbr",
	}
	register(videoTypes, "mkv-ffv1", newFFmpegConverter(runner, ffmpegMKVFFV1))
	register(videoTypes, "mp4-copy-h264", newFFmpegConverter(runner, ffmpegMP4CopyH264))
	register(videoTypes, "mp4-copy-hevc", newFFmpegConverter(runner, ffmpegMP4CopyHEVC))
	register(videoTypes, "mp4-copy-av1", newFFmpegConverter(runner, ffmpegMP4CopyAV1))
	register(videoTypes, "mp4-h264", newFFmpegConverterWithCompression(runner, ffmpegMP4H264, compression))
	register(videoTypes, "mp4-hevc", newFFmpegConverterWithCompression(runner, ffmpegMP4HEVC, compression))
	register(videoTypes, "mp4-av1", newFFmpegConverterWithCompression(runner, ffmpegMP4AV1, compression))
	register(videoTypes, "webm-av1", newFFmpegConverterWithCompression(runner, ffmpegWebMAV1, compression))
	register([]string{"application/pdf", "application/postscript"}, "pdfa-2b", newPDFAConverter(runner, pdfICCProfile, strictPDFA))
	// LibreOffice remains the broad, application-aware backend for legacy and
	// complex office documents. Native converters registered afterwards take
	// precedence for the focused conversions they can perform without an
	// external runtime.
	registerLibreOfficeConverters(registry, runner)
	registerNativeOfficeConverters(registry)
	return registry
}

type bmpPNGConverter struct{}

func (bmpPNGConverter) Name() string         { return "goarchive-bmp-png" }
func (bmpPNGConverter) Version() string      { return "2" }
func (bmpPNGConverter) TargetFormat() string { return "png" }
func (bmpPNGConverter) Parameters() map[string]string {
	return map[string]string{"compression": "best", "lossy": "false"}
}
func (bmpPNGConverter) ValidationSteps() []string {
	return []string{"decode-source", "decode-output", "dimensions", "rgba-pixels"}
}
func (bmpPNGConverter) Availability(context.Context) converterAvailability {
	return converterAvailability{Available: true}
}

func (bmpPNGConverter) Convert(ctx context.Context, source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open BMP: %w", err)
	}
	defer input.Close()
	decoded, err := bmp.Decode(contextReader{ctx: ctx, reader: input})
	if err != nil {
		return fmt.Errorf("decode BMP: %w", err)
	}
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("open PNG output: %w", err)
	}
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	encodeErr := encoder.Encode(contextWriter{ctx: ctx, writer: output}, decoded)
	closeErr := output.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode PNG: %w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close PNG output: %w", closeErr)
	}
	return nil
}

func (bmpPNGConverter) Validate(ctx context.Context, source, destination string) error {
	original, err := decodeBMP(ctx, source)
	if err != nil {
		return err
	}
	converted, err := decodePNG(ctx, destination)
	if err != nil {
		return err
	}
	if original.Bounds() != converted.Bounds() {
		return fmt.Errorf("pixel validation: bounds changed from %v to %v", original.Bounds(), converted.Bounds())
	}
	return comparePixels(ctx, original, converted)
}

func decodeBMP(ctx context.Context, filePath string) (image.Image, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open source for validation: %w", err)
	}
	defer file.Close()
	decoded, err := bmp.Decode(contextReader{ctx: ctx, reader: file})
	if err != nil {
		return nil, fmt.Errorf("decode source BMP for validation: %w", err)
	}
	return decoded, nil
}

func decodePNG(ctx context.Context, filePath string) (image.Image, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open converted PNG for validation: %w", err)
	}
	defer file.Close()
	decoded, err := png.Decode(contextReader{ctx: ctx, reader: file})
	if err != nil {
		return nil, fmt.Errorf("decode converted PNG for validation: %w", err)
	}
	return decoded, nil
}

func comparePixels(ctx context.Context, original, converted image.Image) error {
	bounds := original.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			originalRed, originalGreen, originalBlue, originalAlpha := original.At(x, y).RGBA()
			convertedRed, convertedGreen, convertedBlue, convertedAlpha := converted.At(x, y).RGBA()
			if originalRed != convertedRed || originalGreen != convertedGreen || originalBlue != convertedBlue || originalAlpha != convertedAlpha {
				return fmt.Errorf("pixel validation: pixel at (%d,%d) changed", x, y)
			}
		}
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader contextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}

type contextWriter struct {
	ctx    context.Context
	writer io.Writer
}

func (writer contextWriter) Write(buffer []byte) (int, error) {
	if err := writer.ctx.Err(); err != nil {
		return 0, err
	}
	return writer.writer.Write(buffer)
}
