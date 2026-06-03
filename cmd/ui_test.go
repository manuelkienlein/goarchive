package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"GoArchive/internal/app"
	internalprogress "GoArchive/internal/progress"

	tea "charm.land/bubbletea/v2"
)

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
