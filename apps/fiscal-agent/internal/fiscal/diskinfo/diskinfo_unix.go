//go:build !windows

package diskinfo

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Free returns the bytes this program may still write in dir.
func Free(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("diskinfo: %s: %w", dir, err)
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// SameDisk reports whether two existing folders are on the same volume.
func SameDisk(a, b string) (bool, error) {
	var dev [2]uint64
	for i, dir := range []string{a, b} {
		fi, err := os.Stat(dir)
		if err != nil {
			return false, fmt.Errorf("diskinfo: %w", err)
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return false, fmt.Errorf("diskinfo: %s: volume unknown", dir)
		}
		dev[i] = uint64(st.Dev)
	}
	return dev[0] == dev[1], nil
}
