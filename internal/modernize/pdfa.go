package modernize

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type pdfaConverter struct {
	runner     commandRunner
	iccProfile string
	strict     bool
}

func newPDFAConverter(runner commandRunner, iccProfile string, strict bool) converter {
	return pdfaConverter{runner: runner, iccProfile: strings.TrimSpace(iccProfile), strict: strict}
}

func (value pdfaConverter) Name() string {
	if value.strict {
		return "ghostscript-pdfa-2b-strict"
	}
	return "ghostscript-pdfa-2b"
}
func (pdfaConverter) Version() string      { return "2" }
func (pdfaConverter) TargetFormat() string { return "pdf" }
func (value pdfaConverter) Parameters() map[string]string {
	validator := "built-in-baseline; veraPDF-if-available"
	if value.strict {
		validator = "built-in-baseline; veraPDF-required"
	}
	return map[string]string{
		"backend":              "ghostscript",
		"standard":             "PDF/A-2b",
		"color_space":          "RGB",
		"compatibility_policy": "abort",
		"validator":            validator,
	}
}
func (value pdfaConverter) ValidationSteps() []string {
	steps := []string{"ghostscript-decode", "built-in-pdfa-2b-baseline"}
	if value.strict {
		return append(steps, "verapdf-pdfa-2b")
	}
	return append(steps, "verapdf-pdfa-2b-if-available")
}

func (value pdfaConverter) Availability(ctx context.Context) converterAvailability {
	var missing []string
	if _, found := value.ghostscriptTool(); !found {
		missing = append(missing, "Ghostscript (gs/gswin64c)")
	}
	if value.strict {
		if _, err := value.runner.LookPath("verapdf"); err != nil {
			missing = append(missing, "verapdf")
		}
	}
	if _, err := value.resolveICCProfile(ctx); err != nil {
		missing = append(missing, "sRGB ICC profile (--pdfa-icc-profile)")
	}
	return converterAvailability{Available: len(missing) == 0, Missing: missing}
}

func (value pdfaConverter) Convert(ctx context.Context, source, destination string) error {
	ghostscript, found := value.ghostscriptTool()
	if !found {
		return fmt.Errorf("Ghostscript executable not found")
	}
	iccProfile, err := value.resolveICCProfile(ctx)
	if err != nil {
		return err
	}
	definition, err := os.CreateTemp(filepath.Dir(destination), ".goarchive-pdfa-*.ps")
	if err != nil {
		return fmt.Errorf("create PDF/A definition: %w", err)
	}
	definitionPath := definition.Name()
	defer os.Remove(definitionPath)
	script := pdfaDefinition(iccProfile)
	if _, err := definition.WriteString(script); err != nil {
		definition.Close()
		return fmt.Errorf("write PDF/A definition: %w", err)
	}
	if err := definition.Close(); err != nil {
		return fmt.Errorf("close PDF/A definition: %w", err)
	}
	if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("prepare PDF/A destination: %w", err)
	}
	arguments := []string{
		"-dPDFA=2", "-dBATCH", "-dNOPAUSE", "-dSAFER", "-dPDFACompatibilityPolicy=2",
		"-sColorConversionStrategy=RGB", "-sBlendConversionStrategy=Managed",
		"-sDEVICE=pdfwrite", "-sOutputFile=" + destination, definitionPath, source,
	}
	if _, err := value.runner.Run(ctx, ghostscript, arguments...); err != nil {
		return fmt.Errorf("create PDF/A-2b: %w", err)
	}
	return nil
}

