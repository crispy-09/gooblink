//go:build windows

package files

import "golang.org/x/sys/windows"

// freeSpace is what the disk holding dir has free for this user, or -1 when it can't be told.
func freeSpace(dir string) int64 {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return -1
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return -1
	}
	return int64(free)
}
