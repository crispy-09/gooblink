# AGENTS.md

Briefing for coding agents (and people) working in this repository. Read `README.md` first: it says what exists, what was tested and how far.

## What this is

GoobLink links an Android phone and a computer over Bluetooth LE: notifications with reply and buttons, music both ways with hand-over, clipboard, files, the phone's battery, ringing it, and locking the computer when the phone leaves.

- The desktop app is one Go + [Wails v3](https://v3.wails.io) codebase (Svelte frontend) for macOS, Windows and Linux. macOS is where it is built and tested; Windows and Linux are built, not run.
- The phone app (Kotlin, Jetpack Compose) is in `android/`, with its own `android/README.md`.
- The look comes from **GoobKit**, the suite's design system, a separate repository that must be checked out next to this one as `../GoobKit` (exactly that name: `go.mod` and `frontend/package.json` point there). Don't edit GoobKit from here; a change the look needs belongs in GoobKit.
- The wire format is an older protocol that this repo keeps compatible with; what is added on top is in `PROTOCOL.md`.

## Layout

| Path | What |
| --- | --- |
| `main.go`, `service.go`, `wire.go`, `tray.go`, `settings.go`, `control.go`, `bar.go` | The app: window, menu bar / tray, bindings, settings file, command line |
| `frontend/` | The page (Svelte 5 on `@goobkit/ui`); `npm test` runs its own tests |
| `internal/proto` | Frames, pairing maths, encrypted sessions |
| `internal/link` | The computer's side of the link (states, pairing, session, silence rules) |
| `internal/core` | The features on top of the link |
| `internal/phonesim` | A simulated phone over a loopback radio: what every test runs against |
| `internal/ble` | Bluetooth LE central (CoreBluetooth shim on macOS, tinygo bluetooth elsewhere) |
| `internal/files`, `internal/slim` | File transfers; making PNGs smaller before they cross |
| `internal/media` | GoobLink as a consumer of media sources (GoobKit's contract) |
| `internal/control` | The private control channel used by the command line and the GoobBar plugin (`docs/control.md`) |
| `internal/barplugin`, `cmd/gooblinkbar` | GoobLink's plugin for GoobBar (Touch Bar, macOS) |
| `internal/mirror` | The phone's screen through scrcpy |
| `internal/platform` | What differs per system |
| `internal/heur` | Login codes, links, duplicate detection |
| `tools/` | `blescan` (Bluetooth powers on and hears devices; never connects), `mediaprobe` |
| `build/` | Wails build configuration, icons, Info.plist, Linux desktop file |
| `scripts/` | `install.sh`, `update.sh`, `sign-macos.sh`, `bar-plugin-macos.sh` |
| `docs/` | `control.md` (control channel), `feedback.md` (open questions), `migration.md` |
| `android/` | The phone app and `android/goobkit` (GoobKit's tokens and palette in Compose) |

## Build and test

Needs Go (the version in `go.mod`), Node.js 20+ with npm, the Wails CLI at the version in `go.mod` (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`), and GoobKit in `../GoobKit`.

```sh
cd frontend && npm ci && cd ..
go test -race -tags goobdev ./...      # everything, against the simulated phone (about 2 minutes)
cd frontend && npm test && cd ..       # the page's own tests
wails3 build EXTRA_TAGS=goobdev        # a development build (bin/GoobLink)
```

Run a development build against the simulated phone, with everything kept in a scratch folder:

```sh
GOOBLINK_SIM=1 GOOBLINK_KEYCHAIN=memory GOOBLINK_SETTINGS_DIR=/tmp/goob-scratch GOOB_CONFIG_DIR=/tmp/goob-scratch \
  GOOBLINK_RUN_DIR=/tmp/goob-scratch/run bin/GoobLink
```

Phone app: `cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug` (Android SDK in `android/local.properties`, JDK 25). `ScreenshotTest` draws every screen under Robolectric.

## Testing rules

- **Test against the simulator only.** `internal/phonesim` stands in for the phone in every test. Add to it when a feature needs the phone to do something new, so the feature is testable without one.
- **Never reach a real phone from a test or a script**: no `adb`, no real `scrcpy` (the `internal/mirror` tests use stub programs), no installing the phone app. `--dial` stays behind its switch; the simulator only records a dial.
- **Don't run a production build casually.** It creates a Bluetooth central, uses the system keychain and notifications, and asks for permissions. Use a `goobdev` build with `GOOBLINK_SIM=1` and the scratch folders above.
- Locking the screen and joining the phone's Wi-Fi (the direct link) are written but must not be run casually: they lock the screen and take the computer off its network.
- System tests on macOS are opt-in: `GOOBLINK_TEST_SYSTEM=1 go test -run Darwin ./internal/platform` (reads the clipboard, writes and deletes one keychain item under `dev.goob.link.test`).
- The GoobBar plugin is tried in a preview copy of GoobBar (`GOOBBAR_HOME`, `GOOBBAR_PREVIEW=1`; README, "Building from source"). Another GoobBar may be running for real: stop or signal only your copy, by PID.

## Rules

- **Every feature gets its own switch**, in the settings pane it belongs to. Nothing that wouldn't be in a shipped app (debug text, test hooks) stays in the UI.
- **UI on GoobKit, tokens only.** Use `@goobkit/ui` components and its tokens (CSS variables) for colours, type, spacing and radii; no hard-coded colours or sizes, no separate per-platform look. The phone app uses `android/goobkit` the same way.
- **Protocol additions** are small new messages (or fields) that an older app ignores, so old and new apps keep working together. Each is written up in `PROTOCOL.md` (messages, when they're sent, what an older app does), built in both halves here (desktop and `android/`), added to the simulator, and tested both ways. Never change the meaning of an existing message.
- **The app's ids are `dev.goob.link`** (bundle id, single-instance key, keychain service, settings folder; the phone app is `dev.gooblink`). Don't change them.
- **Edit documents in place.** The README says how things are now: no "update:" or "later changes" paragraphs. Quirks and limits get written down where they belong.
- **Report honestly.** Say what was tested and how (simulator, stubs, a real device); don't call something working that has only compiled. The README's "Tested" column follows the same rule.
- **No personal data in the repo**: no names, addresses, tokens, network names, message or notification content, song lists, device serials. Logs record steps and message types, never contents.
- Don't commit build output, `android/local.properties`, `android/keystore.properties`, keystores or anything else `.gitignore` lists.