func (value pdfaConverter) Validate(ctx context.Context, _, destination string) error {
	ghostscript, found := value.ghostscriptTool()
	if !found {
		return fmt.Errorf("Ghostscript executable not found")
	}
	if _, err := value.runner.Run(ctx, ghostscript, "-q", "-dNOPAUSE", "-dBATCH", "-dSAFER", "-sDEVICE=nullpage", destination); err != nil {
		return fmt.Errorf("decode PDF/A output: %w", err)
	}
	if err := validatePDFABaseline(destination); err != nil {
		return err
	}
	if _, err := value.runner.LookPath("verapdf"); err != nil {
		if value.strict {
			return fmt.Errorf("strict PDF/A validation requires veraPDF")
		}
		return nil
	}
	output, err := value.runner.Run(ctx, "verapdf", "-f", "2b", "--maxfailures", "1", destination)
	if err != nil {
		return fmt.Errorf("validate PDF/A-2b: %w", err)
	}
	return validateVeraPDFReport(output)
}

func validatePDFABaseline(path string) error {
	markers, err := inspectPDFAMarkers(path)
	if err != nil {
		return fmt.Errorf("inspect PDF/A output: %w", err)
	}
	var missing []string
	if !markers.pdfHeader {
		missing = append(missing, "PDF header")
	}
	if !markers.part2 {
		missing = append(missing, "pdfaid:part=2")
	}
	if !markers.conformanceB {
		missing = append(missing, "pdfaid:conformance=B")
	}
	if !markers.outputIntent {
		missing = append(missing, "PDF/A output intent")
	}
	if markers.encrypted {
		missing = append(missing, "unencrypted document")
	}
	if len(missing) != 0 {
		return fmt.Errorf("PDF/A-2b baseline validation failed: missing %s", strings.Join(missing, ", "))
	}
	return nil
}

type pdfaMarkers struct {
	pdfHeader      bool
	identification bool
	part2          bool
	conformanceB   bool
	outputIntent   bool
	encrypted      bool
}

var (
	pdfaPart2Pattern        = regexp.MustCompile(`(?is)(?:<pdfaid:part(?:\s[^>]*)?>\s*2\s*</pdfaid:part\s*>|pdfaid:part\s*=\s*['"]2['"])`)
	pdfaConformanceBPattern = regexp.MustCompile(`(?is)(?:<pdfaid:conformance(?:\s[^>]*)?>\s*b\s*</pdfaid:conformance\s*>|pdfaid:conformance\s*=\s*['"]b['"])`)
)

func inspectPDFAMarkers(path string) (pdfaMarkers, error) {
	file, err := os.Open(path)
	if err != nil {
		return pdfaMarkers{}, err
	}
	defer file.Close()
	var result pdfaMarkers
	buffer := make([]byte, 64*1024)
	carry := make([]byte, 0, 1024)
	first := true
	var identificationPart, identificationConformance bool
	var outputIntentType, outputIntentProfile bool
	for {
		n, readErr := file.Read(buffer)
		if n > 0 {
			chunk := make([]byte, 0, len(carry)+n)
			chunk = append(chunk, carry...)
			chunk = append(chunk, buffer[:n]...)
			lower := asciiLower(chunk)
			if first {
				result.pdfHeader = bytes.HasPrefix(lower, []byte("%pdf-"))
				first = false
			}
			part := bytes.Contains(lower, []byte("pdfaid:part"))
			conformance := bytes.Contains(lower, []byte("pdfaid:conformance"))
			identificationPart = identificationPart || part
			identificationConformance = identificationConformance || conformance
			result.part2 = result.part2 || pdfaPart2Pattern.Match(lower)
			result.conformanceB = result.conformanceB || pdfaConformanceBPattern.Match(lower)
			outputIntentType = outputIntentType || bytes.Contains(lower, []byte("/gts_pdfa1"))
			outputIntentProfile = outputIntentProfile || bytes.Contains(lower, []byte("/destoutputprofile"))
			result.encrypted = result.encrypted || bytes.Contains(lower, []byte("/encrypt"))
			keep := min(len(chunk), 1024)
			carry = append(carry[:0], chunk[len(chunk)-keep:]...)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return pdfaMarkers{}, readErr
		}
	}
	result.identification = identificationPart && identificationConformance
	result.outputIntent = outputIntentType && outputIntentProfile
	return result, nil
}

