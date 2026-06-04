//go:build windows

package inspection

import (
	"os"
	"syscall"
)

func platformHiddenEntry(info os.FileInfo) bool {
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attributes.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}
