package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/app"
	internalprogress "github.com/manuelkienlein/goarchive/internal/progress"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
)

func requireSummaryValue(t *testing.T, output, label, want string) {
	t.Helper()
	prefix := label + ":"
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			if got := strings.TrimSpace(strings.TrimPrefix(line, prefix)); got != want {
				t.Fatalf("summary value %q = %q, want %q; output = %q", label, got, want, output)
			}
			return
		}
	}
	t.Fatalf("summary lacks %q; output = %q", label, output)
}

func TestPromptStepsRenderOneControlAtATime(t *testing.T) {
	firstValue := ""
	secondValue := ""
	form := huh.NewForm(
		newPromptStep("Wizard", huh.NewInput().Title("First prompt").Value(&firstValue)),
		newPromptStep("Wizard", huh.NewInput().Title("Second prompt").Value(&secondValue)),
	).WithTheme(spacedPromptTheme(huh.ThemeFunc(huh.ThemeBase)))
	form.Init()

	if view := form.View(); !strings.Contains(view, "First prompt") || strings.Contains(view, "Second prompt") {
		t.Fatalf("first step view = %q", view)
	} else if lines := strings.Split(view, "\n"); len(lines) < 2 || strings.TrimSpace(lines[0]) != "Wizard" || strings.TrimSpace(lines[1]) != "" {
		t.Fatalf("first step lacks spacing after its title: %q", view)
	}
	form.NextGroup()
	if view := form.View(); strings.Contains(view, "First prompt") || !strings.Contains(view, "Second prompt") {
		t.Fatalf("second step view = %q", view)
	}
}

func TestSummaryLayoutAlignsLabelsAndIndentsContinuationLines(t *testing.T) {
	body := formatSummary(
		summaryItem("Name", "archive"),
		summaryItem("Sources", "/one\n/two"),
	)
	if want := "Name:     archive\nSources:  /one\n          /two"; body != want {
		t.Fatalf("summary = %q, want %q", body, want)
	}

	var output bytes.Buffer
	if err := writeSummary(&output, "Archive created", summaryItem("Name", "archive")); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "Archive created\n\nName:  archive\n"; got != want {
		t.Fatalf("written summary = %q, want %q", got, want)
	}
}

func TestProgressModelRendersKnownAndUnknownWork(t *testing.T) {
	model := newProgressModel(func() {}, false)
	updated, _ := model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseUpload, Object: "part.zip", Current: 512, Total: 1024,
	}))
	model = updated.(progressModel)
	updated, _ = model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseConnect, Object: "remote",
	}))
	model = updated.(progressModel)
	updated, _ = model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseHash, Object: "source files", Detail: "/a/very/large/photo.bmp", Current: 2048,
	}))
	model = updated.(progressModel)

	view := model.View().Content
	for _, want := range []string{
		"Uploading", "part.zip", "512 B/1.0 KiB", "Connecting", "remote",
		"Hashing", "2.0 KiB", "/a/very/large/photo.bmp",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view %q does not contain %q", view, want)
		}
	}
}

func TestProgressModelShowsVerifyIOWaitAfterStall(t *testing.T) {
	model := newProgressModel(func() {}, false)
	updated, _ := model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseVerify, Object: "source integrity", Current: 512, Total: 1024, Detail: "video.mp4",
	}))
	model = updated.(progressModel)
	key, _ := progressRowKey(internalprogress.Event{Phase: internalprogress.PhaseVerify, Object: "source integrity"})
	row := model.rows[key]
	row.changed = time.Now().Add(-6 * time.Second)
	model.rows[key] = row
	view := model.View().Content
	for _, want := range []string{"Verifying", "512 B/1.0 KiB", "video.mp4", "Waiting for source I/O 6s"} {
		if !strings.Contains(view, want) {
			t.Errorf("view %q does not contain %q", view, want)
		}
	}
}

func TestProgressModelShowsModernizeOverallAndConcurrentJobs(t *testing.T) {
	model := newProgressModel(func() {}, false)
	for _, event := range []internalprogress.Event{
		{Phase: internalprogress.PhaseModernize, Object: "all files", Current: 512, Total: 1024, Detail: "2 active jobs"},
		{Phase: internalprogress.PhaseModernizeFile, Object: "1/2", Current: 256, Total: 1024, Detail: "Converting: video-one.avi"},
		{Phase: internalprogress.PhaseModernizeFile, Object: "2/2", Current: 768, Total: 1024, Detail: "Validating output: video-two.mp4"},
	} {
		updated, _ := model.Update(progressEventMsg(event))
		model = updated.(progressModel)
	}
	view := model.View().Content
	for _, want := range []string{
		"Modernizing", "512 B/1.0 KiB", "2 active jobs",
		"Job", "1/2", "Converting: video-one.avi", "2/2", "Validating output: video-two.mp4",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view %q does not contain %q", view, want)
		}
	}
	if lines := strings.Count(view, "\n") + 1; lines != 3 {
		t.Errorf("modernization view has %d lines: %q", lines, view)
	}
}

