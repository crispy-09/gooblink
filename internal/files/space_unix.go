//go:build darwin || linux

package files

import "golang.org/x/sys/unix"

// freeSpace is what the disk holding dir has free for this user, or -1 when it can't be told.
func freeSpace(dir string) int64 {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
