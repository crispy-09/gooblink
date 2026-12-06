//go:build !darwin

package mirror

import "os"

// Windows and Linux: planned, not built yet, so the buttons don't show there.
//
// Windows: scrcpy's release zip carries scrcpy.exe and adb.exe together; look on PATH (exec.LookPath), then in
// %LOCALAPPDATA%\Microsoft\WinGet\Links (winget install Genymobile.scrcpy) and %USERPROFILE%\scoop\shims; start
// it with CREATE_NO_WINDOW so no console flashes up, and stop it with taskkill /T (it has no SIGINT).
// Linux: scrcpy and adb from the distribution or snap (/snap/bin) on PATH; under Flatpak, through flatpak-spawn
// --host, which needs the --talk-name=org.freedesktop.Flatpak permission, written down for the user to grant.
// The route (cable, wireless, the phone's own network) is the core's and is the same everywhere; joining the
// phone's network needs the Wi-Fi join of internal/platform on that system, which is itself planned.
func findTool(string) string { return "" }

func toolEnv() []string { return os.Environ() }