func TestProgressModelCombinesArchivePartPackagingAndUpload(t *testing.T) {
	model := newProgressModel(func() {}, false)
	for _, event := range []internalprogress.Event{
		{Phase: internalprogress.PhasePackage, Object: "data/part-0001.zip", Current: 512, Total: 1024},
		{Phase: internalprogress.PhaseSpool, Object: "archives/2026/08/id/data/part-0001.zip", Current: 256, Total: -1},
	} {
		updated, _ := model.Update(progressEventMsg(event))
		model = updated.(progressModel)
	}
	if len(model.rows) != 1 || len(model.order) != 1 {
		t.Fatalf("part progress rows = %d, order = %#v", len(model.rows), model.order)
	}
	view := model.View().Content
	for _, want := range []string{"Archive part", "part-0001.zip", "512 B/1.0 KiB", "Packing 50%", "256 B staged"} {
		if !strings.Contains(view, want) {
			t.Errorf("packaging view %q does not contain %q", view, want)
		}
	}
	if strings.Contains(view, "\n") {
		t.Errorf("packaging and spooling use multiple lines: %q", view)
	}

	for _, event := range []internalprogress.Event{
		{Phase: internalprogress.PhasePackage, Object: "data/part-0001.zip", Current: 1024, Total: 1024, Done: true},
		{Phase: internalprogress.PhaseSpool, Object: "archives/2026/08/id/data/part-0001.zip", Current: 256, Total: -1, Done: true},
	} {
		updated, _ := model.Update(progressEventMsg(event))
		model = updated.(progressModel)
	}
	updated, _ := model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseUploadPrepare, Object: "archives/2026/08/id/data/part-0001.zip",
		Current: 128, Total: 256, Detail: "Calculating multipart checksums",
	}))
	model = updated.(progressModel)
	view = model.View().Content
	for _, want := range []string{"Packing ✓", "128 B/256 B", "Calculating multipart checksums"} {
		if !strings.Contains(view, want) {
			t.Errorf("preparation view %q does not contain %q", view, want)
		}
	}

	updated, _ = model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseUpload, Object: "archives/2026/08/id/data/part-0001.zip", Current: 128, Total: 256,
	}))
	model = updated.(progressModel)
	view = model.View().Content
	for _, want := range []string{"Archive part", "part-0001.zip", "128 B/256 B", "Packing ✓", "Uploading"} {
		if !strings.Contains(view, want) {
			t.Errorf("upload view %q does not contain %q", view, want)
		}
	}
	if len(model.rows) != 1 || strings.Contains(view, "\n") {
		t.Errorf("combined upload view = %q, rows = %d", view, len(model.rows))
	}

	updated, _ = model.Update(progressEventMsg(internalprogress.Event{
		Phase: internalprogress.PhaseUpload, Object: "archives/2026/08/id/data/part-0001.zip", Current: 256, Total: 256, Done: true,
	}))
	model = updated.(progressModel)
	view = model.View().Content
	if !strings.Contains(view, "✓ Archive part") || !strings.Contains(view, "Upload ✓") {
		t.Errorf("completed upload view = %q", view)
	}
}

func TestProgressModelKeepsCompletedLocalArchivePartOnFinish(t *testing.T) {
	model := newProgressModel(func() {}, false)
	for _, event := range []internalprogress.Event{
		{Phase: internalprogress.PhaseInventory, Object: "source files", Current: 1, Total: 1, Done: true},
		{Phase: internalprogress.PhasePackage, Object: "data/part-0001.zip", Current: 1024, Total: 1024, Done: true},
		{Phase: internalprogress.PhaseUpload, Object: "archives/id/data/part-0001.zip", Current: 768, Total: 768, Done: true},
		{Phase: internalprogress.PhasePackage, Object: "data/part-0002.zip", Current: 512, Total: 1024},
		{Phase: internalprogress.PhaseUpload, Object: "archives/id/data/part-0002.zip", Current: 384, Total: -1},
	} {
		updated, _ := model.Update(progressEventMsg(event))
		model = updated.(progressModel)
	}
	updated, _ := model.Update(progressFinishedMsg{})
	model = updated.(progressModel)

	if view := model.View().Content; view != "" {
		t.Errorf("finished managed view = %q, want empty view", view)
	}
	view := model.completedOutput()
	for _, want := range []string{
		"✓ Inventory", "✓ Archive part", "part-0001.zip", "768 B/768 B", "Packing ✓", "Upload ✓",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("finished local view %q does not contain %q", view, want)
		}
	}
	if strings.Contains(view, "part-0002.zip") {
		t.Errorf("finished local view contains incomplete row: %q", view)
	}
	if strings.Contains(view, "\x1b[") {
		t.Errorf("uncolored completed output contains ANSI sequences: %q", view)
	}
}

