# Feedback: what GoobKit, the contracts and the old protocol got wrong or lack

Found while building the first milestone of the new GoobLink. Nothing in the other folders was changed; each item says who it is for.

## GoobKit

- **The two trust checks disagree** (GoobKit `go/mediasource` and GoobBar `Shared/Trust.swift`). The Go check accepts a peer signed with an identifier *below* an allowed one (`dev.gooblink.mac.next` under `dev.gooblink.mac`); the Swift one accepts only exact identifiers. A probe signed `dev.gooblink.mac.next` reached GoobMusic (Go) and was refused by GoobTestSource (Swift, connection closed before hello). One rule should hold everywhere; the contract should say which.
- **GoobLink's identifier.** `KnownConsumers` (and GoobTestSource's own list) name `dev.gooblink.mac`, the legacy app's id. The new app is `dev.goob.link`, to keep apart from the legacy app while both exist. Until the lists change, a GoobLink that should reach the sources has to be signed `dev.gooblink.mac` (exact, for Swift sources) or below it (Go sources only). Proposal: add `dev.goob.link` to both lists; drop `dev.gooblink.mac` when the legacy app retires.
- **The development checker skips the consumer checks entirely** (`SameUserOnly`): the allowlist and the hello id can only be tested with signed programs. A goobdev checker that reads the peer's identifier from its file (without the team check) would let tests cover refusals.
- **`mediasource.Client` is a test client**: no reconnect, no "three timeouts in a row" rule, no ping after 30 s quiet. Every consumer will need these; GoobLink re-dials a source that went away and leaves the rest out for now. A real consumer in GoobKit would save GoobBar and GoobLink writing it twice.
- **Template `settings.go`** has no `Get` and no way for Go code to hear a change (only the windows hear `settings:changed`). An app whose backend reads settings (GoobLink's core reads about sixty) needs both; added in this app's copy. Worth having in the template.
- **Template and notifications.** Wails' notifications service (`pkg/services/notifications`) works on all three systems with reply fields and buttons, but on macOS it fails at startup in an unbundled binary and asks for permission on first use. The template could show the pattern (register only when bundled; ask at first post, not at start).
- **Page scroll in the window.** On the Media pane (a `Picker` and a `Notice` in a group) the whole document scrolled by about 90 pt, sidebar and traffic lights included. Fixed here with `overflow: hidden` on the window's `html` and `body`; the cause wasn't pinned down. `AppWindow` should probably set this itself.
- **Minimum macOS version.** cgo objects default to the SDK's version (27.2) while Wails links for 11 or 12, so every build prints a page of `ld` warnings. The template's Taskfile could pass `-mmacosx-version-min` through `CGO_CFLAGS` to match.
- **Clipboard:** Wails' clipboard is text only, with no change counter, so a sync feature needs its own per-system code (GoobLink has it for macOS). A GoobKit Go helper would serve GoobMessages too.

## The media source contract

- **Tests of a consumer need `-tags goobdev`**: `mediasource.Serve` refuses any checker but the system's in a normal build (deliberately), so a test serving a source in-process can't run in a plain `go test ./...`. GoobLink's whole suite is therefore run with `go test -race -tags goobdev ./...`.

- **Hand-over in the other direction** (computer → phone) needs the source's queue *after* the current item; the pushed window gives up to 150 after it, enough. But the contract doesn't say whether a source's `playItems` reply `found: 0, pending: 0` means "nothing will play" for sure (GoobLink treats it so and says "none of the songs were found").
- **No "which consumer is acting" in state**: `lastActive` moves when a consumer acts, so a phone pressing play on GoobMusic makes GoobMusic "the newest active" for every consumer. Intended, but worth a line in the contract.

## The old protocol (`the legacy GoobLink checkout/PROTOCOL.md`)

- **No capability or version exchange** beyond `hi {v: 1}`. New messages (the proposed `mnotif`) can only rely on the phone ignoring unknown types, which it happens to do (its handler is a `when` without `else`), but which the protocol doesn't promise. A `caps` list in `hi` would let each side know what the other takes.
- **Units and names aren't written in the tables**: `media` `dur`/`pos` and `mcmd` `pos` are milliseconds. Volume is `mcmd {cmd: "vol", v: 0…1}` (computer → phone only; the phone never sends one) and the phone's `media` carries `vol` 0…1; the phone's own play button sends `mcmd {cmd: "toggle"}`. The first milestone got both wrong from the table (`volume`, no `toggle`); the review caught it against `Media.kt`. The tables should list every `cmd`.
- **ERR frames carry no proof of who sent them**, so anything advertising the service can answer the greeting with ERR 3 and push a computer towards "pair again". The new app counts key errors only from the peripheral of the last proven session (and tells the radio to prefer it); a signed error (an HMAC under the long-term key over the computer's nonce) would close it properly, but needs the phone.
- **Shared with the legacy Mac app, fixed only in the new one** (the Swift app isn't to be touched): a file id from the phone was only length-checked and named a part file (`/../…` wrote outside Downloads; the new app takes only UUIDs); `ERR 2` reconnected every second for ever (the new app says "pair again"); the Wi-Fi listener stayed open on every interface (the new app listens only during a transfer, on the offered addresses, at most 4 connections); pairing timed out at 30 s of silence while the user compared codes (the new app waits the pairing window). Also in the Swift app, `MenuView.swift:59-63`: the "the phone was playing" row is inside `if bridge.ready` but asks `!bridge.ready`, so it never shows.
- **The computer's `status`** carries only its battery; the phone can't tell a computer that is locked or asleep from one that is away, which the proposed notification rules would want.
- **One paired computer per phone**: pairing the new desktop app replaces the legacy app's key on the phone, so the two can't both be paired (see `docs/migration.md`). Not wrong, but it makes trying the new app side by side impossible without a second phone.
- **Error codes** (1 not pairing, 2 not paired, 3 bad key) have no "unsupported version": a future protocol change would look like a bad key and end in "pair again".

## GoobBar (found while building GoobLink's plugin; nothing changed there)

- **A call can't take the bar during the 15 s pause** after the same plugin's last takeover: the cooldown applies to `high` too, so a call that rings right after a message banner waits (the plugin shows a toast at once and takes the bar when allowed). A `high` request from a first-party plugin could skip the plugin's own cooldown.
- **SF Symbols in a `symbol` item didn't show** in the preview window (`iphone.gen3`, `phone.fill`, `key.fill` at size 16): the space was there, the picture wasn't; button symbols (`arrowshape.turn.up.left.fill`) did show. Not looked into further.
- **The plugin is attached, not installed:** today GoobBar starts only bundled and installed plugins. GoobLink could install `GoobLink.goobplugin` into `Plugins/` (first-party, signed as `dev.goob.link.bar`), or start it itself; a word in `plugin-protocol.md` on which is preferred for an app's own plugin would settle it.
- A plugin written in Go uses GoobKit's `mediasource` checker for the host check, which checks against the plugin's own team, not a pinned one (the same for first-party plugins), and accepts identifiers *below* an allowed one, so the plugin also checks that the peer is exactly `dev.goob.bar`. A Go SDK beside the Swift one would want the pinned-team form.
- What the Swift SDK has that the Go plugin had to redo: the JSON-lines connection with requests and replies, answering `ping`, the hello/welcome/settings opening, the host check, reconnecting (the SDK's 0.5–4 s tries when started by the host, 10 s after a refusal), and parsing `grants`, `settings`, `takeoverEnded`.
- The protocol document doesn't mention that a plugin's takeover gets `busy` with "again in N s" during the cooldown: the plugin reads N from the message; a field (`retryIn`) would be steadier.

## GoobMessages

- `GoobLink --photo` and `--dial <number>` exist now (see `docs/control.md`). `--dial` is refused (`denied`, exit 1) unless the user turns on *Let other apps start a call* in General; the phone shows its dialler.
