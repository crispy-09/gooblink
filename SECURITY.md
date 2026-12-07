# Security

## Reporting a vulnerability

Please report it privately through GitHub's private vulnerability reporting: on this repository, **Security › Report a vulnerability** (https://github.com/crispy-09/gooblink/security/advisories/new). Don't open a public issue for it.

Say what is affected (desktop app and system, phone app, or both), how to reproduce it, and what an attacker gains. GoobLink is one person's hobby project: reports are read, but there is no promised response time and no bounty.

## Trust model

The computer and the phone trust each other through the pairing key (six digits compared on both screens), and everything on the link is encrypted with it. On the computer, other programs reach the running app only through its control channel, a socket only the same user can open; on macOS the richer feed (notification contents, replies, login codes) is served only to the GoobBar plugin whose code signature is checked, while on Linux and Windows any process of the same user is trusted with the commands listed in the README. On the phone, other apps can share to GoobLink, and it asks before sending anything to the computer.

The README's "In short" and `docs/control.md` have the details.

## In scope

- The Bluetooth LE link: pairing, the session encryption, replay and tampering, anything that lets a device that isn't the paired phone (or computer) read or inject messages.
- File transfers over Wi-Fi or Bluetooth: reading or writing files outside what the person sent, overwriting, unsafe names, getting past the size and disk limits.
- The control channel and the command line: another user's process reaching it, or a process getting more than the README says it may.
- The phone app: other apps using its share targets, providers or services to read its private files or send to the computer without the person's consent.
- The install and update scripts writing outside their install targets.

## Out of scope

- What a process of the **same user** can do on Linux and Windows through the control channel: that is the documented trust model.
- Known limits written down in the README's "Quirks" (for example the direct link's Wi-Fi password being visible to `ps` while it joins, and "pair again" being forceable right after start).
- Builds you made yourself with a debug key or an ad hoc signature being indistinguishable from someone else's (see "Install").
- GoobKit, GoobBar, GoobMusic and the media sources: report those on their own repositories.