func TestArchivePartNameRejectsUnrelatedUploads(t *testing.T) {
	for _, event := range []internalprogress.Event{
		{Phase: internalprogress.PhaseUpload, Object: "manifest.json"},
		{Phase: internalprogress.PhaseDownload, Object: "data/part-0001.zip"},
		{Phase: internalprogress.PhaseUploadPrepare, Object: "data/photo.zip"},
		{Phase: internalprogress.PhaseUpload, Object: "data/photo.zip"},
	} {
		if name, ok := archivePartName(event); ok {
			t.Errorf("archivePartName(%#v) = %q, true", event, name)
		}
	}
}

func TestProgressModelCancelsWorkOnControlC(t *testing.T) {
	canceled := false
	model := newProgressModel(func() { canceled = true }, false)
	updated, command := model.Update(tea.KeyPressMsg(tea.Key{Code: 'c', Mod: tea.ModCtrl}))
	result := updated.(progressModel)
	if !canceled || !result.finished || command == nil {
		t.Errorf("ctrl+c = canceled:%t finished:%t command:%v", canceled, result.finished, command)
	}
}

func TestRepositoryWizardProviderPresets(t *testing.T) {
	options := repositoryAddOptions{path: "./repository", region: "fsn1", endpoint: "old", pathStyle: true}
	applyRepositoryProvider(&options, providerHetzner)
	if options.backend != "s3" || options.path != "" || options.endpoint != "https://fsn1.your-objectstorage.com" || options.pathStyle {
		t.Errorf("Hetzner options = %#v", options)
	}

	applyRepositoryProvider(&options, providerLocal)
	if options.backend != "local" || options.bucket != "" || options.endpoint != "" {
		t.Errorf("local options = %#v", options)
	}
}

func TestRepositoryAddWithoutNameFailsOutsideTerminal(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := NewRootCmd(&stdout, &stderr)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"repository", "add", "--path", "./repository"})

	err := root.ExecuteContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "repository name is required") {
		t.Fatalf("Execute() error = %v", err)
	}
}

func TestInvalidColorModeFailsClearly(t *testing.T) {
	root := NewRootCmd(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"version", "--color", "sometimes"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "invalid --color") {
		t.Fatalf("Execute() error = %v", err)
	}
}

func TestSplitSourcePathsPreservesSpacesAndSkipsBlankLines(t *testing.T) {
	paths := splitSourcePaths(" ./family photos \n\n./documents\n  ")
	if len(paths) != 2 || paths[0] != "./family photos" || paths[1] != "./documents" {
		t.Fatalf("splitSourcePaths() = %#v", paths)
	}
}

func TestCompactProgressDetailKeepsActionAndFilename(t *testing.T) {
	detail := "validating: /a/very/long/path/with/many/nested/directories/and/a/descriptive/photo.bmp"
	compact := compactProgressDetail(detail)
	if len([]rune(compact)) > 64 || !strings.HasPrefix(compact, "validating:") || !strings.HasSuffix(compact, "photo.bmp") {
		t.Errorf("compactProgressDetail() = %q", compact)
	}
}

func TestInteractiveWorkflowCommandsRequireArgumentsOutsideTerminal(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := []byte("default_repository: local\nrepositories:\n  local:\n    backend: local\n    local:\n      path: ./archives\n")
	if err := os.WriteFile(configFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		args []string
		want string
	}{
		{args: []string{"archive", "create"}, want: "source path is required"},
		{args: []string{"archive", "verify"}, want: "archive id is required"},
		{args: []string{"archive", "delete"}, want: "archive id is required"},
		{args: []string{"restore"}, want: "archive id is required"},
	}
	for _, test := range tests {
		t.Run(strings.Join(test.args, "-"), func(t *testing.T) {
			root := NewRootCmdWithServices(&bytes.Buffer{}, &bytes.Buffer{}, app.Services{Archives: &fakeArchiveService{}})
			root.SetIn(strings.NewReader(""))
			root.SetArgs(append(test.args, "--config", configFile))
			err := root.Execute()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Execute() error = %v, want %q", err, test.want)
			}
		})
	}
}
