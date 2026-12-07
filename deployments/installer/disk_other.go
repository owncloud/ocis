//go:build !(linux || darwin || freebsd)

package main

// freeDiskGB is unknown on this platform.
func freeDiskGB(string) float64 { return -1 }

func sameFilesystemAsRoot(string) (bool, bool) { return false, false }

func fileOwner(string) (int, bool) { return 0, false }
