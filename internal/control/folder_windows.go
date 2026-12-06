package control

import "os"

// ensureFolder makes dir under the user's own local application data folder, whose permissions it inherits
// (the user, SYSTEM and administrators). The peer check (same SID) is GoobKit's mediasource checker.
func ensureFolder(dir string) error { return os.MkdirAll(dir, 0o700) }

func umask(int) int { return 0 }
