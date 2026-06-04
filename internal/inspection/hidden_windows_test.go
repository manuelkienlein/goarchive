//go:build windows

package inspection

import (
	"os"
	"syscall"
	"testing"
	"time"
)

type windowsFileInfo struct {
	attributes uint32
}

func (info windowsFileInfo) Name() string       { return "native-hidden.txt" }
func (info windowsFileInfo) Size() int64        { return 0 }
func (info windowsFileInfo) Mode() os.FileMode  { return 0 }
func (info windowsFileInfo) ModTime() time.Time { return time.Time{} }
func (info windowsFileInfo) IsDir() bool        { return false }
func (info windowsFileInfo) Sys() any {
	return &syscall.Win32FileAttributeData{FileAttributes: info.attributes}
}

func TestPlatformHiddenEntryRecognizesWindowsHiddenAttribute(t *testing.T) {
	if !platformHiddenEntry(windowsFileInfo{attributes: syscall.FILE_ATTRIBUTE_HIDDEN}) {
		t.Fatal("platformHiddenEntry() = false for FILE_ATTRIBUTE_HIDDEN")
	}
	if platformHiddenEntry(windowsFileInfo{}) {
		t.Fatal("platformHiddenEntry() = true without FILE_ATTRIBUTE_HIDDEN")
	}
}
