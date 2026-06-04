package modernize

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"

	"golang.org/x/image/bmp"
)

type converter interface {
	Name() string
	Version() string
	Parameters() map[string]string
	Convert(context.Context, string, io.Writer) error
	Validate(context.Context, string, string) error
}

type converterKey struct {
	sourceMediaType string
	targetFormat    string
}

type converterRegistry map[converterKey]converter

func defaultConverters() converterRegistry {
	return converterRegistry{
		{sourceMediaType: "image/bmp", targetFormat: "png"}: bmpPNGConverter{},
	}
}

type bmpPNGConverter struct{}

func (bmpPNGConverter) Name() string    { return "goarchive-bmp-png" }
func (bmpPNGConverter) Version() string { return "1" }
func (bmpPNGConverter) Parameters() map[string]string {
	return map[string]string{"png_compression": "default"}
}

func (bmpPNGConverter) Convert(ctx context.Context, source string, destination io.Writer) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open BMP: %w", err)
	}
	defer input.Close()

	decoded, err := bmp.Decode(contextReader{ctx: ctx, reader: input})
	if err != nil {
		return fmt.Errorf("decode BMP: %w", err)
	}
	encoder := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := encoder.Encode(contextWriter{ctx: ctx, writer: destination}, decoded); err != nil {
		return fmt.Errorf("encode PNG: %w", err)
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
	if err := comparePixels(ctx, original, converted); err != nil {
		return err
	}
	return nil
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
