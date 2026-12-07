# Contributing

GoobLink is one person's hobby project, published as it is. Issues and pull requests are welcome, but there is no promise of review time, of a reply, or that a change will be taken. For a larger change, open an issue first to ask whether it fits.

## Building and testing

You need Go (the version in `go.mod`), Node.js 20+ with npm, the Wails CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`), and [GoobKit](https://github.com/crispy-09/goobkit) cloned next to this folder as `../GoobKit`.

```sh
cd frontend && npm ci && cd ..
go test -race -tags goobdev ./...     # against the simulated phone; about 2 minutes
cd frontend && npm test && cd ..
wails3 build EXTRA_TAGS=goobdev       # a development build you can run against the simulator (README)
```

The phone app: `cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug` (Android SDK, JDK 25).

## What a change should follow

The full list is in `AGENTS.md`. The ones that matter most:

- **Tests run against the simulated phone** (`internal/phonesim`), never a real phone. If a feature needs the phone to do something new, teach the simulator and test it there. No test may call `adb`, the real `scrcpy`, or place a call.
- **Every feature has its own switch** in the settings pane it belongs to.
- **The UI is built on GoobKit**: its components and tokens, no hard-coded colours or sizes, one look on every system.
- **Protocol additions** must be ignored safely by an older app, written up in `PROTOCOL.md`, and built and tested in both the desktop app and `android/`.
- **Documents are edited in place** so the README always says how things are now, including what was and wasn't tested. Don't call something working that has only compiled.
- No personal data in commits (names, addresses, tokens, network names, message contents).

By contributing you agree that your contribution is licensed under the MIT licence in `LICENSE`.
