//go:build darwin

package inspection

import (
	"os"
	"syscall"
)

const darwinUserHiddenFlag = uint32(0x00008000)

func platformHiddenEntry(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Flags&darwinUserHiddenFlag != 0
}
