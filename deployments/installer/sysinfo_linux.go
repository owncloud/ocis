package main

import "syscall"

func totalMemoryGB() float64 {
	var si syscall.Sysinfo_t
	if err := syscall.Sysinfo(&si); err != nil {
		return -1
	}
	return float64(uint64(si.Totalram)*uint64(si.Unit)) / (1 << 30)
}