func asciiLower(value []byte) []byte {
	result := append([]byte(nil), value...)
	for index, character := range result {
		if character >= 'A' && character <= 'Z' {
			result[index] = character + ('a' - 'A')
		}
	}
	return result
}

func validateVeraPDFReport(output []byte) error {
	var report struct {
		Jobs struct {
			Job []struct {
				ValidationReport struct {
					Compliant bool `xml:"isCompliant,attr"`
				} `xml:"validationReport"`
			} `xml:"job"`
		} `xml:"jobs"`
	}
	if err := xml.Unmarshal(output, &report); err != nil {
		return fmt.Errorf("decode veraPDF report: %w", err)
	}
	if len(report.Jobs.Job) != 1 || !report.Jobs.Job[0].ValidationReport.Compliant {
		return fmt.Errorf("veraPDF reports that the output is not PDF/A-2b compliant")
	}
	return nil
}

func (value pdfaConverter) resolveICCProfile(ctx context.Context) (string, error) {
	if value.iccProfile != "" {
		absolute, err := filepath.Abs(value.iccProfile)
		if err != nil {
			return "", fmt.Errorf("resolve ICC profile: %w", err)
		}
		if info, err := os.Stat(absolute); err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("ICC profile %q is not a regular file", absolute)
		}
		return absolute, nil
	}

	var candidates []string
	for _, pattern := range []string{
		"/opt/homebrew/share/ghostscript/*/iccprofiles/default_rgb.icc",
		"/usr/local/share/ghostscript/*/iccprofiles/default_rgb.icc",
		"/usr/share/ghostscript/*/iccprofiles/default_rgb.icc",
		"/usr/share/color/icc/ghostscript/srgb.icc",
	} {
		matches, _ := filepath.Glob(pattern)
		candidates = append(candidates, matches...)
	}
	if ghostscript, found := value.ghostscriptTool(); found {
		if output, runErr := value.runner.Run(ctx, ghostscript, "-h"); runErr == nil {
			for _, field := range strings.Fields(string(output)) {
				field = strings.TrimSuffix(field, ":")
				if !filepath.IsAbs(field) {
					continue
				}
				candidates = append(candidates,
					filepath.Join(field, "default_rgb.icc"),
					filepath.Join(filepath.Dir(field), "iccprofiles", "default_rgb.icc"),
				)
			}
		}
	}
	sort.Strings(candidates)
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			absolute, err := filepath.Abs(candidate)
			if err == nil {
				return absolute, nil
			}
		}
	}
	return "", fmt.Errorf("no sRGB ICC profile found; use --pdfa-icc-profile")
}

func (value pdfaConverter) ghostscriptTool() (string, bool) {
	for _, name := range []string{"gs", "gswin64c", "gswin32c"} {
		if _, err := value.runner.LookPath(name); err == nil {
			return name, true
		}
	}
	return "", false
}

func pdfaDefinition(iccProfile string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(iccProfile)
	return fmt.Sprintf(`%%!
[/_objdef {icc_PDFA} /type /stream /OBJ pdfmark
[{icc_PDFA} << /N 3 >> /PUT pdfmark
[{icc_PDFA} (%s) (r) file /PUT pdfmark
[/_objdef {OutputIntent_PDFA} /type /dict /OBJ pdfmark
[{OutputIntent_PDFA} <<
  /Type /OutputIntent
  /S /GTS_PDFA1
  /DestOutputProfile {icc_PDFA}
  /OutputConditionIdentifier (sRGB)
  /Info (sRGB IEC61966-2.1)
  /RegistryName (http://www.color.org)
>> /PUT pdfmark
[{Catalog} << /OutputIntents [{OutputIntent_PDFA}] >> /PUT pdfmark
`, escaped)
}

func pdfClaimsPDFA(path string) bool {
	markers, err := inspectPDFAMarkers(path)
	return err == nil && markers.identification
}
