# Design: the phone app on GoobKit

## Tokens

`goobkit/` carries GoobKit's own Android tokens (`GoobTokens.kt`, copied from GoobKit's `android/` with two small changes noted at its top) and builds on them:

| GoobKit (desktop) | Compose |
| --- | --- |
| Colour tokens (`--bg`, `--surface`, `--raised`, `--separator`, `--fill`, `--text`, `--text-2`, `--text-3`, `--switch-off`, `--field`, notices, danger, success) | `GoobTheme.colors` (`GoobColors`), the same hex values light and dark; also mapped onto a Material 3 colour scheme so stock pieces (dialogs, menus) match |
| `paletteFromSeed` (accent, accent text and tinted neutrals, HCT) | `PaletteFromSeed.of(seed, tint)`: a Kotlin port of the Go port; `PaletteTest` checks all of GoobKit's JavaScript vectors give identical hex |
| `--accent-hover` / `--accent-active` (`color-mix` with black 90 % / 82 %) | `mixColor(accent, Black, 0.82f)` while pressed (no hover on a phone) |
| Info notice (accent 12 % over `--bg`), round button "on" (accent 18 % over `--fill`) | the same mixes in `Notice` and `RoundIconButton` |
| Type `--text-xs` … `--text-2xl` (px) | `GoobType.xs` … `xxl` (sp); row titles 16 sp, descriptions 14 sp, pane titles 28 sp bold (`GoobPhoneType.paneTitle`) |
| Spacing `--space-1` … `--space-8`, radii `--radius-*` | `GoobSpacing.s1` … `s8`, `GoobRadii.*` (px → dp) |
| Sizes: row 36, control 30, switch 34 × 20, icon 18 | `GoobTouch`: row 52, control 40, switch 44 × 26, icon 22 dp (scaled for fingers; 48 dp touch targets) |
| Durations | `GoobMotion` (switch and colour changes) |
| Lucide icons, one colour | `GoobIcons` (Lucide 1.88 paths, stroke 2): `--text` in rows and on buttons, `--text-3` for chevrons, accent text only when on, chosen or connected |
| The framed window: `--frame`, `--card`, `--card-border`, `--card-group`, `--radius-card` 14 px | `frame`, `card`, `cardGroup` (as in GoobKit's `GoobTokens.kt`), plus `cardBorder` and `GoobRadii.card` (14 dp), which the kit's Android file doesn't have yet; made from the grounds the same way, so a seed moves them |
| Button `pill` (primary `lg` with an icon), IconButton `outlined` (text 16 % outline) | `GoobButton` is always a pill, 44 dp inside a 48 dp target: Primary the accent, Danger, Secondary outlined (`--text` 16 %), Plain; the quick-action tiles (`QuickAction`) share the outline |
| Dialog (`--raised`, outline, `--radius-xl`), Menu (`--raised`, outline, `--radius-lg`) | `GoobDialog` and `GoobMenu`, both with `cardBorder` and the card radius |

Where the colour comes from (Appearance pane): **Match the computer's colours** (on by default): the seed and tint the computer sends (`theme`, `../../PROTOCOL.md`), used while there is one, with the phone's own choices hidden; otherwise the phone's own choice: **Wallpaper** (default, as the suite's "from the desktop picture"): Android's Material You colour used as the seed; **One colour**: GoobKit's nine preset colours; **GoobLink's own**: teal, untinted, as the suite's `app` source. Light/dark: System, Light, Dark. "Tint backgrounds" as on the desktop.

## The framed look on a phone

The desktop window is a frame (`--frame`) holding the sidebar and bars, with the page in one rounded, outlined card and settings groups inside it on `--card-group`. A phone screen is too small for a card holding cards, so the idiom is translated rather than copied:

- **The screen is the frame.** `GoobPane` paints `frame` edge to edge under transparent system bars (edge-to-edge, `safeDrawing` insets); the back button sits on it in a bar with no hairline, and the title (28 sp bold, the desktop's page title) scrolls with the content.
- **Each section is a card** (`--card`, a 1 dp `cardBorder` outline, 14 dp radius) straight on the frame: settings groups (`SettingsGroup`, rows divided by hairlines), the music card (`GoobCard`). No card sits inside another, so `cardGroup` isn't used on the phone.
- **Actions:** the one main action is a filled accent pill (Allow, Turn on, Pair, It matches) or the accent round play button; others are outlined pills (Play on this phone, Play here, Lock, It doesn't). The home screen's quick actions are the panel's outlined buttons widened into tiles with their names inside, three side by side, stacked full width when a name wouldn't fit (small phone, large font). Transport skip buttons are plain icons, as on the desktop.
- **Large fonts and small screens:** a row's wide control (a button, the Appearance segmented control) moves under its text when beside it the text would be narrower than 120 dp × font scale; switches, checks and chevrons stay beside it. A segmented control whose names would break inside a word lists its choices one under the other. Button labels wrap rather than cut off.
- **No slider:** the phone shows no seek or volume bar (the computer's music state carries no position), so the desktop's always-shown slider thumb has nothing to apply to.

## Screens

| Screen | Holds |
| --- | --- |
| Home (the computer) | Its name in a round badge (accent while connected, as the panel shows the phone) and state (connected, battery); notices for a missing permission, ringing, pairing; quick-action tiles (send clipboard, music to the computer, lock it); what the computer plays (cover, player chooser, transport, play on this phone); with the computer away, when it was last seen and "Play here"; the settings list |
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
- **Quick actions have names.** The desktop panel's outlined buttons rely on tooltips; a phone has no hover, so each is a tile with its name inside.
- **Thin panes.** Most settings live on the computer (which apps send notifications, hand-over, locking, file routes); the phone's panes hold what only the phone can set, mostly permissions, each in the pane it serves, with a line saying where the rest is. The permissions are no longer one list at the bottom.
- **No Screen pane** (mirroring is the computer's), no stepper (the phone has no numeric settings).
- **The colour follows the computer; light and dark don't.** The phone can't read the computer's theme file, so the computer sends just the seed and tint, whatever its source (desktop picture, system accent, one colour, or a matugen palette's seed); the phone keeps its own light/dark setting, as a phone should. Its own choices (wallpaper, one colour, its own accent) apply with matching off or when the computer has no colour to share.
