# Design: the phone app on GoobKit

## Tokens

`goobkit/` carries GoobKit's own Android tokens (`GoobTokens.kt`, copied from GoobKit's `android/` with two small changes noted at its top) and builds on them:

| GoobKit (desktop) | Compose |
| --- | --- |
| Colour tokens (`--bg`, `--surface`, `--raised`, `--separator`, `--fill`, `--text`, `--text-2`, `--text-3`, `--switch-off`, `--field`, notices, danger, success) | `GoobTheme.colors` (`GoobColors`), the same hex values light and dark; also mapped onto a Material 3 colour scheme so stock pieces (dialogs, menus) match |
| `paletteFromSeed` (accent, accent text and tinted neutrals, HCT) | `PaletteFromSeed.of(seed, tint)`: a Kotlin port of the Go port; `PaletteTest` checks all of GoobKit's JavaScript vectors give identical hex |
| `--accent-hover` / `--accent-active` (`color-mix` with black 90 % / 82 %) | `mixColor(accent, Black, 0.82f)` while pressed (no hover on a phone) |
| Info notice (accent 12 % over `--bg`), round button "on" (accent 18 % over `--fill`) | the same mixes in `Notice` and `RoundIconButton` |
| Type `--text-xs` … `--text-2xl` (px) | `GoobType.xs` … `xxl` (sp); row titles use `lg` (15 sp) |
| Spacing `--space-1` … `--space-8`, radii `--radius-*` | `GoobSpacing.s1` … `s8`, `GoobRadii.*` (px → dp) |
| Sizes: row 36, control 30, switch 34 × 20, icon 18 | `GoobTouch`: row 52, control 40, switch 44 × 26, icon 22 dp (scaled for fingers; 48 dp touch targets) |
| Durations | `GoobMotion` (switch and colour changes) |
| Lucide icons, one colour | `GoobIcons` (Lucide 1.88 paths, stroke 2): `--text-2` in rows, `--text` on round buttons, accent text only when on or chosen |

Where the colour comes from (Appearance pane): **Match the computer's colours** (on by default): the seed and tint the computer sends (`theme`, `../../PROTOCOL.md`), used while there is one, with the phone's own choices hidden; otherwise the phone's own choice: **Wallpaper** (default, as the suite's "from the desktop picture"): Android's Material You colour used as the seed; **One colour**: GoobKit's nine preset colours; **GoobLink's own**: teal, untinted, as the suite's `app` source. Light/dark: System, Light, Dark. "Tint backgrounds" as on the desktop.

## Screens

| Screen | Holds |
| --- | --- |
| Home (the computer) | Its name and state (connected, battery); notices for a missing permission, ringing, pairing; round quick actions (send clipboard, music to the computer, lock it); what the computer plays (cover, player chooser, transport, play on this phone); with the computer away, when it was last seen and "Play here"; the settings list |
| General | Bluetooth and running in the background (the link needs both) |
| Notifications | Notification access; showing notifications on the phone |
| Media | Show the computer's music on this phone |
| Clipboard | Send what I copy (its switch), the clipboard service it needs |
| Focus | Do Not Disturb's permission (the switches are on the computer) |
| Continuity | Lock the computer; Phone permission for calls from the computer; the clipboard service for asks that open without a tap |
| Files | Glyph Matrix progress (Nothing phones); root for the phone's own Wi-Fi network |
| Pairing | The computer, Pair / Forget, the six-digit code with "It matches" / "It doesn't" |
| Appearance | As above |

## Differences from the desktop, and why

- **A list, not a sidebar.** A phone is too narrow for a sidebar: Home ends with the panes as rows (one-colour icons, chevrons), each opening full-screen with a back arrow.
- **Quick actions have captions.** The desktop's round buttons rely on tooltips; a phone has no hover, so each has a short name under it.
- **Thin panes.** Most settings live on the computer (which apps send notifications, hand-over, locking, file routes); the phone's panes hold what only the phone can set, mostly permissions, each in the pane it serves, with a line saying where the rest is. The permissions are no longer one list at the bottom.
- **No Screen pane** (mirroring is the computer's), no stepper (the phone has no numeric settings).
- **The colour follows the computer; light and dark don't.** The phone can't read the computer's theme file, so the computer sends just the seed and tint, whatever its source (desktop picture, system accent, one colour, or a matugen palette's seed); the phone keeps its own light/dark setting, as a phone should. Its own choices (wallpaper, one colour, its own accent) apply with matching off or when the computer has no colour to share.
