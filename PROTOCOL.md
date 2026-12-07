# GoobLink protocol: additions

The protocol is the legacy app's (its protocol document is not public; `internal/proto` and the phone app's `Proto.kt`, `Bridge.kt` and `BleLink.kt` are the wire format as this app speaks it, tested against the legacy apps' vectors and a simulated phone). This file holds what is added on top of it: two additions both halves of this folder implement (the computer's colours, the rest of the queue in a hand-over), and one that is only proposed. Each is sent by the computer and ignored by an older phone app (its message handler has no branch for an unknown type), so old and new apps still work together.

## The computer's colours on the phone

**Status: built in both halves here** (desktop `internal/core/theme.go`, phone `Bridge.kt` › `themeFromComputer`); tested against the simulated phone and in unit tests, **never between real devices**. The legacy phone app ignores the message; the legacy Mac app never sends it.

| Message | From | |
| --- | --- | --- |
| `theme {seed, tint}` | computer | The suite theme's colour (GoobKit `contracts/theme.md`): `seed` is `#rrggbb` (lower case) and `tint` whether backgrounds take a faint tint of it, which is all `paletteFromSeed` needs. `seed: ""` (with `tint: false`) means "no colour to share: use your own". |

- **When:** every time the link becomes ready, and whenever the seed or tint the computer uses changes (from any Goob app's Appearance pane, or a new desktop picture). A change that leaves both as they were (light/dark, for one) sends nothing.
- **Never sent:** the appearance (light/dark: the phone keeps following its own setting), the desktop picture, `external.json`'s other roles.
- **No single seed.** With the colour source `app` ("Each app's own"), or `wallpaper`/`system` before a seed has been found, the computer sends `seed: ""` and the phone goes back to its own choice, just as each desktop app goes back to its own accent. With `external` (a palette from a tool such as matugen) it sends that palette's `seed`; the phone derives every colour from it, so roles the tool set differently from the seed's own (rare: matugen derives them from the same seed) differ on the phone.
- **The switch on the computer** (Appearance › *Phone app uses these colours*, `phoneTheme`, on by default): off sends `seed: ""` at once and from then on.
- **On the phone:** the last colour received is kept (with the pairing's other settings), so the app draws it before the link is up next time; `seed: ""`, anything that isn't `#rrggbb`, and forgetting the computer clear it. Appearance › *Match the computer's colours* (on by default) chooses between it and the phone's own colour choice; off, or with nothing received, the phone uses its own choice as before. The colours are made with the `android/goobkit` port of `paletteFromSeed` (tested equal to GoobKit's JavaScript), so phone and computer draw the same accent and tint for the same seed.

## The rest of the queue in a hand-over to the phone

**Status: built in both halves here** (desktop `internal/core/media.go` › `MoveToPhone`, phone `Media.kt` › `moreQueue`); tested against the simulated phone, in unit tests and **between the real devices** (GoobMusic and Symfonium). The legacy phone app ignores the message (and so gets only the first songs up next); the legacy Mac app never sends it.

| Message | From | |
| --- | --- | --- |
| `mqueue {queue: [{t, a, al}]}` | computer | The songs up next after those in the `playsearch` just sent, in order, in the same shape as its `queue`. |

- **Why:** the link carries about 10 KB a second, so a `playsearch` with 100 songs up next reached the phone a second or more after one with a few; the song is what has to start.
- **When:** right after `mcmd {cmd: "playsearch"}`, only when there are more than 5 songs up next: `playsearch` carries the first 5, `mqueue` the rest (up to 100 in all). Nothing else is sent in between.
- **On the phone:** the songs join the hand-over wherever it has got to: waiting for the song to start, they wait with the first ones; once Symfonium plays it, they are added to its queue after those already on their way (one request every 160 ms); with a player fed song by song, they go to the end of that list. With no hand-over going on they are dropped.

## Proposed: the computer's notifications on the phone

**Status: proposed.** The computer's half is built behind the switch `notifyPhone` (off by default); the phone app ignores these messages today (its message handler has no branch for them), so sending them is harmless.

| Message | From | |
| --- | --- | --- |
| `mnotif {id, app, title, text, time, sub?, reply?, actions?: [{i, title}], src?}` | computer | A notification to show on the phone. `id` starts with `computer.`; the same `id` again replaces it. `src` is the computer app it came from, when known (a bundle id or executable name). |
| `mnotif_rm {id}` | computer | It went on the computer (dismissed, read, expired). |
| `mnotif_dismiss {id}`, `mnotif_reply {id, text}`, `mnotif_action {id, i}`, `mnotif_open {id}` | phone | What the person did with it on the phone; the computer passes it to the app it came from where it can. |

**Never twice.** A notification shows on one device only, by these rules:

1. **Nothing is mirrored back.** The phone never mirrors a notification it posted for an `mnotif` (its own package posts them, and the phone's listener already leaves its own app out). The computer never forwards a banner it posted for the phone (`phone.` ids; GoobLink's own banners are left out of the banner reading as well).
2. **The same app on both devices:** before posting an `mnotif`, the phone checks its active notifications for the same text (the rule in `internal/heur` `SameNotification`, which the legacy app already uses the other way round). A match posts nothing; the computer is told with `mnotif_dismiss {id, dup: true}` so it keeps it to itself.
3. **The device in use shows it:** while someone is at the computer (unlocked, input in the last five minutes: the rule behind `quiet`), the computer doesn't send its notifications at all; while the computer is locked or idle, it does. The phone side needs nothing new for this.
4. **Removal follows:** dismissing on either side removes it on the other (`mnotif_rm`, `mnotif_dismiss`), so a notification that was shown on both (sent just before the person sat down) doesn't linger.

**What the computer sends.** Its own notifications (the `notify` command) today. Other computer apps' notifications would come from reading banners (macOS: Accessibility, as for duplicates today) and need rule 3 to keep the phone from buzzing while the person is at the computer. Not built.

**The `notify` command:** `GoobLink notify <title> [text]` reaches the running app (as a second launch) and sends one `mnotif` when the switch is on. It returns nothing, so it reveals nothing to whatever runs it.
