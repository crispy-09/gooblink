# The control channel

How a second launch of GoobLink (the command line) and, on macOS, GoobLink's GoobBar plugin talk to the running app. Code: `internal/control`, `control.go`, `bar.go`.

## Transport and trust

- A Unix stream socket `link.sock` in a folder only this user can open (0700; the socket 0600): macOS `~/Library/Application Support/dev.goob.link/run`, Linux `$XDG_RUNTIME_DIR/dev.goob.link`, Windows `%LOCALAPPDATA%\dev.goob.link\run`; `GOOBLINK_RUN_DIR` overrides (tests, the simulator).
- Every connection is checked before a line is read, with GoobKit's media-source checker: the same user, and on macOS the peer's running code signed by this program's team as `dev.goob.link` (the command line) or `dev.goob.link.bar` (the plugin). A release build without a Team ID accepts no one; a `goobdev` build falls back to same-user. The clients check the server the same way (exactly `dev.goob.link`).
- **What that trusts.** On macOS the check is on the program at the other end, not on who started it: any program run by the same user can start the signed app's own command line, so every request below except the bar's is available to it (`dial` only while its switch is on). The bar feed (notification content, replies, login codes) is served only to the signature-checked plugin. **On Linux and Windows the check can only be "the same user": same-user processes are trusted on Linux/Windows; these commands are available to them** (`status`, `login`, `ring`, `phoneDND`, `notify`, `settings`, `photo`, `move`, `cancelTransfer`, and `dial` behind its switch). The bar feed isn't created there (GoobBar is macOS only): `subscribe` and every `bar.*` request get `denied`.
- JSON, one object per line, at most 1 MiB; every message has a `type`; requests carry an `id`, replies `re`; errors are `{"type":"error","code","message"}` with the media contract's codes. At most 16 connections.

## Requests

| Request | Reply | Notes |
| --- | --- | --- |
| `status` | the link, phone, battery, Do Not Disturb, signal, notification count, what plays on each side, a transfer (`id`, `name`, `sending`, `fraction`, `text`: the window's words), start at login | `GoobLink --status [--json]` |
| `login {on?}` | `startAtLogin` | refused in the simulator |
| `ring`, `phoneDND {on}`, `notify {title, text}`, `settings {pane}` | `said` | `notFound` when the phone is out of reach |
| `photo` | `path` of the JPEG | waits up to 2 minutes for the person to take it on the phone |
| `dial {number}` | `said` | `denied` unless *Let other apps start a call* is on |
| `move {to: "here"\|"phone"}` | `said` | hands the music over (`--move`) |
| `cancelTransfer {id?}` | `said` | cancels the files crossing, either way, and tells the phone (`file_cancel`, `PROTOCOL.md`); `id` is the transfer's from `status` (a batch of files goes as a whole), none cancels all. `notFound` when nothing can be cancelled (`--cancel-transfer [id]`) |
| `subscribe {topics: ["bar"]}` | `touchBar` (the switch) | then the bar events below; macOS only (`denied` elsewhere) |
| `bar.open`, `bar.dismiss`, `bar.copyCode` `{key}`; `bar.act {key, i}`; `bar.reply {key, text}`; `bar.takeLeft`; `bar.takeHere`; `bar.notNow` | `ok` | a reply that couldn't go is `notFound` ("kept as a draft"); macOS only (`denied` elsewhere) |

## Bar events (topic `bar`)

macOS only. Sent only while the Touch Bar switch (General) is on and someone subscribes.

- `notif {notif: {key, pkg, app, title, text, hidden, call, canReply, actions: [{i, title}], hasCode, code}, icon}`: a banner as it is shown on this computer. With *Hide content* on, `title`, `text` and `code` are empty and `hidden` is true; `icon` is the app's PNG in base64 (at most 256 KB).
- `notifGone {key}`: taken down on the phone.
- `transfer {id, name, sending, fraction, secondsLeft, bytes, total, index, count, done, ok, cancelled, byPhone}` at each whole percent and each new file of a batch: `id` the batch's (several files sent together, `index` of `count`; a lone file is a batch of one), `secondsLeft` from a smoothed speed (-1: no estimate yet), `bytes` and `total` of the whole batch. Once with `done` when the one it followed has ended, `ok` (every file arrived) or `cancelled` (`byPhone`: on the phone); then `transfer {gone}`. The plugin puts it in the same words as the window (`internal/files/words.go`).
- `handoff {title, artist, app}`: what the phone was playing when it went out of reach (a song it had paused isn't offered), offered for a day; answered with `bar.takeLeft`. `handoff {title, artist, app, live: true}`: the song in the phone's player (playing or paused), offered once after this computer wakes; answered with `bar.takeHere` (the live hand-over; `bar.takeLeft` while only this offer stands does the same, for a plugin from before `live`). `bar.notNow` withdraws the offer after waking. `handoff {gone}` takes either down.
