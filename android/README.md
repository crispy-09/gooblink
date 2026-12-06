# GoobLink for Android

The phone's half of GoobLink: a Bluetooth LE peripheral that sends the phone's notifications, music, clipboard, files and state to the computer and does what the computer asks. Kotlin and Jetpack Compose, Android 14 (API 34) and later.

It came from the legacy app (`the legacy GoobLink checkout/android`, at commit `abe827e`; the first commit here is that copy unchanged). The protocol, the link and every feature are the legacy app's; what changed is the look: the screens are drawn with GoobKit's tokens and laid out like the desktop GoobLink. `docs/design.md` has the token mapping, the screen map and what differs from the desktop.

## Layout

| Part | What |
| --- | --- |
| `app/` | The app (`dev.gooblink`): `Bridge.kt` (pairing, session, messages), `BleLink.kt`, `Proto.kt`, `NotifListener.kt`, `Media.kt`, `Continuity.kt`, `Services.kt`, `Glyph.kt` as in the legacy app; `MainActivity.kt` (permissions, actions, which screen) and `Screens.kt` (the screens). |
| `goobkit/` | GoobKit for Compose (`dev.goob.kit`): `GoobTokens.kt` (GoobKit's `android/GoobTokens.kt`), `Hct.kt` and `Palette.kt` (`paletteFromSeed` ported), `SuiteTheme.kt` (light/dark and where the colour comes from), `Components.kt` (groups, rows, switch, buttons, notices), `Icons.kt` (Lucide). Licences of the ported code in `goobkit/licenses/`. |
| `app/libs/glyph-matrix-sdk-2.0.aar` | Nothing's Glyph Matrix SDK, for file progress on the back of Nothing phones (as in the legacy app). |

## Building

Needs the Android SDK (on this Mac `/opt/homebrew/share/android-commandlinetools`, written to `local.properties` as `sdk.dir=…`, not committed) and JDK 25 (pinned in `gradle.properties`).

- `./gradlew assembleRelease` makes `app/build/outputs/apk/release/app-release.apk`, the build for daily use (not debuggable). `./gradlew assembleDebug` the debug build.
- `./gradlew testDebugUnitTest` runs the protocol vectors (`ProtoTest`), the palette against GoobKit's JavaScript (`PaletteTest`, 600+ seeds, all equal) and `ScreenshotTest`, which draws every screen light and dark under Robolectric into `app/build/screenshots/`.
- `./gradlew lintDebug`: one error remains, carried over from the legacy app (`QUERY_ALL_PACKAGES`, which the computer's app list needs).

## Installing over the legacy app

The application id is the legacy one, `dev.gooblink`, and the release build is signed exactly as the legacy build is: with this Mac's debug key (`~/.android/debug.keystore`, `signingConfigs.debug`). So a build from here installs over the legacy app as an update (`adb install -r app/build/outputs/apk/release/app-release.apk`) and keeps the pairing key, the permissions and the settings. Built on another machine (another debug key), Android refuses the update; uninstalling instead loses the pairing and every permission.

The link drops for a few seconds while the app is replaced, and the computer may need up to a minute and a half to settle.

## Quirks

- The colour "from the wallpaper" is Android's own (`system_accent1_500`, what Material You made of the wallpaper or of the colour picked in Wallpaper & style), used as the seed. The computer's theme file isn't read: the phone and the computer match when their pictures do. A colour picked on the computer isn't sent (that would need the protocol).
- Notifications, toasts and share-sheet texts written by the legacy code still say "Mac" in places (`Continuity.kt`, `Services.kt`, `Media.kt`); the screens and the share-sheet labels say "computer".
