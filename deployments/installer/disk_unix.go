//go:build linux || darwin || freebsd

package main

import "syscall"

func freeDiskGB(path string) float64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return -1
	}
	return float64(uint64(st.Bavail)*uint64(st.Bsize)) / (1 << 30)
}
