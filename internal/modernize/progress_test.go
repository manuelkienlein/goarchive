package modernize

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	"github.com/manuelkienlein/goarchive/internal/inspection"
	"github.com/manuelkienlein/goarchive/internal/progress"
)

func TestFFmpegProgressReporterUsesMediaTimestamp(t *testing.T) {
	var fractions []float64
	report := ffmpegProgressReporter(2*time.Second, func(fraction float64) {
		fractions = append(fractions, fraction)
	})
	report("frame=20")
	report("out_time_us=1000000")
	report("progress=end")

	if len(fractions) != 2 || fractions[0] != 0.5 || fractions[1] != 1 {
		t.Fatalf("reported fractions = %v", fractions)
	}
}

func TestFFmpegConvertStreamsLiveProgress(t *testing.T) {
	runner := &streamingFFmpegTestRunner{}
	selected := newFFmpegConverterWithOptions(
		runner,
		ffmpegMP4H264,
		compressionForLevel(defaultCompressionLevel),
		ValidationFull,
	).(progressAwareConverter)
	var fractions []float64
	err := selected.ConvertWithProgress(
		context.Background(),
		filepath.Join(t.TempDir(), "source.avi"),
		filepath.Join(t.TempDir(), "output.mp4"),
		func(fraction float64) { fractions = append(fractions, fraction) },
	)
	if err != nil {
		t.Fatal(err)
	}
	if !containsString(runner.arguments, "-progress") || !containsString(runner.arguments, "pipe:1") {
		t.Fatalf("FFmpeg arguments = %v", runner.arguments)
	}
	if len(fractions) < 2 || fractions[0] != 0.5 || fractions[len(fractions)-1] != 1 {
		t.Fatalf("live progress = %v", fractions)
	}
}

func TestFFmpegStandardValidationSkipsFullDecode(t *testing.T) {
	runner := &recordingMediaRunner{}
	selected := newFFmpegConverterWithOptions(
		runner,
		ffmpegMKVFFV1,
		compressionForLevel(defaultCompressionLevel),
		ValidationStandard,
	)
	if containsString(selected.ValidationSteps(), "full-decode") {
		t.Fatalf("standard validation steps = %v", selected.ValidationSteps())
	}
	aware := selected.(progressAwareConverter)
	var finalProgress float64
	if err := aware.ValidateWithProgress(context.Background(), "source.avi", "output.mkv", func(fraction float64) {
		finalProgress = fraction
	}); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "ffprobe" {
		t.Fatalf("standard validation commands = %v", runner.calls)
	}
	if finalProgress != 1 {
		t.Fatalf("standard validation progress = %v", finalProgress)
	}
}

func TestStageOperationsHonorsJobs(t *testing.T) {
	workspace := t.TempDir()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	selected := &concurrencyProbeConverter{started: started, release: release}
	var jobRows sync.Map
	reporter := progress.ReporterFunc(func(event progress.Event) {
		if event.Phase == progress.PhaseModernizeFile {
			jobRows.Store(event.Object, struct{}{})
		}
	})
	operations := make([]modernizationOperation, 0, 2)
	for _, name := range []string{"one", "two"} {
		source := filepath.Join(workspace, name+".txt")
		if err := os.WriteFile(source, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(source)
		if err != nil {
			t.Fatal(err)
		}
		operations = append(operations, modernizationOperation{
			operation:    "convert",
			targetRoot:   workspace,
			sourcePath:   source,
			targetPath:   filepath.Join(workspace, "outputs", name+".bin"),
			info:         info,
			sourceFormat: "txt",
			targetFormat: "bin",
			converter:    selected,
		})
	}
	result := make(chan error, 1)
	go func() {
		result <- stageOperations(
			context.Background(),
			operations,
			2,
			newWeightedProgress(nil, progress.PhaseConvert, "convert", operations),
			newWeightedProgress(nil, progress.PhaseValidate, "validate", operations),
			reporter,
		)
	}()
	for count := 0; count < 2; count++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			close(release)
			<-result
			t.Fatalf("only %d conversions started concurrently", count)
		}
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if selected.maximum.Load() != 2 {
		t.Fatalf("maximum parallel conversions = %d", selected.maximum.Load())
	}
	for _, job := range []string{"1/2", "2/2"} {
		if _, found := jobRows.Load(job); !found {
			t.Errorf("missing progress row for job %s", job)
		}
	}
}

