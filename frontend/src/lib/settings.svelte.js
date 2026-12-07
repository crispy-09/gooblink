// The app's settings as one reactive object, shared by the main window and the panel. Values live in Go
// (settings.go: a JSON file in the user's config folder); every change is broadcast, so both windows stay in step.
// Defaults live here: a key only reaches the file once the user changes it.
import { Events } from '@wailsio/runtime'
import { Settings } from '../../bindings/gooblink/index.js'

// Mirrors core.Defaults (internal/core/prefs.go): the core reads the same keys from the same file.
export const defaults = {
  tray: true, // show the menu bar / tray icon
  trayBattery: true, // macOS: the phone's battery in that icon
  dock: true, // macOS: the Dock icon; off = menu bar only, in the Dock while the window is open
  // notifications
  mirrorNotifs: true, notifSound: true, skipSilent: true, syncDismiss: true, hideContent: false,
  quietWhenPhoneDND: true, skipMacCopies: true, blocked: [], showCodes: true,
  callAlerts: true, pauseForCalls: true, clickOpensOnPhone: true, quietPhoneAtMac: false,
  lowBatteryAlert: true, lowBatteryLevel: 15, notifyPhone: false,
  // media
  showPhoneMedia: true, sendMacMedia: true, phoneControlsMac: true, macMediaSource: '', handoff: true, offerLeftBehind: true, offerOnWake: true, sleepSnapshot: true,
  // clipboard
  clipToPhone: true, clipFromPhone: true, clipImages: true,
  // presence
  lockWhenAway: false, lockDelay: 30, lockBySignal: true, lockLevel: -82, lockPhoneWithMac: false, phoneCanLockMac: true,
  arriveShortcut: '', leaveShortcut: '', callStartShortcut: '', callEndShortcut: '', dndOnShortcut: '', dndOffShortcut: '',
  // files
  receiveFiles: true, openLinks: true, directLink: true, imageShrink: 'lossless', sendToPhone: true, transferRoute: 'auto', imageRoute: 'bluetooth', transferNotif: false,
  transferPanel: true,
  // panel buttons
  menuRing: true, menuDND: true, menuLock: true, menuFiles: true, menuScreenshot: true, menuCamera: true, menuHotspot: false, touchBar: true, allowDial: false, menuScreen: true, mirror: true, mirrorQuality: 'balanced', menuMusic: true,
  // appearance
  phoneTheme: true,
}

export const settings = $state({ ...defaults })

// Names this window in the changes it sends, so it can ignore their echo.
const me = crypto.randomUUID()

export async function loadSettings() {
  Object.assign(settings, defaults, await Settings.All())
  Events.On('settings:changed', (e) => {
    const { key, value, from } = e.data ?? {}
    if (from !== me && key in defaults) settings[key] = value
  })
}

// Changes go to Go one after another: each binding call runs on its own goroutine there, so two quick changes
// sent together could be stored in the wrong order.
let queue = Promise.resolve()
export function setSetting(key, value) {
  settings[key] = value
  const done = queue.then(() => Settings.Set(key, value, me))
  queue = done.catch(() => {})
  return done
}

export const launchAtLogin = {
  get: () => Settings.LaunchAtLogin(),
  set: (on) => Settings.SetLaunchAtLogin(on),
}

