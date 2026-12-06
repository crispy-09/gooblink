package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Settings keeps the app's settings as one JSON object in the user's config folder
// (~/Library/Application Support/<name>/ on macOS, %AppData%\<name>\ on Windows, ~/.config/<name>/ on Linux),
// owner-only. The UI reads them all at start and writes one key at a time; every window is told about changes.
type Settings struct {
	app    *application.App
	path   string
	mu     sync.Mutex // guards values
	write  sync.Mutex // one Set at a time, from storing the value to telling the windows
	values map[string]any
	// onChange is told about every change (the core's SettingChanged), after it is stored.
	onChange func(key string)
}

func NewSettings(folder string) (*Settings, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	// A scratch folder for development runs, so they never touch the real settings.
	if d := os.Getenv("GOOBLINK_SETTINGS_DIR"); d != "" {
		dir = d
	}
	s := &Settings{path: filepath.Join(dir, folder, "settings.json"), values: map[string]any{}}
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &s.values); err != nil {
			s.values = map[string]any{} // a damaged file starts over rather than stopping the app
		}
	}
	return s, nil
}

// All returns every stored setting. Keys the UI hasn't stored yet are absent; the UI holds the defaults.
func (s *Settings) All() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]any, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out
}

// Get reads one stored setting.
func (s *Settings) Get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[key]
	return v, ok
}

// Bool reads a stored boolean, or def if it isn't stored.
func (s *Settings) Bool(key string, def bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.values[key].(bool); ok {
		return v
	}
	return def
}

// Set stores one setting and tells every window, so the panel and the main window stay in step. `from` names the
// window that made the change (any string it picks); the broadcast carries it, so that window can skip its own echo
// (it already shows the value, and an echo arriving after a newer change would undo that change on screen).
// Calls run one at a time, so the file and the broadcasts follow the order the changes were made in. (The
// frontend also sends them one after another: Wails runs each binding call on its own goroutine.)
func (s *Settings) Set(key string, value any, from string) error {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.Lock()
	s.values[key] = value
	data, err := json.MarshalIndent(s.values, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := writeFileAtomic(s.path, data); err != nil {
		return err
	}
	if s.app != nil {
		s.app.Event.Emit("settings:changed", map[string]any{"key": key, "value": value, "from": from})
	}
	if s.onChange != nil {
		go s.onChange(key)
	}
	return nil
}

// LaunchAtLogin reports whether the app starts when the user logs in.
func (s *Settings) LaunchAtLogin() (bool, error) {
	st, err := s.app.Autostart.Status()
	if err != nil {
		return false, err
	}
	return st.Enabled, nil
}

// SetLaunchAtLogin turns starting at login on or off. The app then starts in the tray (--hidden).
func (s *Settings) SetLaunchAtLogin(on bool) error {
	if on {
		return s.app.Autostart.EnableWithOptions(application.AutostartOptions{Arguments: []string{"--hidden"}})
	}
	return s.app.Autostart.Disable()
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
