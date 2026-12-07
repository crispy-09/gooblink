# GoobLink for Android

The phone's half of GoobLink: a Bluetooth LE peripheral that sends the phone's notifications, music, clipboard, files and state to the computer and does what the computer asks. Kotlin and Jetpack Compose, Android 14 (API 34) and later.

It came from the legacy app's phone half (at its commit `abe827e`; the first commit here is that copy unchanged). The protocol, the link and every feature are the legacy app's, plus two additions: the computer's colours (`theme`) and the rest of a hand-over's queue (`mqueue`), both in `../PROTOCOL.md`, which an older computer simply never sends. What changed is the look: the screens are drawn with GoobKit's tokens and laid out like the desktop GoobLink, in its framed look (the screen as the frame, sections as outlined cards, pill buttons). `docs/design.md` has the token mapping, the screen map and what differs from the desktop.

## Layout

| Part | What |
| --- | --- |
| `app/` | The app (`dev.gooblink`): `Bridge.kt` (pairing, session, messages), `BleLink.kt`, `Proto.kt`, `NotifListener.kt`, `Media.kt`, `Continuity.kt`, `Services.kt`, `Glyph.kt` as in the legacy app; `Share.kt` (the share-sheet targets, their checks and confirmation); `MainActivity.kt` (permissions, actions, which screen) and `Screens.kt` (the screens). |
| `goobkit/` | GoobKit for Compose (`dev.goob.kit`): `GoobTokens.kt` (GoobKit's `android/GoobTokens.kt`, with `cardBorder` and `GoobRadii.card` added), `Hct.kt` and `Palette.kt` (`paletteFromSeed` ported), `SuiteTheme.kt` (light/dark, where the colour comes from, and a colour shared by the computer), `Components.kt` (the pane on the frame, cards, groups, rows, switch, pill buttons, quick-action tiles, notices, segmented control, dialog, menu), `Icons.kt` (Lucide). Licences of the ported code in `goobkit/licenses/`. |
| `app/libs/glyph-matrix-sdk-2.0.aar` | Nothing's Glyph Matrix SDK, for file progress on the back of Nothing phones (as in the legacy app). |

## Building

Needs the Android SDK (its folder written to `local.properties` as `sdk.dir=…`, not committed) and JDK 25 (pinned in `gradle.properties`).

- `./gradlew assembleRelease` makes `app/build/outputs/apk/release/app-release.apk`, the build for daily use (not debuggable; how it is signed is below). `./gradlew assembleDebug` the debug build.
- `./gradlew testDebugUnitTest` runs the protocol vectors (`ProtoTest`), the queue choice (`QueuePickTest`), the palette against GoobKit's JavaScript (`PaletteTest`, 600+ seeds, all equal) `SharedColourTest` (the computer's colour parsed, and winning over the phone's choice only while matching), `ThemeSyncTest` (Robolectric: the `theme` message kept on disk, cleared by an empty seed and by forgetting the computer), `ShareTest` (Robolectric: the share targets' checks and limits, and that nothing is sent before Send while the switch is on) and `ScreenshotTest`, which draws every screen light and dark under Robolectric into `app/build/screenshots/` (`home-computer-colour-*` and `appearance-computer-colour-*` with a colour from the computer; `dialog-forget-*` the Forget dialog; `dialog-share-*` the share confirmation for text, a link and files; `*-large-font-*` a 320 dp wide phone at 200 % font size). Robolectric's drawing is close to a phone's but not the same (fonts, the dialog's window): the pictures have not been compared with the app on a phone.
- `./gradlew lintDebug`: one error remains, carried over from the legacy app (`QUERY_ALL_PACKAGES`, which the computer's app list needs).

## Signing, and installing over the legacy app

**Without a key of your own the release build is signed with the debug key** of the machine that built it (`~/.android/debug.keystore`, which Android's tools make for every developer and which is not secret). Such a build is for your own phone only: don't publish or hand it on, since anyone can make a debug key and Android can't tell your build from someone else's.

To sign with your own key, give the build an existing keystore, either in `android/keystore.properties` (ignored by git; `storeFile` is relative to `android/`):

```
storeFile=release.jks
storePassword=…
keyAlias=…
keyPassword=…
```

or in the environment: `GOOBLINK_KEYSTORE`, `GOOBLINK_KEYSTORE_PASSWORD`, `GOOBLINK_KEY_ALIAS`, `GOOBLINK_KEY_PASSWORD`. All four or none: a partial set stops the build. Keep the keystore out of the repository (`*.jks` and `*.keystore` are ignored).

The application id is the legacy one, `dev.gooblink`, and the legacy phone app was signed the same way: with its builder's debug key. A release build made with that same debug key installs over the legacy app as an update (`adb install -r app/build/outputs/apk/release/app-release.apk`) and keeps the pairing key, the permissions and the settings. Built with another key (another machine's debug key, or a release key), Android refuses the update; uninstalling instead loses the pairing and every permission.

The link drops for a few seconds while the app is replaced, and the computer may need up to a minute and a half to settle.

## Quirks

- **The computer's colour** arrives as the `theme` message (seed and tint) when the link becomes ready and whenever it changes; the app keeps the last one, so it is there before the link is up, and redraws at once (Compose state, no restart). Appearance › *Match the computer's colours* (on by default) uses it instead of the phone's own choice; light or dark stays the phone's. Off, before any colour has come, or when the computer has none to share ("Each app's own" there, or its switch off), the phone's own choice applies. Forgetting the computer forgets its colour.
- **The queue sent to the computer** (`upcoming()` in `Media.kt`) is what the player shows other apps after the playing song, unless the last hand-over to the phone gave the player a longer list that agrees with it: Symfonium shows only the song and the 24 after it, and only as of its last song change, so the songs this app added to it are remembered (the song and what followed, up to 100) and sent instead while the song playing is one of them. `QueuePickTest` covers the choice. Logcat (tag `GoobLink`) gets the counts at each step (songs received, added to Symfonium, shown by it, sent), never titles.
- The phone's own colour "from the wallpaper" is Android's (`system_accent1_500`, what Material You made of the wallpaper or of the colour picked in Wallpaper & style), used as the seed.
- **Sharing to the computer** ("Send to Computer", "Open on Computer", "Send File to Computer" in the share sheet): these targets have to be open to other apps for the share sheet to offer them, so any app on the phone could start them directly. So, while Files › *Ask before sending to the computer* is on (the default), the app first shows what would go (the text's first lines, the link, or the file names and how many) with *Send* and *Cancel*; other apps' overlays are hidden and touches through them ignored while it asks. Whatever the switch, a share is refused when it names a `file:` path, one of GoobLink's own providers, or a file that resolves inside GoobLink's private folder (the open file's real path, read from `/proc`), when text is longer than 32,000 characters (what the computer takes), a link longer than 8,192, or more than 20 files at once. The clipboard tile, the app's own button and the clipboard service go through a stop-over that other apps can't open, so they don't ask.
- Notifications, toasts and share-sheet texts written by the legacy code still say "Mac" in places (`Continuity.kt`, `Services.kt`, `Media.kt`); the screens, the share-sheet labels and the share confirmation say "computer".
