# Moving from the legacy GoobLink

> **The two apps can't share the phone.** The phone keeps one computer's key, so pairing the new app overwrites the legacy app's pairing (the legacy app then says "pair again"); and both running at once would share one Bluetooth LE connection and corrupt each other's sessions. So the new app **keeps off the phone while the legacy app runs**: it checks for `dev.gooblink.mac` before every scan and every few seconds while connected, neither scans nor connects meanwhile, and its panel says "The older GoobLink app is using the phone. Quit it to use this one." Quitting the legacy app is the switch; opening it again makes the new one step back.

What the user has to do to move from the legacy Mac app (`~/Applications/GoobLink.app`, `dev.gooblink.mac`) to this one (`dev.goob.link`). Nothing of this has been done; the legacy app is still the one in use.

1. **Quit the legacy app** and turn off its *Open at login* (see the note above: the new app waits while it runs).
2. **Pair again.** The new app keeps its key under its own keychain service (`dev.goob.link`), so the legacy pairing isn't reused, and the phone holds one computer's key: pairing the new app makes the legacy app ask to "pair again" if it is ever opened. On the phone: GoobLink › *Pair with a Mac*; on the computer: Settings › Pairing › *Pair a phone*; check the six digits match on both and confirm on both.
3. **Allow, when asked:** Bluetooth (first start), Notifications (first notification), and, for *Skip notifications this computer already shows*, Accessibility (Settings › Notifications › *Allow…*, then add GoobLink in System Settings). These permissions belong to the app's id, so the legacy app's don't carry over.
4. **Settings don't carry over.** The defaults are the legacy app's, so most need nothing. Redo what was changed: blocked apps, lock when away (off by default) with its delay and signal level, files route, shortcuts, *Keep the phone quiet*, *Lock the phone with the computer*.
5. **Music:** hand-over to the computer goes to GoobMusic (or another media source), not LyricsBar. GoobLink has to be signed with the Goob team identity and an identifier the sources accept (see `docs/feedback.md`); an unsigned build says so in Settings › Media.
6. **Gone for now:** the LyricsBar and Goob Message integrations, screen and camera mirroring, the Share menu, `--status`. See the README's "Not built yet".
7. To go back, quit the new app, open the legacy one and pair again.
