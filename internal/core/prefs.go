package core

import (
	"sync"
)

// Defaults are every setting's value until the user changes it: the legacy app's (Prefs.swift), apart from the
// integrations that belonged to the retired apps. The frontend's defaults (frontend/src/lib/settings.svelte.js)
// mirror this list.
var Defaults = map[string]any{
	// notifications
	"mirrorNotifs": true, "notifSound": true, "skipSilent": true, "syncDismiss": true, "hideContent": false,
	"quietWhenPhoneDND": true, "skipMacCopies": true, "blocked": []string{}, "showCodes": true,
	"callAlerts": true, "pauseForCalls": true, "clickOpensOnPhone": true, "quietPhoneAtMac": false,
	"lowBatteryAlert": true, "lowBatteryLevel": 15,
	"notifyPhone": false, // proposed protocol: off until the phone app takes it
	// media
	"showPhoneMedia": true, "sendMacMedia": true, "phoneControlsMac": true, "macMediaSource": "",
	"handoff": true, "offerLeftBehind": true, "offerOnWake": true, "sleepSnapshot": true,
	// clipboard
	"clipToPhone": true, "clipFromPhone": true, "clipImages": true,
	// presence
	"lockWhenAway": false, "lockDelay": 30, "lockBySignal": true, "lockLevel": -82,
	"lockPhoneWithMac": false, "phoneCanLockMac": true,
	"arriveShortcut": "", "leaveShortcut": "", "callStartShortcut": "", "callEndShortcut": "",
	"dndOnShortcut": "", "dndOffShortcut": "",
	// files
	"receiveFiles": true, "openLinks": true, "directLink": true, "imageShrink": "lossless", "sendToPhone": true, "transferRoute": "auto", "imageRoute": "bluetooth",
	"transferNotif": false, "transferPanel": true,
	// panel buttons
	"menuRing": true, "menuDND": true, "menuLock": true, "menuFiles": true, "menuScreenshot": true, "menuCamera": true, "menuHotspot": false, "touchBar": true, "allowDial": false, "menuScreen": true, "mirror": true, "mirrorQuality": "balanced", "menuMusic": true,
	// remembered
	"phoneName": "",
	// appearance
	"phoneTheme": true, // the phone app takes this computer's colour (PROTOCOL.md)
}

// MemPrefs is a Prefs in memory (tests, and the simulator).
type MemPrefs struct {
	mu sync.Mutex
	v  map[string]any
	On func(key string)
}

// NewMemPrefs starts from Defaults.
func NewMemPrefs() *MemPrefs { return &MemPrefs{v: map[string]any{}} }

func (p *MemPrefs) get(k string) any {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.v[k]; ok {
		return v
	}
	return Defaults[k]
}

// Read helpers shared with the app's settings, which hold JSON (numbers as float64, lists as []any).

// AsBool reads a setting value as a bool.
func AsBool(v any) bool { b, _ := v.(bool); return b }

// AsInt reads a setting value as an int.
func AsInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// AsStr reads a setting value as a string.
func AsStr(v any) string { s, _ := v.(string); return s }

// AsStrings reads a setting value as a list of strings.
func AsStrings(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func (p *MemPrefs) Bool(k string) bool        { return AsBool(p.get(k)) }
func (p *MemPrefs) Int(k string) int          { return AsInt(p.get(k)) }
func (p *MemPrefs) Str(k string) string       { return AsStr(p.get(k)) }
func (p *MemPrefs) Strings(k string) []string { return AsStrings(p.get(k)) }
func (p *MemPrefs) Set(k string, v any) error {
	p.mu.Lock()
	p.v[k] = v
	on := p.On
	p.mu.Unlock()
	if on != nil {
		on(k)
	}
	return nil
}
