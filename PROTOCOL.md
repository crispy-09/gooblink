# GoobLink protocol: additions

The protocol is the legacy one, unchanged: `the legacy GoobLink checkout/PROTOCOL.md` is the reference, and this app speaks it as it is (tested against its vectors and a simulated phone). This file holds only what is **proposed** on top of it. Nothing here is in the phone app yet.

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
