# GoobLink

Links an Android phone and a computer over Bluetooth LE: the phone's notifications (reply, buttons, dismiss), music both ways with hand-over, clipboard both ways, files and pictures both ways, the phone's battery and signal, ringing it, its Do Not Disturb, and locking the computer when the phone leaves.

This folder is the **new GoobLink**: one Go codebase for macOS, Windows and Linux, drawn with [Wails](https://v3.wails.io) and GoobKit, that speaks **the legacy protocol** (plus the small additions in `PROTOCOL.md`, which an older phone app ignores), and, in `android/`, the phone app, copied from the legacy repo and redrawn on GoobKit's look with the same protocol and behaviour, plus one addition: it takes the computer's colours (`android/README.md`). The phone still runs the legacy build from `the legacy GoobLink checkout/android`, and the legacy Mac app (`the legacy GoobLink checkout/mac`, Swift) is what the user runs every day; nothing here has replaced either yet.

**Status (second milestone):** the core, the features, the app, screen mirroring, the command line and GoobLink's GoobBar plugin are written and tested against a **simulated phone** on macOS (the plugin also in a preview copy of GoobBar). **It has not been connected to the real phone**: that was off limits while the legacy app holds the link (see "Not yet tried"). Windows and Linux are **built, not run**.

## What is here

| Part | What it does | Tested |
| --- | --- | --- |
| `internal/proto` | Frames, pairing maths (P-256, HKDF, the six-digit code), AES-GCM sessions with counter nonces, message helpers. | The legacy apps' test vectors (all match), pairing, replay, every-bit tampering, reordering, wrong keys, short and oversized input, frames cut at every byte. |
| `internal/link` | The computer's side of the link: states, pairing with code confirmation, hello and session keys, the ping and silence rules, proving a connection, renewing a stuck radio, services changing, data channels. A port of `Link.swift`. | Against the simulated phone: 17 tests, including replay and tampering from both sides, wrong key ending in "pair again", a phone that goes silent, a radio that never connects, MTU 23. |
| `internal/phonesim` | A simulated phone that behaves like the Android app (`BleLink.kt`, `Bridge.kt`, `NotifListener.kt`, the file transfers), over a loopback radio. It never dials, whatever it is sent. | Used by every test above and below. |
| `internal/ble` | Bluetooth LE central. macOS: a small CoreBluetooth shim (cgo). Windows and Linux: [tinygo bluetooth](https://github.com/tinygo-org/bluetooth) (WinRT, BlueZ). | macOS: powers on and scans (`tools/blescan`: 20 devices heard in 8 s); **never connected to anything**. Windows, Linux: **built, not run**. |
| `internal/files` | Files both ways: the computer listens, the phone connects over Wi-Fi or a Bluetooth data channel (L2CAP), pieces sealed with a key of their own; route choice (best way, Wi-Fi only, Bluetooth only, pictures by Bluetooth); no overwriting ("photo 2.jpg"); names made safe. | Both ways over Wi-Fi (loopback) and the simulated data channel; wrong key, unknown id, cut-off file, unsafe names. |
| `internal/heur` | Login codes, web addresses, "the same notification", "the same song". A port of `Heuristics.swift`. | The legacy test cases. |
| `internal/core` | The features on top of the link: notifications (list, banners, dismiss, reply with drafts kept while the phone is away, buttons, open on the phone, codes, duplicates, calls, ongoing ones with progress), clipboard both ways, status and low battery, ring, Do Not Disturb, quiet while at the computer, locking (link down, weak signal, from the phone, the phone with the computer), music both ways, hand-over and "carry on here" with what the phone left, files (PNGs made smaller first), the direct link and the hotspot button, the phone's screen in a window, a photo for another app, dialling for another app (off), "Send to Phone", shortcuts. A port of `Bridge.swift` and its helpers. | About 45 tests against the simulated phone. |
| `internal/slim` | PNGs made smaller before they cross: lossless repack, or a JPEG unless the picture has transparency. | Pixels unchanged when lossless; JPEG when opaque, PNG when transparent; off. |
| `internal/mirror` | The phone's screen, camera or one app in a window through scrcpy: finding scrcpy and adb, the command line (sharpness or smoothness without a cable), adb's devices, connect and disconnect, the scrcpy processes and why one ended. The route (cable, Wireless debugging, the phone's own network) is in `internal/core/mirror.go`. macOS; Windows and Linux planned in `tools_other.go`. | With stub `scrcpy` and `adb` programs only (never the real ones, never the phone); the route with a fake in the core tests. |
| `internal/control` | The private control channel: a Unix socket in a 0700 folder, every connection checked as the media contract does (same user; on macOS the peer's code signed as a GoobLink id by this team). Used by the command line and the GoobBar plugin. `docs/control.md`. | Requests, events, refusals, limits; `--status` against a running server. |
| `internal/barplugin`, `cmd/gooblinkbar` | GoobLink's GoobBar plugin (`dev.goob.link.bar`): banners by takeover (icon, title and text as the privacy settings allow, tap to open on the phone, Clear, the app's buttons, quick reply through GoobBar's `ask`), a login code with a copy button, calls at high priority with the phone's buttons, files crossing as toasts, the offer to carry on the phone's music. Checks GoobBar as exactly `dev.goob.bar` and GoobLink as exactly `dev.goob.link`. | Against a fake host and feed (12 tests); and live in a preview copy of GoobBar (`GOOBBAR_HOME`, `GOOBBAR_PREVIEW=1`) fed by the simulator: banner, quick reply sent, code copied after waiting out GoobBar's pause, call at high priority (screenshots, not committed). |
| `internal/media` | GoobLink as a consumer of media sources (GoobKit's contract): finds the running sources, follows what they play and their queue, commands, artwork, hand-over with `playItems`, the phone offered to sources that show other devices (`devices`) and their `move`. | GoobKit's server in-process; and signed, with real programs: **GoobBar's GoobTestSource** (state, queue, artwork, a hand-over it answered "none of these songs") and **GoobMusic** (connected and read its state). |
| `internal/platform` | What differs per system (see below). | macOS: clipboard change count, idle time, front app, battery, keychain write/read/delete under a test service, Accessibility check, Wi-Fi address. Lock screen and the Wi-Fi join **not run** (they lock the screen and take the computer off its Wi-Fi). |
| `main.go`, `tray.go`, `service.go`, `wire.go`, `frontend/` | The app: menu bar panel and window on GoobKit, the suite theme, bindings for the frontend. From GoobKit's template. | Run against the simulated phone; every pane and the panel screenshotted. |
| `android/` | The phone app (`dev.gooblink`, Kotlin and Compose): the legacy app's protocol and features, plus the computer's colours (`theme`, `PROTOCOL.md`), its screens rebuilt on `android/goobkit` (GoobKit's tokens and `paletteFromSeed` in Kotlin) in the desktop's order: the computer, then General … Appearance. Same application id and signing as the legacy build, so it installs over it and keeps the pairing. `android/docs/design.md`. | Built; unit tests (protocol vectors, the palette against GoobKit's JavaScript: all equal, the computer's colour kept, cleared and winning over the phone's own choice), lint; every screen drawn light and dark under Robolectric. **Not run on a phone or emulator** (no emulator on this Mac; the user's phone must not be touched). |

### The app

- **Menu bar panel** (macOS; the tray opens the window elsewhere), in GoobKit's panel look (the frame's colour with the card's thin outline along its corners; the music card and the notifications are small outlined cards on it): the phone's name, connection and battery (a passing message such as "Switching music" takes that line's place, so nothing below moves); a row of outlined, one-colour buttons with tooltips (accent when on) (ring, Do Not Disturb, lock the phone, send files, screenshot of the phone, its screen and camera, its hotspot), each hidden or shown by its own switch; one music card for the device that plays (the phone's when both or neither do; the window's Phone pane shows both), with a hand-over button whose icon and tooltip say where the music goes (a computer with an arrow, "Play on this computer", on the phone's card; a phone, "Play on the phone", on the computer's; both when both devices play); the notifications with dismiss, reply and open-on-phone.
- **Window:** GoobKit's framed window (the sidebar of panes on the frame, the chosen pane in a rounded card with a thin outline). *Phone* (the same, larger, with labelled pill buttons, the music card and the notifications in boxes like the settings groups, at most 760 points wide; files dropped on it go to the phone) and the settings panes General, Notifications, Media, Clipboard, Focus, Continuity, Files, Screen (macOS), Pairing, Appearance. Every feature has its own switch; numbers sit next to their stepper arrows (lock delay, signal level, low-battery level).
- **Ids:** bundle id, single-instance key and keychain service `dev.goob.link`; settings in `<config folder>/dev.goob.link/settings.json`. None of them is the legacy app's, so the two can't meet.
- `GoobLink --move here|phone` hands the music over from a script.
- **Hand-over from a player's own window:** to every media source that lists the contract's `devices` capability (GoobMusic), GoobLink offers the linked phone (`devices`: its name, reachable while the link is up, playing while its player plays; nothing while Settings › Media › moving music is off), and carries out the source's `move` as if its own button had been pressed: to the phone what that source plays (that source is paused once the phone plays), or the phone's music into that source.
- **On the Touch Bar:** `scripts/bar-plugin-macos.sh --install` builds the plugin as `bin/GoobLink.goobplugin` (signed as `dev.goob.link.bar`) and copies it into GoobBar's Plugins folder; GoobBar starts it from its next start on. Seen on the user's Touch Bar: a notification from the real phone as a banner with ✕ and Clear. GoobLink's app doesn't install it by itself yet.
- **From a script** (reaches the running app over the control channel; exit 0 done, 1 not done, 2 a mistake in the command, 3 not running): `GoobLink --status [--json]`, `--login [on|off]`, `--ring`, `--phone-dnd on|off`, `--settings <pane>`, `--photo` (a photo from the phone's camera; prints the JPEG's path), `--dial <number>` (only with *Let other apps start a call* on, General; off by default) and `notify <title> [text]` (proposed, below).
- **Send to Phone** (macOS): in the Services menu and on right-click › Services; files go to the phone, a link opens there, other text lands on its clipboard (its switch in Files). Windows (a SendTo shortcut, or a share target when packaged) and Linux (a desktop file and file-manager actions) are planned in `internal/platform/other.go`.
- **While the older app runs** the new one keeps off the phone ("held") and says so; see `docs/migration.md`.

Design changes from the legacy panes, and why:

- *Mirroring* is the *Screen* pane (macOS). *Integrations* is gone: those were LyricsBar and Goob Message, both retired from the ecosystem; GoobLink's GoobBar plugin replaces the Touch Bar part (its switch in General, what it shows in GoobBar's settings).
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

### The computer's colours on the phone

The phone app draws itself in the suite's colour: the computer sends the theme's seed and tint (`theme`, `PROTOCOL.md`) when the link becomes ready and whenever they change, and the phone derives its palette with the same `paletteFromSeed` (light or dark stays the phone's own). The switch here is Settings › Appearance › *Phone app uses these colours* (on by default), below GoobKit's Appearance settings; the phone has its own, *Match the computer's colours*. With "Each app's own" the phone keeps its own colour. Tested against the simulated phone (`internal/core/theme_test.go`) and, on the phone's side, in unit and Robolectric tests; never between real devices.

### Proposed: the computer's notifications on the phone

Designed, with the computer's half built behind a switch that is off (Settings › Notifications › *To the phone*): `GoobLink notify <title> [text]` sends a `mnotif` message, which today's phone app ignores. The design, including how a notification is never shown twice, is in `PROTOCOL.md` ("Proposed"); it needs the phone app's half before it does anything.

### Not built yet

Mirroring, Send to Phone and the media/Bluetooth layers on Windows and Linux; GoobLink starting its GoobBar plugin itself (today GoobBar or a person starts it; see `docs/feedback.md`); Spotify routes (the Spotify source's job); carrying on with a phone queue song by song on the phone side (the phone app does that itself).

### Not yet tried

- **The real phone** (the user's, with the legacy phone app): pairing, the session, a notification arriving, Do Not Disturb both states, what plays on both sides with covers and hand-over both ways were seen working. Not yet by hand: dismiss, reply, clipboard, files, ring, lock, screenshot.
- **Notifications on screen:** the app's banners need a bundled, signed app and the user's permission; tonight's runs used the simulator's quiet notifier.
- **scrcpy and adb for real:** only stubs ran; the real ones would reach the phone.
- **The Services menu entry** as the system lists it: the provider was called the way the menu calls it, but the entry needs the bundled app in an Applications folder.
- **The hotspot, the direct link and `--photo` with a real phone**, and `--dial` at all (the simulator only records it).
- **Windows and Linux:** cross-compiled (Windows: the whole app; Linux: everything but the window, which needs the GTK headers), never run.

## Building and testing

- Phone app: `cd android && ./gradlew assembleRelease testDebugUnitTest lintDebug` (Android SDK in `local.properties`, JDK 25); install with `adb install -r app/build/outputs/apk/release/app-release.apk` only when the user says so (`android/README.md`).
- Tests: `go test -race -tags goobdev ./...` (about 2 minutes; `goobdev` because GoobKit's media server refuses development checkers otherwise; needs the GoobKit folder next to this one).
- The GoobBar plugin in a preview copy of GoobBar (never the one on the Touch Bar): build GoobBar from a copy, run it with `GOOBBAR_HOME=<short path> GOOBBAR_PREVIEW=1`, then `GOOBBAR_SOCKET=<that>/plugins.sock GOOBLINK_RUN_DIR=<short 0700 folder> gooblinkbar` and the simulator with the same `GOOBLINK_RUN_DIR` and `GOOBLINK_SIM_DEMO=1` (a message, a login code and a call arrive later). Both programs must be signed (`scripts/sign-macos.sh --tool`, as `dev.goob.link.bar` and `dev.goob.link`). Socket paths must stay under 104 bytes. Drive it with GoobBar's debug hooks, signalling that copy's PID only.
- System test on macOS (reads, never changes, the clipboard; writes and deletes one keychain item under `dev.goob.link.test`): `GOOBLINK_TEST_SYSTEM=1 go test -run Darwin ./internal/platform`.
- App: `wails3 build` (production). A development build, `wails3 build EXTRA_TAGS=goobdev`, can run against the simulated phone: `GOOBLINK_SIM=1 GOOBLINK_KEYCHAIN=memory GOOBLINK_SETTINGS_DIR=<scratch> GOOB_CONFIG_DIR=<scratch> bin/GoobLink` (no Bluetooth, no system notifications, its own clipboard and screen; `GOOBLINK_PANE=<pane>` or `GOOBLINK_PANEL=1` opens at a pane or shows the panel, and `GOOBLINK_WINDOW=<width>x<height>` sizes the window, for screenshots; the simulator has its own single-instance key, `dev.goob.link.sim`, so it runs beside an installed GoobLink instead of handing over to it; give it its own `GOOBLINK_RUN_DIR` too, so its control channel stays apart from the installed app's). To build without touching `bin/`: `cd frontend && npm run build`, then `go build -tags goobdev -o <scratch>/GoobLink .`.
- Signing (needed to reach media sources): `GOOBLINK_SIGN_ID=<identity> scripts/sign-macos.sh [app] [identifier]`, or `--tool <binary> <identifier>`. `tools/mediaprobe` checks the consumer against the sources that run; `tools/blescan` checks that Bluetooth powers on and hears devices (it never connects).

## Quirks

- **How much of the phone's queue comes along.** Only what its player shows other apps. Symfonium shows the playing song and the 24 after it (and only with *Expose media session queue* on), and only as of its last song change: songs added since are missing. So from a Symfonium queue of its own, at most 24 songs come (fewer when it lists a song twice in a row, which the phone app leaves out); for a queue the phone app gave Symfonium in a hand-over, the phone app remembers what it gave and sends that (up to 100) as long as the song playing is one of them and what Symfonium shows agrees with it. Before, a hand-over back soon after one to the phone brought only the song.
- **The phone's queue names songs loosely.** A player's queue gives a title and one line under it; Symfonium's line is "Album • Artist", which GoobLink splits before asking the player here for the songs (unsplit, none of them was found and only the playing song moved).
- **Hand-over timing.** Moving music to this computer: the song is opened here paused (the player looks up only that song before opening it, the rest of the queue after), then, 400 ms after it opened (or the pause's way plus 100 ms, if longer), the phone is told to pause and this computer starts 150 ms before that message should arrive (its way takes half the round trip measured at the last hand-over, 120 ms the first time), at the position the phone will have reached: a short overlap, never a gap. On the user's phone the round trip measured 220 to 275 ms. Moving music to the phone: the song goes with the first 5 songs up next and the rest (up to 100 in all) follows in its own message (`mqueue`, `PROTOCOL.md`), because the link carries about 10 KB a second and 100 songs in one message held the song back by a second or more (measured on the user's phone: 1.7 s to playing with 100 songs in one message, 0.9 to 1.0 s split); a snapshot for the phone (below) isn't sent during a hand-over. This computer pauses when the phone reports that it plays, so the two overlap for as long as that report takes to arrive; closing that needs the phone's app to start at an agreed moment.
- The media sources' list of consumers names `dev.gooblink.mac`. GoobKit's Go check also accepts identifiers below it (`dev.gooblink.mac.next` reached GoobMusic), but GoobBar's Swift check accepts only exact ones, so GoobTestSource needs `dev.gooblink.mac` itself. See `docs/feedback.md`.
- On Windows and Linux the connected phone's signal can't be read through tinygo bluetooth, so locking by signal strength is macOS only; locking when the link drops works everywhere.

## Ideas

- A "Copy" button on the panel for the newest login code, not only on its banner.
- Drag a file onto the menu bar icon to send it.
- Show which route a file took (Wi-Fi, Bluetooth) in its notice.
- The panel as a place to open ten times a day: unread count on the icon, the last three notifications collapsed to one line each with a swipe to clear, "Send clipboard to phone" when the clipboard has a file or picture, the phone's screen one tap away when scrcpy is there.
- Transfer progress on the bar as a progress item in a short takeover for big files, instead of toasts.
- Read the phone's signal on Windows through WinRT's `BluetoothLEDevice` directly, outside tinygo bluetooth.
