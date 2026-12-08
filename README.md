# GoobLink

## In short

GoobLink links an Android phone and a computer over Bluetooth LE: the phone's notifications (with reply and buttons), music both ways with hand-over, clipboard both ways, files both ways, the phone's battery, ringing it, and locking the computer when the phone leaves. It is a Go and [Wails](https://v3.wails.io) desktop app for macOS, Windows and Linux, plus an Android app (Kotlin, Compose) in `android/`. It is one person's tool, published as it is; it is not a product and has no support.

**Trust model.** The computer and the phone trust each other through the pairing key (six digits compared on both screens); everything on the link is encrypted with it. On the computer, other programs reach the running app only through its control channel (`docs/control.md`), a socket only this user can open:

- **On macOS** any program run by the same user can invoke the signed app's own command line, so `--status`, `--ring`, `--phone-dnd`, `--photo`, `--move`, `--cancel-transfer`, `notify`, `--settings`, `--login` and, if its switch is on (General › *Let other apps start a call*, off by default), `--dial` are available to it. Notification content, replies, login codes and the rest of the Touch Bar feed are only served to the plugin whose code signature is checked (`dev.goob.link.bar`, same team).
- **On Linux and Windows** the channel can only check that the peer is the same user: **same-user processes are trusted on Linux/Windows; these commands are available to them** (`status`, `ring`, `phoneDND`, `photo` (a picture from the phone's camera, once the person takes it), `move`, `cancelTransfer`, `notify`, `settings`, `login`, and `dial` behind its switch). The Touch Bar feed doesn't exist there: subscribing to it and every `bar.*` request are refused.
- **On the phone**, other apps can share text, links and files to GoobLink; it asks before sending anything to the computer (*Ask before sending to the computer*, on by default) and never sends its own private files (`android/README.md`).

## Status

macOS is the system it was built on: every part is tested against a **simulated phone** (`internal/phonesim`), and with a real phone pairing, the session, notifications arriving, Do Not Disturb and music both ways were seen working; dismiss, reply, clipboard, files, ring, lock and screenshots were not yet tried by hand. Windows and Linux are **built, not run**: Bluetooth, clipboard, notifications and locking are written for them, mirroring and Send to Phone are not. The Android app is built and unit-tested, its screens drawn under Robolectric; this copy of it has **not been run on a phone or emulator**. Details are in "What is here" and "Not yet tried" below.

**Second milestone:** the core, the features, the app, screen mirroring, the command line and GoobLink's GoobBar plugin are written and tested against a **simulated phone** on macOS (the plugin also in a preview copy of GoobBar). With a real phone it has been tried only briefly, while the legacy app usually holds the link (see "Not yet tried"). Windows and Linux are **built, not run**.

There are **no binary releases** and **no updater**, in the app or anywhere else: GoobLink is installed and updated from source, with the scripts below. The builds aren't notarised (a downloaded copy would be stopped by macOS's Gatekeeper, and an ad hoc or someone else's signature couldn't do what a signature of your own team can, see below), and the Linux and Windows builds have never been run; building it yourself is the honest way to get it.

## Install

To install it with the other Goob apps in one go (it asks which apps you want, gets the build tools it needs, and cleans up after itself), run `curl -fsSL https://raw.githubusercontent.com/crispy-09/goobkit/master/scripts/setup.sh | sh`; the phone app is still installed separately.

**The short way: one command that builds and installs, and updates when you run it again.**

```sh
curl -fsSL https://raw.githubusercontent.com/crispy-09/gooblink/master/scripts/get.sh | sh
```

It keeps the source in `~/.local/share/goob/src` (GoobLink and GoobKit side by side), builds, and installs as `scripts/install.sh` does. Run again, it fetches what is new and rebuilds only if something changed; options go after `sh -s --` (for example `| sh -s -- --system`) and are remembered. From a checkout, `scripts/get.sh` does the same with that checkout. It still needs the build tools listed below, and tells you which are missing.

**The Touch Bar plugin (macOS, with GoobBar).** GoobLink's plugin for [GoobBar](https://github.com/crispy-09/goobbar) is in this repository (`cmd/gooblinkbar`), not in GoobBar's. It is built and put into GoobBar's Plugins folder automatically when you install with a signing identity: add `--sign-id "your identity"` (the same identity GoobBar was built with, since GoobBar only runs plugins signed by its own team, or with its own certificate), then quit and reopen GoobBar. An ad hoc build can't have the plugin. `--no-bar-plugin` leaves it out.

The same steps by hand: `scripts/install.sh` (macOS and Linux) checks what the build needs and says what is missing and how to get it, clones [GoobKit](https://github.com/crispy-09/goobkit) next to this folder as `../GoobKit` if it isn't there (it asks first; `--yes` doesn't ask), makes a production build and installs it for you, without `sudo`:

```sh
git clone https://github.com/crispy-09/gooblink.git GoobLink
cd GoobLink
scripts/install.sh            # --help for the options
```

It needs Go (the version in `go.mod`), Node.js 20 or newer with npm, the Wails v3 command line at the version in `go.mod` (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`), and the Xcode command line tools on macOS or the GTK 3 and WebKitGTK 4.1 development packages on Linux. GoobKit's folder must be named exactly `GoobKit`.

| | macOS | Linux |
| --- | --- | --- |
| Build | `wails3 package` | `wails3 build EXTRA_TAGS=gtk3` (GTK 3, WebKitGTK 4.1) |
| Installs | `~/Applications/GoobLink.app` (`--system`: `/Applications`) | `~/.local/opt/goob/GoobLink`, a launcher in `~/.local/share/applications/dev.goob.link.desktop`, the icon in `~/.local/share/icons/hicolor/512x512/apps/GoobLink.png` |
| Elsewhere | `--prefix DIR`: `DIR/GoobLink.app` | `--prefix DIR`: `DIR/GoobLink` (launcher and icon still in `~/.local/share`) |

It leaves a small `.gooblink-install` file beside the app (macOS) or in the prefix (Linux) saying what it installed, for `update.sh` and `--uninstall`. It refuses to replace GoobLink while it runs from there, and won't replace an app of the same name that isn't this one (the bundle id must be `dev.goob.link`). On first start, pair the phone: on the computer Settings › Pairing › *Pair a phone*, on the phone *Pair*, and check that the six digits match on both.

**Signing on macOS.** Without `GOOBLINK_SIGN_ID` the app is signed ad hoc (what `wails3 package` does). Such a build can't do everything, because several parts check a signature made with a certificate (a team's, or one of your own):

- the command line (`GoobLink --status`, `--ring`, …) can't reach the running app: its control channel only accepts programs signed the same way as the app (same team, or same certificate);
- it can't connect to media sources (GoobMusic and others; Settings › Media says so), and the GoobBar Touch Bar plugin can't be used: both check the signature;
- macOS may ask again for Bluetooth, notification or keychain access after each update, since every ad hoc build has a new signature.

Pairing and the link to the phone aren't known to need a team signature, but an ad hoc build has not been tried with a real phone. With an Apple Development identity of your own, `GOOBLINK_SIGN_ID="Apple Development: …" scripts/install.sh` signs it through `scripts/sign-macos.sh` instead. **No Apple developer account?** Make your own code-signing certificate in Keychain Access and sign every Goob app with that same one, as GoobBar's README explains ("No Apple developer account? Make your own signing certificate"); the apps then trust each other through that certificate, and the script says `trust mode: own certificate`. The command line then works with the app; media sources also check their own list of accepted apps and the GoobBar plugin needs GoobBar signed by the same team or with the same certificate (see "Quirks" and `docs/feedback.md`).

**Linux:** this path is untested. The app has been cross-compiled without its window, never built with it nor run (see "Status" and "Not yet tried"), and `install.sh`'s Linux half has not been run either. The script adds no system packages and needs no `sudo`; clipboard sync needs `wl-clipboard` (Wayland) or `xclip` (X11), and Bluetooth needs BlueZ running.

**Windows** has no script; this is untested (the Windows build has been cross-compiled, never run). With Go, Node.js and npm, the Wails CLI as above, Git, and the WebView2 runtime (part of Windows 11): clone `gooblink` and `goobkit` side by side as `GoobLink` and `GoobKit`, then in `GoobLink` run `cd frontend`, `npm ci`, `cd ..`, `wails3 build`, and copy `bin\GoobLink.exe` wherever you keep programs. To update, pull both and build again.

### Installing the phone app

**The easy way:** download the signed APK from the [releases page](https://github.com/crispy-09/gooblink/releases) onto the phone and open it (Android 14 or later; allow your browser or file manager to install apps when asked). Later releases are signed with the same key, so they install over it and keep the pairing.

To build it yourself instead: Android 14 or later. There is no store listing and no script that talks to a phone; build it and install it yourself (details in `android/README.md`). The phone app is built and unit-tested but **has not been run on a phone or emulator**.

1. Install the Android SDK and JDK 25, and write the SDK's folder to `android/local.properties` as `sdk.dir=…`.
2. `cd android && ./gradlew assembleRelease`. Without a key of your own the build is signed with your machine's debug key: fine for your own phone, not for handing on. To use your own key, give a keystore in `android/keystore.properties` or the `GOOBLINK_KEYSTORE…` variables, as `android/README.md` describes.
3. With USB debugging on: `adb install -r app/build/outputs/apk/release/app-release.apk`. Or copy the APK to the phone and open it there (allow installs from that app when asked).
4. Open GoobLink on the phone, give it the permissions it asks for (Bluetooth, notifications, notification access), and pair.

## Update

```sh
scripts/update.sh             # --prefix DIR or --system if you installed with them
```

It runs `git pull --ff-only` here and in `../GoobKit`, then `scripts/install.sh` with the options of the last install. It stops without changing anything when either checkout has uncommitted changes to tracked files or has diverged from its upstream, and when GoobLink is running from the install: quit it, run `update.sh`, then open GoobLink again (the script never stops it). When nothing new came and the install is already of these commits, it says "already up to date" and builds nothing; `--rebuild` builds and installs again anyway. The phone app is updated by building and installing it again.

## Uninstall

```sh
scripts/install.sh --uninstall        # with the same --prefix or --system as the install
```

It removes only what it installed: the app (or program, launcher and icon on Linux) and its `.gooblink-install` file. It never removes your settings or pairing, and says where they are: on macOS `~/Library/Application Support/dev.goob.link` (settings, control socket), `~/Library/Caches/dev.goob.link` and the login keychain item `dev.goob.link` (the pairing key); on Linux `~/.config/dev.goob.link`, `~/.cache/dev.goob.link` and the Secret Service item `dev.goob.link`. If you turned on *Start at login* (General), turn it off before uninstalling, or remove the login item afterwards. Uninstall the phone app on the phone.

## What it does

Links an Android phone and a computer over Bluetooth LE: the phone's notifications (reply, buttons, dismiss), music both ways with hand-over, clipboard both ways, files and pictures both ways, the phone's battery and signal, ringing it, its Do Not Disturb, and locking the computer when the phone leaves.

This folder is the **new GoobLink**: one Go codebase for macOS, Windows and Linux, drawn with [Wails](https://v3.wails.io) and GoobKit, that speaks **the legacy protocol** (plus the small additions in `PROTOCOL.md`, which an older phone app ignores), and, in `android/`, the phone app, copied from the legacy app and redrawn on GoobKit's look with the same protocol and behaviour, plus the additions in `PROTOCOL.md`: it takes the computer's colours, the rest of a hand-over's queue, and cancels transfers either way (`android/README.md`). It replaces the legacy GoobLink (a Swift Mac app and its phone app, not public), which is still the one in daily use; nothing here has replaced it yet.

## What is here

| Part | What it does | Tested |
| --- | --- | --- |
| `internal/proto` | Frames, pairing maths (P-256, HKDF, the six-digit code), AES-GCM sessions with counter nonces, message helpers. | The legacy apps' test vectors (all match), pairing, replay, every-bit tampering, reordering, wrong keys, short and oversized input, frames cut at every byte. |
| `internal/link` | The computer's side of the link: states, pairing with code confirmation, hello and session keys, the ping and silence rules, proving a connection, renewing a stuck radio, services changing, data channels. A port of `Link.swift`. | Against the simulated phone: 17 tests, including replay and tampering from both sides, wrong key ending in "pair again", a phone that goes silent, a radio that never connects, MTU 23. |
| `internal/phonesim` | A simulated phone that behaves like the Android app (`BleLink.kt`, `Bridge.kt`, `NotifListener.kt`, the file transfers with batches and cancelling), over a loopback radio; it can stall a transfer midway, hold offers, and act as an app from before `file_cancel`. It never dials, whatever it is sent. | Used by every test above and below. |
| `internal/ble` | Bluetooth LE central. macOS: a small CoreBluetooth shim (cgo). Windows and Linux: [tinygo bluetooth](https://github.com/tinygo-org/bluetooth) (WinRT, BlueZ). | macOS: powers on and scans (`tools/blescan`: 20 devices heard in 8 s); **never connected to anything**. Windows, Linux: **built, not run**. |
| `internal/files` | Files both ways: the computer listens, the phone connects over Wi-Fi or a Bluetooth data channel (L2CAP), pieces sealed with a key of their own; route choice (best way, Wi-Fi only, Bluetooth only, pictures by Bluetooth); no overwriting ("photo 2.jpg"); names made safe; limits on what the phone may send (16 GB a file, 32 GB on its way at once, 2 GB of the disk always left free), refused with a reason before anything crosses or stopped as it arrives. Files sent together as one batch (one progress, which file of how many, the bytes of them all, a time left from a smoothed speed); cancelling either way from either side (`file_cancel`, `PROTOCOL.md`); the words for a transfer (`words.go`), shared by `--status` and the Touch Bar. | Both ways over Wi-Fi (loopback) and the simulated data channel; wrong key, unknown id, cut-off file, unsafe names; a file over the limit as announced and as it arrives, too much at once, a full disk before and during a transfer; a cancel freeing the limits; the time left not jumping; the words. Cancelling in the core tests (below). |
| `internal/heur` | Login codes, web addresses, "the same notification", "the same song". A port of `Heuristics.swift`. | The legacy test cases. |
| `internal/core` | The features on top of the link: notifications (list, banners, dismiss, reply with drafts kept while the phone is away, buttons, open on the phone, codes, duplicates, calls, ongoing ones with progress), clipboard both ways, status and low battery, ring, Do Not Disturb, quiet while at the computer, locking (link down, weak signal, from the phone, the phone with the computer), music both ways, hand-over, "carry on here" with what the phone left playing and once after this computer wakes, files (PNGs made smaller first; several at once as one batch; cancelling), the direct link and the hotspot button, the phone's screen in a window, a photo for another app, dialling for another app (off), "Send to Phone", shortcuts. A port of `Bridge.swift` and its helpers. | About 55 tests against the simulated phone, among them cancelling (`cancel_test.go`): each direction cancelled from each side over Wi-Fi and Bluetooth, before anything crosses, a batch as a whole and a late file of it, twice, from both sides at once, just as it completes (both sides agree), the link dropping meanwhile, an older phone app that ignores `file_cancel`; each followed by a transfer each way to show the link is fine. |
| `internal/slim` | PNGs made smaller before they cross: lossless repack, or a JPEG unless the picture has transparency. | Pixels unchanged when lossless; JPEG when opaque, PNG when transparent; off. |
| `internal/mirror` | The phone's screen, camera or one app in a window through scrcpy: finding scrcpy and adb, the command line (sharpness or smoothness without a cable), adb's devices, connect and disconnect, the scrcpy processes and why one ended. The route (cable, Wireless debugging, the phone's own network) is in `internal/core/mirror.go`. macOS; Windows and Linux planned in `tools_other.go`. | With stub `scrcpy` and `adb` programs only (never the real ones, never the phone); the route with a fake in the core tests. |
| `internal/control` | The private control channel: a Unix socket in a 0700 folder, every connection checked as the media contract does (same user; on macOS the peer's code signed as a GoobLink id by this team, or with this build's own certificate). Used by the command line and, on macOS only, the GoobBar plugin (the feed doesn't exist elsewhere). `docs/control.md`. | Requests, events, refusals, limits; the bar feed refused without it; `--status` against a running server. |
| `internal/barplugin`, `cmd/gooblinkbar` | GoobLink's GoobBar plugin (`dev.goob.link.bar`): banners by takeover (icon, title and text as the privacy settings allow, tap to open on the phone, Clear, the app's buttons, quick reply through GoobBar's `ask`), a login code with a copy button, calls at high priority with the phone's buttons, files crossing as toasts in the window's words ("Sending map.zip (2 of 3) · 40% · about 25 s left", then "Sent 3 files to the phone" or "… cancelled"; no Cancel there, see Quirks), the offer to carry on the phone's music. Checks GoobBar as exactly `dev.goob.bar` and GoobLink as exactly `dev.goob.link`. | Against a fake host and feed (13 tests); and live in a preview copy of GoobBar (`GOOBBAR_HOME`, `GOOBBAR_PREVIEW=1`) fed by the simulator: banner, quick reply sent, code copied after waiting out GoobBar's pause, call at high priority (screenshots, not committed). |
| `internal/media` | GoobLink as a consumer of media sources (GoobKit's contract): finds the running sources, follows what they play and their queue, commands, artwork, hand-over with `playItems`, the phone offered to sources that show other devices (`devices`) and their `move`. | GoobKit's server in-process; and signed, with real programs: **GoobBar's GoobTestSource** (state, queue, artwork, a hand-over it answered "none of these songs") and **GoobMusic** (connected and read its state). |
| `internal/platform` | What differs per system (see below). | macOS: clipboard change count, idle time, front app, battery, keychain write/read/delete under a test service, Accessibility check, Wi-Fi address. Lock screen and the Wi-Fi join **not run** (they lock the screen and take the computer off its Wi-Fi). |
| `main.go`, `tray.go`, `service.go`, `wire.go`, `frontend/` | The app: menu bar panel and window on GoobKit, the suite theme, bindings for the frontend. On macOS the Dock icon has its switch (General › *Show in the Dock*, on by default): off, the app lives in the menu bar and is in the Dock only while its window is open; without the menu bar icon the Dock icon stays. On macOS the menu bar icon is a phone that fills with the phone's battery level (to the nearest ten, a bolt inside it while it charges, struck through while the phone is away; General › *Phone's battery in the icon*, on by default; images in `build/tray/battery/`, drawn by GoobKit's `tools/icons/make.py`). From GoobKit's template. | Run against the simulated phone; every pane and the panel screenshotted. |
| `android/` | The phone app (`dev.gooblink`, Kotlin and Compose): the legacy app's protocol and features, plus the computer's colours (`theme`, `PROTOCOL.md`), its screens rebuilt on `android/goobkit` (GoobKit's tokens and `paletteFromSeed` in Kotlin) in the desktop's order: the computer, then General … Appearance. Same application id and signing as the legacy build, so it installs over it and keeps the pairing. `android/docs/design.md`. | Built; unit tests (protocol vectors, the palette against GoobKit's JavaScript: all equal, the computer's colour kept, cleared and winning over the phone's own choice), lint; every screen drawn light and dark under Robolectric. **Not run on a phone or emulator** (no emulator was available, and the author's phone was not used for it). |

### The app

- **Menu bar panel** (macOS; the tray opens the window elsewhere), in GoobKit's panel look (the frame's colour with the card's thin outline along its corners; the music card and the notifications are small outlined cards on it): the phone's name, connection and battery (a passing message such as "Switching music" takes that line's place, so nothing below moves); a row of outlined, one-colour buttons with tooltips (accent when on) (ring, Do Not Disturb, lock the phone, send files, screenshot of the phone, its screen and camera, its hotspot), each hidden or shown by its own switch; one music card for the device that plays (the phone's when both or neither do; the window's Phone pane shows both), with a hand-over button whose icon and tooltip say where the music goes (a computer with an arrow, "Play on this computer", on the phone's card; a phone, "Play on the phone", on the computer's; both when both devices play); the notifications with dismiss, reply and open-on-phone.
- **Files crossing** show in the panel (its switch: Files › *Show progress in the menu bar panel*) and on the window's Phone pane as one row per transfer, several files sent together being one row: "Sending photo.jpg (2 of 5)", how much has crossed of how much ("120 MB of 1.4 GB", the Phone pane only: the panel's row is too narrow) and how long is left, the way a person reads it ("a few seconds left", "about 25 s left" to the nearest 5 s, "about 3 min left", "about 1 h 20 min left"; nothing until there is a speed to judge by, which is smoothed over about 3 s and lets the figure rise only for a real slowdown). The words are one formatter each in Go (`internal/files/words.go`), the page (`frontend/src/lib/transfer.js`) and the phone (`Words.kt`), with the same test cases. Each row has a Cancel button (an ✕ with a tooltip): it stops the whole batch at once, either way, deletes what had arrived of a file coming here, and tells the phone, which says "cancelled on the computer" (`PROTOCOL.md`, "Cancelling a transfer"); a cancel from the phone is said as "… cancelled on the phone", in the panel's status line and without a notification. `GoobLink --cancel-transfer [id]` does the same from a script.
- **Window:** GoobKit's framed window (the sidebar of panes on the frame, the chosen pane in a rounded card with a thin outline). *Phone* (the same, larger, with labelled pill buttons, the music card and the notifications in boxes like the settings groups, at most 760 points wide; files dropped on it go to the phone) and the settings panes General, Notifications, Media, Clipboard, Focus, Continuity, Files, Screen (macOS), Pairing, Appearance. Every feature has its own switch; numbers sit next to their stepper arrows (lock delay, signal level, low-battery level).
- **Ids:** bundle id, single-instance key and keychain service `dev.goob.link`; settings in `<config folder>/dev.goob.link/settings.json`. None of them is the legacy app's, so the two can't meet.
- `GoobLink --move here|phone` hands the music over from a script.
- **Hand-over from a player's own window:** to every media source that lists the contract's `devices` capability (GoobMusic), GoobLink offers the linked phone (`devices`: its name, reachable while the link is up, playing while its player plays; nothing while Settings › Media › moving music is off), and carries out the source's `move` as if its own button had been pressed: to the phone what that source plays (that source is paused once the phone plays), or the phone's music into that source.
- **"Carry on here?"** Two offers to bring the phone's music to this computer, each with its own switch in Settings › Media (both off while moving music is off), shown on the Touch Bar by GoobLink's plugin as the same banner (song · artist, *Play Here* / *Not Now*, 20 s; the plugin's own *Offer to Carry On the Phone's Music* setting turns both off there):
  - *What the phone was playing when it left* (`offerLeftBehind`): when the link drops and the last thing the phone said was that its player plays, the panel, the window and the Touch Bar offer for a day (while the phone stays away) to carry on here from where it would be by now. A song paused when the phone was last heard isn't offered, nor is one the phone said it stopped.
  - *The phone's music when this computer wakes* (`offerOnWake`, macOS for now: Windows and Linux don't report waking yet): within a minute of this computer waking from sleep, once the link is back, the screen is unlocked, the phone's player has a song (playing or paused) and nothing plays here, the Touch Bar offers once to move the music here; *Play Here* is the live hand-over (as the panel's button and `--move here`), and a song the phone had paused starts playing here. For the first 30 s after waking the left-behind offer is held back, so the bar isn't given that one and then this one as the link returns; if the left-behind banner is up when this offer comes, the plugin redraws it in place. Withdrawn when the phone's player has nothing, something plays here, the link drops, it is taken or turned down, or after 20 s; at most one per wake. Waking, not unlocking, starts it: the link is reset on every wake, so that is when the phone comes back and the music can be offered, and an unlock without sleep usually means the phone stayed linked and nothing has changed. It waits for the unlock so the banner isn't spent on the lock screen. No panel offer: the panel's move button is there while the phone plays.
- **On the Touch Bar:** `scripts/bar-plugin-macos.sh --install` builds the plugin as `bin/GoobLink.goobplugin` (signed as `dev.goob.link.bar`) and copies it into GoobBar's Plugins folder; GoobBar starts it from its next start on. Seen on a real Touch Bar: a notification from the real phone as a banner with ✕ and Clear. GoobLink's app doesn't install it by itself yet.
- **From a script** (reaches the running app over the control channel; exit 0 done, 1 not done, 2 a mistake in the command, 3 not running): `GoobLink --status [--json]`, `--login [on|off]`, `--ring`, `--phone-dnd on|off`, `--settings <pane>`, `--photo` (a photo from the phone's camera; prints the JPEG's path), `--dial <number>` (only with *Let other apps start a call* on, General; off by default), `--cancel-transfer [id]` (the files crossing, all of them or the one `--status --json` names) and `notify <title> [text]` (proposed, below).
- **Send to Phone** (macOS): in the Services menu and on right-click › Services; files go to the phone, a link opens there, other text lands on its clipboard (its switch in Files). Windows (a SendTo shortcut, or a share target when packaged) and Linux (a desktop file and file-manager actions) are planned in `internal/platform/other.go`.
- **While the older app runs** the new one keeps off the phone ("held") and says so; see `docs/migration.md`.

Design changes from the legacy panes, and why:

- *Mirroring* is the *Screen* pane (macOS). *Integrations* is gone: those were two companion apps of the legacy app, both retired; GoobLink's GoobBar plugin replaces the Touch Bar part (its switch in General, what it shows in GoobBar's settings).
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
| Direct link (joining the phone's network) | `networksetup` (**not run**; its password is visible to `ps`, see Quirks) | plan: `netsh wlan` | plan: NetworkManager |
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

- **The real phone** (with the legacy phone app): pairing, the session, a notification arriving, Do Not Disturb both states, what plays on both sides with covers and hand-over both ways were seen working. Not yet by hand: dismiss, reply, clipboard, files, ring, lock, screenshot.
- **Notifications on screen:** the app's banners need a bundled, signed app and the person's permission; the runs so far used the simulator's quiet notifier.
- **scrcpy and adb for real:** only stubs ran; the real ones would reach the phone.
- **The Services menu entry** as the system lists it: the provider was called the way the menu calls it, but the entry needs the bundled app in an Applications folder.
- **The hotspot, the direct link and `--photo` with a real phone**, and `--dial` at all (the simulator only records it).
- **Windows and Linux:** cross-compiled (Windows: the whole app; Linux: everything but the window, which needs the GTK headers), never run.

## Building from source (development)

For working on GoobLink itself. It needs **GoobKit** (the suite's design system: `@goobkit/ui` and the Go packages `goobkit/mediasource` and `goobkit/theme`) checked out as a sibling folder, `../GoobKit`; `go.mod` and `frontend/package.json` point there. Then, with Go (the version in `go.mod`), Node.js and npm, and the Wails v3 command line (`wails3`):

```sh
cd frontend && npm ci && cd ..
wails3 build                      # bindings, frontend and app: bin/GoobLink (bin/GoobLink.app on macOS)
go test -race -tags goobdev ./... # about 2 minutes
```

On Linux, build with `EXTRA_TAGS=gtk3` (with `goobdev` too: `EXTRA_TAGS=gtk3,goobdev`): that is the GTK 3 / WebKitGTK 4.1 stack `scripts/install.sh` uses and GoobKit's template was run on; Wails' default Linux stack is GTK 4 / WebKitGTK 6.0. Neither has been built here with GoobLink's window (cross-compiling leaves it out: it needs the GTK headers; see "Not yet tried").

To try it without a phone, build the development version (`wails3 build EXTRA_TAGS=goobdev`) and run it against the simulated phone: `GOOBLINK_SIM=1 GOOBLINK_KEYCHAIN=memory GOOBLINK_SETTINGS_DIR=<scratch> GOOB_CONFIG_DIR=<scratch> GOOBLINK_RUN_DIR=<scratch>/run bin/GoobLink` (no Bluetooth, nothing stored in the keychain, its own clipboard). A production build uses Bluetooth, the system's notifications and keychain, and on macOS needs signing (`GOOBLINK_SIGN_ID`, below) to take commands or reach media sources. The phone app: `cd android && ./gradlew assembleDebug` with the Android SDK and JDK 25; see `android/README.md` (a build without your own signing key is debug-signed and must not be distributed).

- Phone app: `cd android && ./gradlew assembleRelease testDebugUnitTest lintDebug` (Android SDK in `local.properties`, JDK 25); signing and installing are in `android/README.md`.
- The page's own tests (the transfer's words): `cd frontend && npm test` (Node's test runner, nothing to install).
- Tests: `go test -race -tags goobdev ./...` (about 2 minutes; `goobdev` because GoobKit's media server refuses development checkers otherwise; needs the GoobKit folder next to this one).
- The GoobBar plugin in a preview copy of GoobBar (never the one on the Touch Bar): build GoobBar from a copy, run it with `GOOBBAR_HOME=<short path> GOOBBAR_PREVIEW=1`, then `GOOBBAR_SOCKET=<that>/plugins.sock GOOBLINK_RUN_DIR=<short 0700 folder> gooblinkbar` and the simulator with the same `GOOBLINK_RUN_DIR` and `GOOBLINK_SIM_DEMO=1` (a message, a login code and a call arrive later). Both programs must be signed (`scripts/sign-macos.sh --tool`, as `dev.goob.link.bar` and `dev.goob.link`). Socket paths must stay under 104 bytes. Drive it with GoobBar's debug hooks, signalling that copy's PID only.
- System test on macOS (reads, never changes, the clipboard; writes and deletes one keychain item under `dev.goob.link.test`): `GOOBLINK_TEST_SYSTEM=1 go test -run Darwin ./internal/platform`.
- App: `wails3 build` (production). A development build, `wails3 build EXTRA_TAGS=goobdev`, can run against the simulated phone: `GOOBLINK_SIM=1 GOOBLINK_KEYCHAIN=memory GOOBLINK_SETTINGS_DIR=<scratch> GOOB_CONFIG_DIR=<scratch> bin/GoobLink` (no Bluetooth, no system notifications, its own clipboard and screen; `GOOBLINK_PANE=<pane>` or `GOOBLINK_PANEL=1` opens at a pane or shows the panel, and `GOOBLINK_WINDOW=<width>x<height>` sizes the window, for screenshots; the simulator has its own single-instance key, `dev.goob.link.sim`, so it runs beside an installed GoobLink instead of handing over to it; give it its own `GOOBLINK_RUN_DIR` too, so its control channel stays apart from the installed app's). To build without touching `bin/`: `cd frontend && npm run build`, then `go build -tags goobdev -o <scratch>/GoobLink .`.
- Signing (needed to reach media sources, and for a production build to take commands): your Apple Development identity in `GOOBLINK_SIGN_ID`, then `scripts/sign-macos.sh [app] [identifier]`, or `--tool <binary> <identifier>`. `tools/mediaprobe` checks the consumer against the sources that run; `tools/blescan` checks that Bluetooth powers on and hears devices (it never connects).

## Quirks

- **How much of the phone's queue comes along.** Only what its player shows other apps. Symfonium shows the playing song and the 24 after it (and only with *Expose media session queue* on), and only as of its last song change: songs added since are missing. So from a Symfonium queue of its own, at most 24 songs come (fewer when it lists a song twice in a row, which the phone app leaves out); for a queue the phone app gave Symfonium in a hand-over, the phone app remembers what it gave and sends that (up to 100) as long as the song playing is one of them and what Symfonium shows agrees with it. Before, a hand-over back soon after one to the phone brought only the song.
- **The phone's queue names songs loosely.** A player's queue gives a title and one line under it; Symfonium's line is "Album • Artist", which GoobLink splits before asking the player here for the songs (unsplit, none of them was found and only the playing song moved).
- **Hand-over timing.** Moving music to this computer: the song is opened here paused (the player looks up only that song before opening it, the rest of the queue after), then, 400 ms after it opened (or the pause's way plus 100 ms, if longer), the phone is told to pause and this computer starts 150 ms before that message should arrive (its way takes half the round trip measured at the last hand-over, 120 ms the first time), at the position the phone will have reached: a short overlap, never a gap. On the test phone the round trip measured 220 to 275 ms. Moving music to the phone: the song goes with the first 5 songs up next and the rest (up to 100 in all) follows in its own message (`mqueue`, `PROTOCOL.md`), because the link carries about 10 KB a second and 100 songs in one message held the song back by a second or more (measured on the test phone: 1.7 s to playing with 100 songs in one message, 0.9 to 1.0 s split); a snapshot for the phone (below) isn't sent during a hand-over. This computer pauses when the phone reports that it plays, so the two overlap for as long as that report takes to arrive; closing that needs the phone's app to start at an agreed moment.
- The media sources' list of consumers names `dev.gooblink.mac`. GoobKit's Go check also accepts identifiers below it (`dev.gooblink.mac.next` reached GoobMusic), but GoobBar's Swift check accepts only exact ones, so GoobTestSource needs `dev.gooblink.mac` itself. See `docs/feedback.md`.
- **The direct link's password is on a command line.** macOS joins the phone's network with `networksetup -setairportnetwork <device> <name> <password>`, so for the few seconds the join takes any program on this computer, of any user, can read the password with `ps`. It is a new random name and password for each direct link, and the network lasts only while files need it. CoreWLAN would join without a command line, but it finds the network by scanning, and a scan names networks only with Location access, which GoobLink doesn't ask for; so it stays `networksetup`.
- **Files from the phone have limits** (not settings): a file announced bigger than 16 GB, more than 32 GB on its way at once, or more than the disk can take while keeping 2 GB free is refused before it crosses (the phone says "wasn't sent" with the reason, this computer says why too); a file that grows past 16 GB or fills the disk while it arrives is stopped and nothing of it is kept.
- **Cancelling a transfer:** a file already whole on the receiving side when the cancel comes is kept, and both sides say it arrived; one whose last piece has left the sender but not yet arrived waits for the receiver's word, so the two sides always agree. If the link drops just as a transfer is cancelled, the data stops anyway and nothing half-written is kept, but the other side isn't told and calls it failed rather than cancelled; so does an older app on the other side, which ignores `file_cancel`. A Cancel on the Touch Bar isn't offered: the plugin shows files crossing as toasts, which take no touches in GoobBar, and a button would mean holding the bar (a takeover) for as long as a file takes.
- **"Pair again" can be forced by a stranger right after start.** The phone's error frames (not paired, wrong key) carry no proof of who sent them, so they count only from the phone of the last proven session; but until the first session after GoobLink starts proves itself, there is no such phone, and three such errors from any device advertising GoobLink's service end in "needs pairing again" (it stops trying until the phone is paired again; quitting and reopening GoobLink starts over). This stays because a phone that forgot this computer can't prove anything either (it has no key), and telling it apart is what the rule is for; `docs/feedback.md` has the options.
- On Windows and Linux the connected phone's signal can't be read through tinygo bluetooth, so locking by signal strength is macOS only; locking when the link drops works everywhere.

## Ideas

- A "Copy" button on the panel for the newest login code, not only on its banner.
- Drag a file onto the menu bar icon to send it.
- Show which route a file took (Wi-Fi, Bluetooth) in its notice.
- The panel as a place to open ten times a day: unread count on the icon, the last three notifications collapsed to one line each with a swipe to clear, "Send clipboard to phone" when the clipboard has a file or picture, the phone's screen one tap away when scrcpy is there.
- Transfer progress on the bar as a progress item in a short takeover for big files, instead of toasts.
- Read the phone's signal on Windows through WinRT's `BluetoothLEDevice` directly, outside tinygo bluetooth.

## Licence

MIT, see `LICENSE`. The direct dependencies and their licences are in `THIRD_PARTY.md`; how to report a security problem is in `SECURITY.md`, and how to contribute in `CONTRIBUTING.md` and `AGENTS.md`.
