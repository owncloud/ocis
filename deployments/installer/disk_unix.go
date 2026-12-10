//go:build linux || darwin || freebsd

package main

import (
	"path/filepath"
	"syscall"
)

func freeDiskGB(path string) float64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return -1
	}
	return float64(uint64(st.Bavail)*uint64(st.Bsize)) / (1 << 30)
}

// sameFilesystemAsRoot reports whether path, or its nearest existing parent,
// is on the same filesystem as "/".
func sameFilesystemAsRoot(path string) (same, ok bool) {
	var root, st syscall.Stat_t
	if syscall.Stat("/", &root) != nil {
		return false, false
	}
	for p := path; ; p = filepath.Dir(p) {
		if syscall.Stat(p, &st) == nil {
			return st.Dev == root.Dev, true
		}
		if p == "/" || p == "." {
			return false, false
		}
	}
}

// fileOwner returns the user id that owns path.
func fileOwner(path string) (int, bool) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, false
	}
	return int(st.Uid), true
}