func TestStageOperationsContinuesAfterOutputWithoutSizeSavings(t *testing.T) {
	workspace := t.TempDir()
	var converted atomic.Int32
	operations := make([]modernizationOperation, 0, 2)
	for index, name := range []string{"no-savings", "successful"} {
		source := filepath.Join(workspace, name+".mp4")
		if err := os.WriteFile(source, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(source)
		if err != nil {
			t.Fatal(err)
		}
		operations = append(operations, modernizationOperation{
			operation:    "convert",
			targetRoot:   workspace,
			sourcePath:   source,
			targetPath:   filepath.Join(workspace, "outputs", name+".mp4"),
			info:         info,
			sourceFormat: "mp4",
			targetFormat: "mp4",
			converter: sizeOutcomeConverter{
				noSavings: index == 0,
				converted: &converted,
			},
		})
	}

	err := stageOperations(
		context.Background(),
		operations,
		1,
		newWeightedProgress(nil, progress.PhaseConvert, "convert", operations),
		newWeightedProgress(nil, progress.PhaseValidate, "validate", operations),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, operation := range operations {
			if operation.stagePath != "" {
				_ = os.Remove(operation.stagePath)
			}
		}
	}()
	if converted.Load() != 2 {
		t.Fatalf("conversions run = %d, want 2", converted.Load())
	}
	if !operations[0].skipped || operations[0].stagePath != "" {
		t.Fatalf("no-savings operation = %#v", operations[0])
	}
	if operations[1].skipped || operations[1].entry.Operation != "convert" {
		t.Fatalf("successful operation = %#v", operations[1])
	}
	if published := publishedOperations(operations); len(published) != 1 || published[0].sourcePath != operations[1].sourcePath {
		t.Fatalf("published operations = %#v", published)
	}
}

func TestStageOperationKeepsOriginalInDirectoryWhenConversionHasNoSizeSavings(t *testing.T) {
	workspace := t.TempDir()
	sourceRoot := filepath.Join(workspace, "source")
	source := filepath.Join(sourceRoot, "video.mov")
	if err := os.MkdirAll(filepath.Dir(source), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte("original video bytes")
	if err := os.WriteFile(source, original, 0o640); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	var converted atomic.Int32
	selected := sizeOutcomeConverter{noSavings: true, converted: &converted}
	detected := inspection.FileFormat{Format: "mov", MediaType: "video/quicktime"}
	analysis := scanResult{
		allFiles: []scannedFile{{path: source, info: info, detected: detected}},
		files: []analyzedFile{{
			path:         source,
			info:         info,
			detected:     detected,
			converter:    selected,
			availability: converterAvailability{Available: true},
		}},
	}
	sources, err := normalizeRunSources([]string{sourceRoot}, false)
	if err != nil {
		t.Fatal(err)
	}
	operations, _, err := (&Service{}).buildOperations(app.ModernizeRequest{
		Mode: ModeDirectory, TargetDir: filepath.Join(workspace, "target"),
	}, ModeDirectory, sources, analysis)
	if err != nil {
		t.Fatal(err)
	}
	if len(operations) != 1 {
		t.Fatalf("operations = %#v", operations)
	}
	operation := operations[0]
	entry, err := stageOperation(
		context.Background(),
		&operation,
		0,
		newWeightedProgress(nil, progress.PhaseConvert, "convert", operations),
		newWeightedProgress(nil, progress.PhaseValidate, "validate", operations),
		&fileProgress{},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(operation.stagePath)
	if operation.skipped || operation.operation != "copy" || operation.targetPath != operation.fallbackTargetPath {
		t.Fatalf("fallback operation = %#v", operation)
	}
	if entry.Operation != "copy" || entry.TargetFormat != "mov" || entry.Converter.Name != "identity-copy" {
		t.Fatalf("fallback provenance = %#v", entry)
	}
	if entry.Converter.Parameters["reason"] != "converted-output-not-smaller" {
		t.Fatalf("fallback parameters = %#v", entry.Converter.Parameters)
	}
	output, err := os.ReadFile(operation.stagePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != string(original) || entry.Input.Checksums["sha256"] != entry.Output.Checksums["sha256"] {
		t.Fatalf("fallback output = %q; entry = %#v", output, entry)
	}
}

func TestNormalizeModernizeJobsRejectsUnsafeValues(t *testing.T) {
	if jobs, err := normalizeModernizeJobs(0); err != nil || jobs != 1 {
		t.Fatalf("default jobs = %d, %v", jobs, err)
	}
	for _, jobs := range []int{-1, 65} {
		if _, err := normalizeModernizeJobs(jobs); err == nil {
			t.Errorf("jobs %d was accepted", jobs)
		}
	}
	if _, err := normalizeEncodingSpeed("turbo"); err == nil {
		t.Error("unknown encoding speed was accepted")
	}
	if _, err := normalizeValidationLevel("quick"); err == nil {
		t.Error("unknown validation level was accepted")
	}
}

type streamingFFmpegTestRunner struct {
	arguments []string
}

func (*streamingFFmpegTestRunner) LookPath(name string) (string, error) {
	return "/test/" + name, nil
}

func (*streamingFFmpegTestRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name == "ffprobe" {
		return []byte("2.0\n"), nil
	}
	return nil, errors.New("unexpected command: " + name)
}

func (runner *streamingFFmpegTestRunner) RunStreaming(_ context.Context, name string, arguments []string, onLine func(string)) ([]byte, error) {
	if name != "ffmpeg" {
		return nil, errors.New("unexpected streaming command: " + name)
	}
	runner.arguments = append([]string(nil), arguments...)
	onLine("out_time_us=1000000")
	onLine("progress=end")
	return nil, nil
}

type recordingMediaRunner struct {
	calls []string
}

func (*recordingMediaRunner) LookPath(name string) (string, error) {
	return "/test/" + name, nil
}

func (runner *recordingMediaRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	runner.calls = append(runner.calls, name)
	if name == "ffprobe" {
		return []byte(`{"streams":[{"codec_name":"ffv1","codec_type":"video","codec_tag_string":""}]}`), nil
	}
	return nil, nil
}

type concurrencyProbeConverter struct {
	active  atomic.Int32
	maximum atomic.Int32
	started chan struct{}
	release chan struct{}
}

func (*concurrencyProbeConverter) Name() string                  { return "concurrency-probe" }
func (*concurrencyProbeConverter) Version() string               { return "1" }
func (*concurrencyProbeConverter) TargetFormat() string          { return "bin" }
func (*concurrencyProbeConverter) Parameters() map[string]string { return nil }
func (*concurrencyProbeConverter) ValidationSteps() []string     { return []string{"test"} }
func (*concurrencyProbeConverter) Availability(context.Context) converterAvailability {
	return converterAvailability{Available: true}
}

func (value *concurrencyProbeConverter) Convert(ctx context.Context, source, destination string) error {
	active := value.active.Add(1)
	defer value.active.Add(-1)
	for {
		maximum := value.maximum.Load()
		if active <= maximum || value.maximum.CompareAndSwap(maximum, active) {
			break
		}
	}
	value.started <- struct{}{}
	select {
	case <-value.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return copyFile(ctx, source, destination)
}

func (*concurrencyProbeConverter) Validate(context.Context, string, string) error { return nil }

type sizeOutcomeConverter struct {
	noSavings bool
	converted *atomic.Int32
}

func (value sizeOutcomeConverter) Name() string            { return "size-outcome" }
func (sizeOutcomeConverter) Version() string               { return "1" }
func (sizeOutcomeConverter) TargetFormat() string          { return "mp4" }
func (sizeOutcomeConverter) Parameters() map[string]string { return nil }
func (sizeOutcomeConverter) ValidationSteps() []string     { return []string{"test"} }
func (sizeOutcomeConverter) Availability(context.Context) converterAvailability {
	return converterAvailability{Available: true}
}

func (value sizeOutcomeConverter) Convert(ctx context.Context, source, destination string) error {
	value.converted.Add(1)
	return copyFile(ctx, source, destination)
}

func (value sizeOutcomeConverter) Validate(_ context.Context, source, destination string) error {
	if !value.noSavings {
		return nil
	}
	sourceInfo, sourceErr := os.Stat(source)
	destinationInfo, destinationErr := os.Stat(destination)
	if sourceErr != nil || destinationErr != nil {
		return errors.New("stat test conversion")
	}
	return &outputNotSmallerError{
		targetFormat: "mp4",
		outputSize:   destinationInfo.Size(),
		sourceSize:   sourceInfo.Size(),
	}
}
