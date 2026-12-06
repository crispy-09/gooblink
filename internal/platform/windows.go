//go:build windows

package platform

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows. BUILT, NOT RUN.

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	lockWorkStation  = user32.NewProc("LockWorkStation")
	getLastInputInfo = user32.NewProc("GetLastInputInfo")
	getTickCount     = kernel32.NewProc("GetTickCount")
	getPowerStatus   = kernel32.NewProc("GetSystemPowerStatus")
)

type winScreen struct{}

// NewScreen is the Windows session.
func NewScreen() Screen { return winScreen{} }

func (winScreen) Lock() error {
	if r, _, err := lockWorkStation.Call(); r == 0 {
		return err
	}
	return nil
}

func (winScreen) IdleSeconds() float64 {
	info := struct{ size, time uint32 }{size: 8}
	if r, _, _ := getLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0
	}
	now, _, _ := getTickCount.Call()
	return float64(uint32(now)-info.time) / 1000
}

// FrontApp: plan — GetForegroundWindow, GetWindowThreadProcessId, QueryFullProcessImageName.
func (winScreen) FrontApp() string { return "" }

// Watch: plan — WTSRegisterSessionNotification (WTS_SESSION_LOCK/UNLOCK) and WM_POWERBROADCAST
// (PBT_APMSUSPEND/PBT_APMRESUMEAUTOMATIC) on a hidden window. Not written yet: lock and sleep go unreported.
func (winScreen) Watch(func(bool), func(), func()) {}

func battery() (int, bool, bool) {
	var s struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	if r, _, _ := getPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 || s.BatteryFlag == 128 || s.BatteryLifePercent > 100 {
		return -1, false, false
	}
	return int(s.BatteryLifePercent), s.ACLineStatus == 1, true
}

// markDownloaded writes the zone identifier a browser writes: Windows then asks before running the file.
func markDownloaded(path string) {
	_ = os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644)
}
