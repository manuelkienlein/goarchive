package modernize

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/manuelkienlein/goarchive/internal/inspection"
)

const (
	libreOfficeWriter  = "writer"
	libreOfficeCalc    = "calc"
	libreOfficeImpress = "impress"
)

type libreOfficeSource struct {
	mediaType string
	extension string
	family    string
}

type libreOfficeTarget struct {
	profile string
	format  string
	filter  string
}

type libreOfficeConverter struct {
	runner          commandRunner
	sourceExtension string
	family          string
	target          libreOfficeTarget
}

var libreOfficeSources = []libreOfficeSource{
	{mediaType: "text/rtf", extension: "rtf", family: libreOfficeWriter},
	{mediaType: "application/rtf", extension: "rtf", family: libreOfficeWriter},
	{mediaType: "application/msword", extension: "doc", family: libreOfficeWriter},
	{mediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", extension: "docx", family: libreOfficeWriter},
	{mediaType: "application/vnd.ms-word.document.macroenabled.12", extension: "docm", family: libreOfficeWriter},
	{mediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.template", extension: "dotx", family: libreOfficeWriter},
	{mediaType: "application/vnd.ms-word.template.macroenabled.12", extension: "dotm", family: libreOfficeWriter},
	{mediaType: "application/vnd.oasis.opendocument.text", extension: "odt", family: libreOfficeWriter},
	{mediaType: "application/vnd.oasis.opendocument.text-template", extension: "ott", family: libreOfficeWriter},

	{mediaType: "application/vnd.ms-excel", extension: "xls", family: libreOfficeCalc},
	{mediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", extension: "xlsx", family: libreOfficeCalc},
	{mediaType: "application/vnd.ms-excel.sheet.macroenabled.12", extension: "xlsm", family: libreOfficeCalc},
	{mediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.template", extension: "xltx", family: libreOfficeCalc},
	{mediaType: "application/vnd.ms-excel.template.macroenabled.12", extension: "xltm", family: libreOfficeCalc},
	{mediaType: "application/vnd.ms-excel.sheet.binary.macroenabled.12", extension: "xlsb", family: libreOfficeCalc},
	{mediaType: "application/vnd.oasis.opendocument.spreadsheet", extension: "ods", family: libreOfficeCalc},
	{mediaType: "application/vnd.oasis.opendocument.spreadsheet-template", extension: "ots", family: libreOfficeCalc},

	{mediaType: "application/vnd.ms-powerpoint", extension: "ppt", family: libreOfficeImpress},
	{mediaType: "application/vnd.openxmlformats-officedocument.presentationml.presentation", extension: "pptx", family: libreOfficeImpress},
	{mediaType: "application/vnd.ms-powerpoint.presentation.macroenabled.12", extension: "pptm", family: libreOfficeImpress},
	{mediaType: "application/vnd.openxmlformats-officedocument.presentationml.template", extension: "potx", family: libreOfficeImpress},
	{mediaType: "application/vnd.ms-powerpoint.template.macroenabled.12", extension: "potm", family: libreOfficeImpress},
	{mediaType: "application/vnd.openxmlformats-officedocument.presentationml.slideshow", extension: "ppsx", family: libreOfficeImpress},
	{mediaType: "application/vnd.ms-powerpoint.slideshow.macroenabled.12", extension: "ppsm", family: libreOfficeImpress},
	{mediaType: "application/vnd.oasis.opendocument.presentation", extension: "odp", family: libreOfficeImpress},
	{mediaType: "application/vnd.oasis.opendocument.presentation-template", extension: "otp", family: libreOfficeImpress},
}

var libreOfficeTargets = map[string][]libreOfficeTarget{
	libreOfficeWriter: {
		{profile: "odt", format: "odt", filter: "writer8"},
		{profile: "docx", format: "docx", filter: "Office Open XML Text"},
		{profile: "office-pdf", format: "pdf", filter: "writer_pdf_Export"},
	},
	libreOfficeCalc: {
		{profile: "ods", format: "ods", filter: "calc8"},
		{profile: "xlsx", format: "xlsx", filter: "Calc Office Open XML"},
		{profile: "office-pdf", format: "pdf", filter: "calc_pdf_Export"},
	},
	libreOfficeImpress: {
		{profile: "odp", format: "odp", filter: "impress8"},
		{profile: "pptx", format: "pptx", filter: "Impress Office Open XML"},
		{profile: "office-pdf", format: "pdf", filter: "impress_pdf_Export"},
	},
}

func registerLibreOfficeConverters(registry converterRegistry, runner commandRunner) {
	for _, source := range libreOfficeSources {
		for _, target := range libreOfficeTargets[source.family] {
			registry[converterKey{sourceMediaType: source.mediaType, targetProfile: target.profile}] = libreOfficeConverter{
				runner:          runner,
				sourceExtension: source.extension,
				family:          source.family,
				target:          target,
			}
		}
	}
}

func officeFamilyForMediaType(mediaType string) string {
	mediaType = normalizedMediaType(mediaType)
	for _, source := range libreOfficeSources {
		if source.mediaType == mediaType {
			return source.family
		}
	}
	return ""
}

func (value libreOfficeConverter) Name() string {
	return "libreoffice-" + value.family + "-" + value.target.format
}

func (libreOfficeConverter) Version() string { return "1" }

func (value libreOfficeConverter) TargetFormat() string { return value.target.format }

func (value libreOfficeConverter) Parameters() map[string]string {
	return map[string]string{
		"export_filter":         value.target.filter,
		"headless":              "true",
		"isolated_user_profile": "true",
		"manual_review":         "layout, fonts, links, macros, formulas, and embedded objects",
		"source_extension":      value.sourceExtension,
	}
}

func (libreOfficeConverter) ValidationSteps() []string {
	return []string{"regular-nonempty-output", "content-derived-target-format"}
}

func (value libreOfficeConverter) Availability(ctx context.Context) converterAvailability {
	tool, found := resolveLibreOfficeTool(value.runner)
	if !found {
		return converterAvailability{Missing: []string{"LibreOffice (soffice)"}}
	}
	if _, err := value.runner.Run(ctx, tool, "--headless", "--version"); err != nil {
		return converterAvailability{Missing: []string{"working LibreOffice command"}}
	}
	return converterAvailability{Available: true}
}

func (value libreOfficeConverter) Convert(ctx context.Context, source, destination string) error {
	tool, found := resolveLibreOfficeTool(value.runner)
	if !found {
		return fmt.Errorf("LibreOffice (soffice) is not available")
	}
	workspace, err := os.MkdirTemp("", "goarchive-libreoffice-*")
	if err != nil {
		return fmt.Errorf("create isolated LibreOffice workspace: %w", err)
	}
	defer os.RemoveAll(workspace)

	inputDirectory := filepath.Join(workspace, "input")
	outputDirectory := filepath.Join(workspace, "output")
	profileDirectory := filepath.Join(workspace, "profile")
	for _, directory := range []string{inputDirectory, outputDirectory, profileDirectory} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return fmt.Errorf("create isolated LibreOffice directory: %w", err)
		}
	}
	inputPath := filepath.Join(inputDirectory, "source."+value.sourceExtension)
	input, err := os.OpenFile(inputPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create isolated LibreOffice input: %w", err)
	}
	if err := input.Close(); err != nil {
		return fmt.Errorf("close isolated LibreOffice input: %w", err)
	}
	if err := copyFile(ctx, source, inputPath); err != nil {
		return fmt.Errorf("stage LibreOffice input: %w", err)
	}

	output, err := value.runner.Run(
		ctx,
		tool,
		"-env:UserInstallation="+libreOfficeFileURL(profileDirectory),
		"--headless",
		"--nologo",
		"--nodefault",
		"--nolockcheck",
		"--norestore",
		"--nofirststartwizard",
		"--convert-to",
		value.target.format+":"+value.target.filter,
		"--outdir",
		outputDirectory,
		inputPath,
	)
	if err != nil {
		return fmt.Errorf("convert with LibreOffice: %w", err)
	}
	convertedPath, err := findLibreOfficeOutput(outputDirectory, value.target.format)
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message != "" {
			return fmt.Errorf("%w (LibreOffice output: %s)", err, message)
		}
		return err
	}
	if err := copyFile(ctx, convertedPath, destination); err != nil {
		return fmt.Errorf("publish staged LibreOffice output: %w", err)
	}
	return nil
}

func (value libreOfficeConverter) Validate(ctx context.Context, _ string, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(destination)
	if err != nil {
		return fmt.Errorf("inspect LibreOffice output: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("LibreOffice output is not a non-empty regular file")
	}
	detected, err := inspection.DetectFormat(destination)
	if err != nil {
		return fmt.Errorf("detect LibreOffice output format: %w", err)
	}
	if detected.Format != value.target.format {
		return fmt.Errorf("LibreOffice output format is %s (%s), expected %s", detected.Format, detected.MediaType, value.target.format)
	}
	return nil
}

func resolveLibreOfficeTool(runner commandRunner) (string, bool) {
	for _, candidate := range libreOfficeToolCandidates() {
		if path, err := runner.LookPath(candidate); err == nil {
			return path, true
		}
	}
	return "", false
}

func libreOfficeToolCandidates() []string {
	candidates := []string{"soffice", "libreoffice"}
	switch runtime.GOOS {
	case "darwin":
		candidates = append(candidates, "/Applications/LibreOffice.app/Contents/MacOS/soffice")
	case "windows":
		candidates = append(candidates,
			"soffice.exe",
			`C:\Program Files\LibreOffice\program\soffice.exe`,
			`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
		)
	}
	return candidates
}

func libreOfficeFileURL(path string) string {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func findLibreOfficeOutput(directory, targetFormat string) (string, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", fmt.Errorf("read LibreOffice output directory: %w", err)
	}
	var matches []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(entry.Name()), "."+targetFormat) {
			matches = append(matches, filepath.Join(directory, entry.Name()))
		}
	}
	if len(matches) != 1 {
		return "", fmt.Errorf("LibreOffice produced %d .%s files, expected exactly one", len(matches), targetFormat)
	}
	return matches[0], nil
}
