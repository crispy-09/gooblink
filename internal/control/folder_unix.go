//go:build !windows

package control

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// ensureFolder makes dir (0700) and checks it is a directory of this user's with no access for anyone else.
func ensureFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR || int(st.Uid) != os.Getuid() || st.Mode&0o077 != 0 {
		return errors.New("the control folder isn't private: " + dir)
	}
	return nil
}

func umask(m int) int { return unix.Umask(m) }
