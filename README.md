# GoobLink

Links an Android phone and a computer over Bluetooth LE: the phone's notifications (reply, buttons, dismiss), music both ways with hand-over, clipboard both ways, files and pictures both ways, the phone's battery and signal, ringing it, its Do Not Disturb, and locking the computer when the phone leaves.

This folder is the **new desktop GoobLink**: one Go codebase for macOS, Windows and Linux, drawn with [Wails](https://v3.wails.io) and GoobKit, that speaks **the legacy protocol unchanged**, so the phone app in `the legacy GoobLink checkout/android` works with it as it is. The legacy Mac app (`the legacy GoobLink checkout/mac`, Swift) is what the user runs every day; nothing here has replaced it yet.

**Status (first milestone):** the core, the features and the app are written and tested against a **simulated phone** on macOS. **It has not been connected to the real phone**: that was off limits while the legacy app holds the link (see "Not yet tried"). Windows and Linux are **built, not run**.

## What is here

| Part | What it does | Tested |
| --- | --- | --- |
| `internal/proto` | Frames, pairing maths (P-256, HKDF, the six-digit code), AES-GCM sessions with counter nonces, message helpers. | The legacy apps' test vectors (all match), pairing, replay, every-bit tampering, reordering, wrong keys, short and oversized input, frames cut at every byte. |
| `internal/link` | The computer's side of the link: states, pairing with code confirmation, hello and session keys, the ping and silence rules, proving a connection, renewing a stuck radio, services changing, data channels. A port of `Link.swift`. | Against the simulated phone: 17 tests, including replay and tampering from both sides, wrong key ending in "pair again", a phone that goes silent, a radio that never connects, MTU 23. |
| `internal/phonesim` | A simulated phone that behaves like the Android app (`BleLink.kt`, `Bridge.kt`, `NotifListener.kt`, the file transfers), over a loopback radio. It never dials, whatever it is sent. | Used by every test above and below. |
| `internal/ble` | Bluetooth LE central. macOS: a small CoreBluetooth shim (cgo). Windows and Linux: [tinygo bluetooth](https://github.com/tinygo-org/bluetooth) (WinRT, BlueZ). | macOS: powers on and scans (`tools/blescan`: 20 devices heard in 8 s); **never connected to anything**. Windows, Linux: **built, not run**. |
| `internal/files` | Files both ways: the computer listens, the phone connects over Wi-Fi or a Bluetooth data channel (L2CAP), pieces sealed with a key of their own; route choice (best way, Wi-Fi only, Bluetooth only, pictures by Bluetooth); no overwriting ("photo 2.jpg"); names made safe. | Both ways over Wi-Fi (loopback) and the simulated data channel; wrong key, unknown id, cut-off file, unsafe names. |
| `internal/heur` | Login codes, web addresses, "the same notification", "the same song". A port of `Heuristics.swift`. | The legacy test cases. |
| `internal/core` | The features on top of the link: notifications (list, banners, dismiss, reply, buttons, open on the phone, codes, duplicates, calls), clipboard both ways, status and low battery, ring, Do Not Disturb, quiet while at the computer, locking (link down, weak signal, from the phone, the phone with the computer), music both ways and hand-over, files, the direct link, shortcuts. A port of `Bridge.swift` and its helpers. | 20 tests against the simulated phone. |
| `internal/media` | GoobLink as a consumer of media sources (GoobKit's contract): finds the running sources, follows what they play and their queue, commands, artwork, hand-over with `playItems`. | GoobKit's server in-process; and signed, with real programs: **GoobBar's GoobTestSource** (state, queue, artwork, a hand-over it answered "none of these songs") and **GoobMusic** (connected and read its state). |
| `internal/platform` | What differs per system (see below). | macOS: clipboard change count, idle time, front app, battery, keychain write/read/delete under a test service, Accessibility check, Wi-Fi address. Lock screen and the Wi-Fi join **not run** (they lock the screen and take the computer off its Wi-Fi). |
| `main.go`, `tray.go`, `service.go`, `wire.go`, `frontend/` | The app: menu bar panel and window on GoobKit, the suite theme, bindings for the frontend. From GoobKit's template. | Run against the simulated phone; every pane and the panel screenshotted. |

### The app

- **Menu bar panel** (macOS; the tray opens the window elsewhere): the phone's name, connection, battery and signal; a row of round, one-colour buttons with tooltips (ring, Do Not Disturb, lock the phone, send files, screenshot of the phone), each hidden or shown by its own switch in General; what plays on the phone and here, with hand-over buttons; the notifications with dismiss, reply and open-on-phone.
- **Window:** *Phone* (the same, larger, with labelled buttons; files dropped on it go to the phone) and the settings panes General, Notifications, Media, Clipboard, Focus, Continuity, Files, Pairing, Appearance. Every feature has its own switch; numbers sit next to their stepper arrows (lock delay, signal level, low-battery level).
- **Ids:** bundle id, single-instance key and keychain service `dev.goob.link`; settings in `<config folder>/dev.goob.link/settings.json`. None of them is the legacy app's, so the two can't meet.
- **From a script** (reaches the running app): `GoobLink --ring`, `--phone-dnd on|off`, `--settings <pane>`, and `notify <title> [text]` (proposed, below).

Design changes from the legacy panes, and why:

- *Mirroring* and *Integrations* are gone for now: scrcpy windows aren't built yet, and the integrations were LyricsBar and Goob Message, both retired from the ecosystem (GoobBar plugins replace the Touch Bar part; not written yet).
- Calls moved into *Notifications* (they arrive as notifications); the Do Not Disturb shortcuts moved to *Focus*; *Continuity* is locking, pages and arrive/leave.
- A login code is a **"Copy 123456" button on the notification** instead of a second notification: one banner per message.
- The **phone** is a page of its own in the window, not only the panel, so a keyboard and a bigger list are there when wanted.

### Per system

| Job | macOS | Windows | Linux |
| --- | --- | --- | --- |
| Bluetooth LE central | CoreBluetooth shim: L2CAP, services changed, signal of the connected phone, per-packet write sizes | WinRT via tinygo bluetooth: no signal reading, no services-changed, no L2CAP (files go by Wi-Fi) | BlueZ via tinygo bluetooth: the same gaps |
| Pairing key | Keychain (`dev.goob.link`) | Credential Manager (go-keyring) | Secret Service (go-keyring) |
| Notifications with reply and buttons | Wails' notifications service (UserNotifications) | the same service (toasts) | the same service (D-Bus) |
| Clipboard | NSPasteboard: change count, concealed types, files, pictures | text only, polled (plan: clipboard sequence number and formats) | text only, wl-clipboard or xclip (plan: data-control protocols) |
| Locking the screen; knowing it locked; sleep and wake | private login call; distributed notifications; workspace notifications | `LockWorkStation`; plan: WTS session and power notifications | `loginctl lock-session`; plan: logind signals |
| Idle time; front app | CoreGraphics; NSWorkspace | `GetLastInputInfo`; plan for the front app | plan: D-Bus idle monitors |
| Other apps' banners (duplicates) | Accessibility | plan: UserNotificationListener (needs a packaged app) | likely dropped |
| Battery | IOKit | `GetSystemPowerStatus` | `/sys/class/power_supply` |
| Direct link (joining the phone's network) | `networksetup` (**not run**) | plan: `netsh wlan` | plan: NetworkManager |
| Downloads marked as from elsewhere | quarantine attribute | Zone.Identifier | none |
| Shortcuts at arrive/leave/calls/DND | Shortcuts app | none (plan: a script the user picks) | none |
| Media sources | GoobKit `mediasource` (App Group folder, code signatures) | GoobKit `mediasource` (written, not run there) | the same |

Plans for the stubs are written beside them in `internal/platform/other.go`, `windows.go` and `linux.go`.

### Proposed: the computer's notifications on the phone

Designed, with the computer's half built behind a switch that is off (Settings › Notifications › *To the phone*): `GoobLink notify <title> [text]` sends a `mnotif` message, which today's phone app ignores. The design, including how a notification is never shown twice, is in `PROTOCOL.md` ("Proposed"); it needs the phone app's half before it does anything.

### Not built yet

Screen and camera mirroring (scrcpy), the Share menu and Services, the phone's photo for an app here, GoobBar plugins, `--status`, shrinking PNGs before they cross, the phone's hotspot button, Spotify routes (the Spotify source's job), carrying on with a phone queue song by song on the phone side (the phone app does that itself).

### Not yet tried

- **The real phone**, over the air: pairing, the session, every feature. A true over-the-air loop on this Mac alone isn't possible (a Mac can't connect to its own advertisement), and advertising the phone's service UUID here would have drawn in the legacy app. Everything above was proven against the simulated phone over a loopback radio.
- **Notifications on screen:** the app's banners need a bundled, signed app and the user's permission; tonight's runs used the simulator's quiet notifier.
- **Windows and Linux:** cross-compiled (Windows: the whole app; Linux: everything but the window, which needs the GTK headers), never run.

## Building and testing

- Tests: `go test -race ./internal/...` (about 50 s); `go test -tags goobdev ./internal/media` (needs the GoobKit folder next to this one).
- System test on macOS (reads, never changes, the clipboard; writes and deletes one keychain item under `dev.goob.link.test`): `GOOBLINK_TEST_SYSTEM=1 go test -run Darwin ./internal/platform`.
- App: `wails3 build` (production). A development build, `wails3 build EXTRA_TAGS=goobdev`, can run against the simulated phone: `GOOBLINK_SIM=1 GOOBLINK_KEYCHAIN=memory GOOBLINK_SETTINGS_DIR=<scratch> GOOB_CONFIG_DIR=<scratch> bin/GoobLink` (no Bluetooth, no system notifications, its own clipboard and screen; `GOOBLINK_PANE=<pane>` or `GOOBLINK_PANEL=1` opens at a pane or shows the panel, for screenshots).
- Signing (needed to reach media sources): `GOOBLINK_SIGN_ID=<identity> scripts/sign-macos.sh [app] [identifier]`, or `--tool <binary> <identifier>`. `tools/mediaprobe` checks the consumer against the sources that run; `tools/blescan` checks that Bluetooth powers on and hears devices (it never connects).

## Quirks

- The media sources' list of consumers names `dev.gooblink.mac`. GoobKit's Go check also accepts identifiers below it (`dev.gooblink.mac.next` reached GoobMusic), but GoobBar's Swift check accepts only exact ones, so GoobTestSource needs `dev.gooblink.mac` itself. See `docs/feedback.md`.
- On Windows and Linux the connected phone's signal can't be read through tinygo bluetooth, so locking by signal strength is macOS only; locking when the link drops works everywhere.

## Ideas

- A "Copy" button on the panel for the newest login code, not only on its banner.
- Drag a file onto the menu bar icon to send it.
- Show which route a file took (Wi-Fi, Bluetooth) in its notice.
- `--status` as JSON for scripts, as the legacy app had (needs an answer channel to the second launch).
- Read the phone's signal on Windows through WinRT's `BluetoothLEDevice` directly, outside tinygo bluetooth.
