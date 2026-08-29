package modernize

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"

	"github.com/manuelkienlein/goarchive/internal/inspection"

	docx2pdf "github.com/bobyeoh/docx2pdf-go"
	"github.com/go-odf/odf"
	"github.com/go-richdoc/richdoc"
	"github.com/go-rtf/rtf"
)

var nativeRTFMediaTypes = []string{"text/rtf", "application/rtf"}

func registerNativeOfficeConverters(registry converterRegistry) {
	for _, mediaType := range nativeRTFMediaTypes {
		registry[converterKey{sourceMediaType: mediaType, targetProfile: "odt"}] = nativeRTFODTConverter{}
		registry[converterKey{sourceMediaType: mediaType, targetProfile: "office-pdf"}] = nativeRTFPDFConverter{}
	}
	registry[converterKey{
		sourceMediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		targetProfile:   "office-pdf",
	}] = nativeDOCXPDFConverter{}
}

type nativeRTFODTConverter struct{}

func (nativeRTFODTConverter) Name() string         { return "goarchive-rtf-odt-native" }
func (nativeRTFODTConverter) Version() string      { return "1" }
func (nativeRTFODTConverter) TargetFormat() string { return "odt" }
func (nativeRTFODTConverter) Parameters() map[string]string {
	return map[string]string{
		"backend":        "pure-go",
		"document_model": "go-richdoc/richdoc@v0.2.0",
		"lossy":          "potentially",
		"manual_review":  "layout, fonts, colors, fields, embedded pictures, and unsupported RTF control words",
		"odt_writer":     "go-odf/odf@v0.2.0",
		"rtf_parser":     "go-rtf/rtf@v0.2.0",
	}
}
func (nativeRTFODTConverter) ValidationSteps() []string {
	return []string{"parse-source-rtf", "parse-output-odt", "content-derived-target-format"}
}
func (nativeRTFODTConverter) Availability(context.Context) converterAvailability {
	return converterAvailability{Available: true}
}
func (nativeRTFODTConverter) Convert(ctx context.Context, source, destination string) error {
	document, err := parseRTFDocument(ctx, source)
	if err != nil {
		return err
	}
	encoded, err := odf.Write(document)
	if err != nil {
		return fmt.Errorf("encode native ODT: %w", err)
	}
	if err := writeFileContext(ctx, destination, encoded); err != nil {
		return fmt.Errorf("write native ODT: %w", err)
	}
	return nil
}
func (nativeRTFODTConverter) Validate(ctx context.Context, source, destination string) error {
	if _, err := parseRTFDocument(ctx, source); err != nil {
		return err
	}
	encoded, err := readFileContext(ctx, destination)
	if err != nil {
		return fmt.Errorf("read native ODT for validation: %w", err)
	}
	if _, err := odf.Parse(encoded); err != nil {
		return fmt.Errorf("parse native ODT for validation: %w", err)
	}
	return validateNativeOfficeOutput(ctx, destination, "odt")
}

type nativeRTFPDFConverter struct{}

func (nativeRTFPDFConverter) Name() string         { return "goarchive-rtf-pdf-native" }
func (nativeRTFPDFConverter) Version() string      { return "1" }
func (nativeRTFPDFConverter) TargetFormat() string { return "pdf" }
func (nativeRTFPDFConverter) Parameters() map[string]string {
	return map[string]string{
		"backend":        "pure-go",
		"document_model": "go-richdoc/richdoc@v0.2.0",
		"renderer":       "bobyeoh/docx2pdf-go@v0.3.0",
		"rtf_parser":     "go-rtf/rtf@v0.2.0",
		"lossy":          "potentially",
		"manual_review":  "layout, fonts, colors, fields, embedded pictures, tables, and unsupported RTF control words",
	}
}
func (nativeRTFPDFConverter) ValidationSteps() []string {
	return []string{"parse-source-rtf", "render-pdf", "content-derived-target-format"}
}
func (nativeRTFPDFConverter) Availability(context.Context) converterAvailability {
	return converterAvailability{Available: true}
}
func (nativeRTFPDFConverter) Convert(ctx context.Context, source, destination string) error {
	document, err := parseRTFDocument(ctx, source)
	if err != nil {
		return err
	}
	if err := renderRichDocumentPDF(ctx, document, destination); err != nil {
		return fmt.Errorf("render native RTF PDF: %w", err)
	}
	return nil
}
func (nativeRTFPDFConverter) Validate(ctx context.Context, source, destination string) error {
	if _, err := parseRTFDocument(ctx, source); err != nil {
		return err
	}
	return validateNativeOfficeOutput(ctx, destination, "pdf")
}

type nativeDOCXPDFConverter struct{}

func (nativeDOCXPDFConverter) Name() string         { return "docx2pdf-go-native" }
func (nativeDOCXPDFConverter) Version() string      { return "1" }
func (nativeDOCXPDFConverter) TargetFormat() string { return "pdf" }
func (nativeDOCXPDFConverter) Parameters() map[string]string {
	return map[string]string{
		"backend":       "pure-go",
		"renderer":      "bobyeoh/docx2pdf-go@v0.3.0",
		"lossy":         "potentially",
		"manual_review": "layout, fonts, complex scripts, macros, embedded objects, and unsupported WordprocessingML",
	}
}
func (nativeDOCXPDFConverter) ValidationSteps() []string {
	return []string{"parse-docx", "render-pdf", "content-derived-target-format"}
}
func (nativeDOCXPDFConverter) Availability(context.Context) converterAvailability {
	return converterAvailability{Available: true}
}
func (nativeDOCXPDFConverter) Convert(ctx context.Context, source, destination string) error {
	if err := docx2pdf.ConvertContext(ctx, source, destination, docx2pdf.Options{}); err != nil {
		return fmt.Errorf("render native DOCX PDF: %w", err)
	}
	return nil
}
func (nativeDOCXPDFConverter) Validate(ctx context.Context, _ string, destination string) error {
	return validateNativeOfficeOutput(ctx, destination, "pdf")
}

func parseRTFDocument(ctx context.Context, source string) (*richdoc.Document, error) {
	encoded, err := readFileContext(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("read RTF: %w", err)
	}
	document, err := rtf.Parse(encoded)
	if err != nil {
		return nil, fmt.Errorf("parse RTF: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return document, nil
}

func readFileContext(ctx context.Context, path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(contextReader{ctx: ctx, reader: file})
}

func writeFileContext(ctx context.Context, path string, contents []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	written, writeErr := io.Copy(contextWriter{ctx: ctx, writer: file}, bytes.NewReader(contents))
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if written != int64(len(contents)) {
		return io.ErrShortWrite
	}
	return closeErr
}

func validateNativeOfficeOutput(ctx context.Context, destination, targetFormat string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(destination)
	if err != nil {
		return fmt.Errorf("inspect native office output: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("native office output is not a non-empty regular file")
	}
	detected, err := inspection.DetectFormat(destination)
	if err != nil {
		return fmt.Errorf("detect native office output format: %w", err)
	}
	if detected.Format != targetFormat {
		return fmt.Errorf("native office output format is %s (%s), expected %s", detected.Format, detected.MediaType, targetFormat)
	}
	return nil
}
