//go:build darwin

package inspection

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type darwinFileInfo struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (info darwinFileInfo) Sys() any {
	return &info.stat
}

func TestPlatformHiddenEntryRecognizesDarwinUserHiddenFlag(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "native-hidden.txt")
	if err := os.WriteFile(fileName, []byte("hidden"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(fileName)
	if err != nil {
		t.Fatal(err)
	}

	hidden := darwinFileInfo{FileInfo: info, stat: syscall.Stat_t{Flags: darwinUserHiddenFlag}}
	if !platformHiddenEntry(hidden) {
		t.Fatal("platformHiddenEntry() = false for UF_HIDDEN")
	}
	visible := darwinFileInfo{FileInfo: info}
	if platformHiddenEntry(visible) {
		t.Fatal("platformHiddenEntry() = true without UF_HIDDEN")
	}
}
