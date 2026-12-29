package diskinfo

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// Free returns the bytes this program may still write in dir.
func Free(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, fmt.Errorf("diskinfo: %w", err)
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, fmt.Errorf("diskinfo: %s: %w", dir, err)
	}
	return free, nil
}

// SameDisk reports whether two existing folders are on the same volume. Two partitions of one disk
// are two volumes: Windows does not say more without administrator rights.
func SameDisk(a, b string) (bool, error) {
	var root [2]string
	for i, dir := range []string{a, b} {
		if _, err := os.Stat(dir); err != nil {
			return false, fmt.Errorf("diskinfo: %w", err)
		}
		p, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			return false, fmt.Errorf("diskinfo: %w", err)
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		if err := windows.GetVolumePathName(p, &buf[0], uint32(len(buf))); err != nil {
			return false, fmt.Errorf("diskinfo: %s: %w", dir, err)
		}
		root[i] = windows.UTF16ToString(buf)
	}
	return strings.EqualFold(root[0], root[1]), nil
}
