//go:build !linux

package main

// totalMemoryGB is only implemented on Linux; -1 means unknown.
func totalMemoryGB() float64 { return -1 }
