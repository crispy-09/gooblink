//go:build !darwin && !linux && !windows

package files

// freeSpace can't be told on this system.
func freeSpace(string) int64 { return -1 }
