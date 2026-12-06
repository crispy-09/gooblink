//go:build darwin

package mirror

import "os"

// findTool: Homebrew's (brew install scrcpy brings adb too).
func findTool(name string) string {
	for _, dir := range []string{"/opt/homebrew/bin/", "/usr/local/bin/"} {
		if st, err := os.Stat(dir + name); err == nil && st.Mode()&0o111 != 0 {
			return dir + name
		}
	}
	return ""
}

// toolEnv: scrcpy finds adb on PATH, and an app started from Finder has a bare one.
func toolEnv() []string {
	return append(os.Environ(), "PATH=/opt/homebrew/bin:/usr/local/bin:"+os.Getenv("PATH"))
}
