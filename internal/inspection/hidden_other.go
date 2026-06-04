//go:build !darwin && !windows

package inspection

import "os"

func platformHiddenEntry(os.FileInfo) bool {
	return false
}
