# GoobLink protocol: additions

The protocol is the legacy app's (its protocol document is not public; `internal/proto` and the phone app's `Proto.kt`, `Bridge.kt` and `BleLink.kt` are the wire format as this app speaks it, tested against the legacy apps' vectors and a simulated phone). This file holds what is added on top of it: three additions both halves of this folder implement (the computer's colours, the rest of the queue in a hand-over, cancelling a transfer with files sent together named as one), and one that is only proposed. Each is a message an older app ignores (its message handler has no branch for an unknown type) or a field an older app doesn't read, so old and new apps still work together.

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

## Cancelling a transfer, and files sent together

**Status: built in both halves here** (desktop `internal/files/batch.go`, phone `Continuity.kt` › `Transfers.cancel`/`cancelled`); tested against the simulated phone (`internal/core/cancel_test.go`) and in the phone app's unit and Robolectric tests (`TransferCancelTest`, against a loopback socket standing in for the computer), **never between real devices**.

| Message or field | From | |
| --- | --- | --- |
| `file_cancel {id, batch?}` | either | Stop the file `id`, and with `batch` every file of that batch, whichever way they go and however far they have got. Nothing is sent back. |
| `batch`, `n`, `of` on `file_offer` and `file_go` | computer | This file is number `n` of `of` sent together under the id `batch` (a UUID). Left out for a file sent on its own. |
| `batch`, `n`, `of` on `file_req` | phone | The same, for files shared together on the phone. |

- **Files sent together** (several chosen, dropped or shared at once) are shown as one: which file of how many, the bytes of them all and one time left, and they are cancelled as a whole. A file without `batch` is a batch of its own, under its own `id`. The computer orders a batch's files by `n`; `of` says how many to wait for.
- **The side that cancels** (the computer's Cancel button or `--cancel-transfer`, the phone notification's Cancel) stops at once: it closes the data connection of every file of the batch that is crossing (Wi-Fi or the Bluetooth data channel), deletes what had arrived of a file it was receiving (the computer's part file, the phone's pending Downloads entry), drops the files not fetched yet, frees what the computer's size limits held for them, sends `file_cancel` once (with `batch` for a batch) and shows the transfer as cancelled, not as a failure.
- **The other side**, on `file_cancel`, does the same without answering, and says "… cancelled on the phone" or "… cancelled on the computer". A connection that breaks without a `file_cancel` is given 3 seconds for one to arrive (the connection's end comes over Wi-Fi, faster than the message over Bluetooth) before it is called a failure.
- **Late files.** Both sides remember a cancelled batch (the computer for 10 minutes): a file of it offered afterwards is answered with another `file_cancel` and nothing is fetched.
- **At the very end** the receiving side decides, so both always agree: a file already whole on the receiving side (all of it written, the computer's `1` sent back on the connection, the phone's `file_done` with `ok`) is kept, and a `file_cancel` that comes after that is ignored. A sending side whose last piece has already gone (it may still be in the network's buffers) sends `file_cancel` and waits for the receiver's word: the phone's `file_done` (`ok: false, err: "cancelled"` once it has thrown the file away, which the phone also sends after any cancel of a file it was receiving), or the computer's `1` on the connection or its closing it. So a cancel just as a file completes ends as "sent" on both sides or "cancelled" on both, never kept on one and cancelled on the other.
- **Twice, or both at once:** a second cancel finds nothing under way and does nothing; when both sides cancel at the same moment, each stops on its own and ignores the other's `file_cancel`.
- **The link drops while cancelling:** the data stops anyway (the cancelling side closed the connection) and nothing half-written is kept on either side, but the `file_cancel` is lost, so the other side, never told, reports the file as failed rather than cancelled.
- **With an older app** on the other side, `file_cancel` and the batch fields are ignored: the cancelling side still stops at once and deletes its partial file, and the older app sees a connection cut short and reports a failed transfer (the legacy phone app throws away the partial download as it does for any cut). An older app also shows each file of a batch on its own. The legacy Mac app has not been tried with a phone app that sends the new `file_req` fields.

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
