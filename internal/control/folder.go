package control

import (
	"os"
	"path/filepath"
	"runtime"
)

// Folder is where the socket lives: GOOBLINK_RUN_DIR when set (tests, the simulator), else
//
//	macOS    ~/Library/Application Support/dev.goob.link/run
//	Linux    $XDG_RUNTIME_DIR/dev.goob.link (or ~/.config/dev.goob.link/run without one)
//	Windows  %LOCALAPPDATA%\dev.goob.link\run
//
// The folder is made mode 0700 (on Windows it inherits the user's private profile folder's permissions).
func Folder(appID string) string {
	if d := os.Getenv("GOOBLINK_RUN_DIR"); d != "" {
		return d
	}
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "Library", "Application Support", appID, "run")
	case "windows":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), appID, "run")
	default:
		if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
			return filepath.Join(x, appID)
		}
		c, _ := os.UserConfigDir()
		return filepath.Join(c, appID, "run")
	}
}
