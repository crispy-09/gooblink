# GoobLink

Links an Android phone and a computer over Bluetooth LE: notifications, music both ways with hand-over, clipboard, files and pictures, calls, Do Not Disturb, locking, the phone's screen. In the ecosystem it gains Windows and Linux versions and the shared UI.

**Status: working on macOS and Android today**; nothing has moved here yet.

## What exists

`the legacy GoobLink checkout` (private repo), with a current `README.md` (features, quirks, security) and `PROTOCOL.md` (everything that goes over the air and between apps):

- `android/`: the phone app (Kotlin, Jetpack Compose). It is the Bluetooth peripheral.
- `mac/`: the menu bar app (Swift, SwiftUI, CoreBluetooth), with `BridgeCore` (wire format, heuristics, image shrinking; unit-tested against the same vectors as the phone) and a Share-menu extension.
- A private, signature-checked channel to the other Mac apps (`PrivateChannel.swift`).

## What changes

- **Shared UI:** the settings window and the menu bar panel both move to GoobKit (the panel on the web UI is something GoobKit has to prove first; a thin native shell holding the web view is the fallback).
- **A portable core:** Bluetooth central, pairing and encryption, the message layer, file transfer and the features that aren't tied to macOS, in one codebase for all three systems.
- **Windows and Linux versions.**
- **Touch Bar pieces become GoobBar plugins** (notifications, transfer progress), no longer messages to LyricsBar.
- **Music goes through media sources** (contract in the root README): GoobLink shows on the phone, and hands over, whichever source is chosen. That replaces today's mix of `media-control`, LyricsBar's own reports and LyricsBar-held Spotify calls. Spotify hand-over becomes the Spotify source's job; GoobLink itself holds no Spotify login. That source is written last of all, so the new GoobLink hands over GoobMusic only until then (today's app keeps its Spotify routes meanwhile).
- **The phone app stays** as it is, restyled to GoobKit's token sheet.
- **Notifications go both ways.** Today only the phone's notifications show on the computer. The new GoobLink also shows the computer's notifications on the phone, and each side can dismiss the other's. One notification must never show twice: an app that is on both devices (a chat that notifies on the phone and the computer) is matched and shown once, on the device in use, and a notification mirrored to the other side is never mirrored back.
- **A command to notify the phone** (`gooblink notify "text"`), so scripts and other tools on the computer can reach the phone.

## What is tied to macOS today (each needs an answer per system)

| Feature | macOS today | Windows / Linux |
| --- | --- | --- |
| Bluetooth LE central, plus an L2CAP data channel | CoreBluetooth | WinRT Bluetooth; BlueZ over D-Bus. L2CAP channels are the uncertain part |
| Pairing key storage | Keychain | Credential Manager; Secret Service |
| Notifications with reply and buttons | UserNotifications | Toasts; D-Bus notifications (GoobMessages desktop does both) |
| Reading other apps' banners (duplicates), reading a browser's address bar | Accessibility API | UI Automation; AT-SPI, or dropped |
| What's playing on the computer, and controlling it | `media-control` | SMTC; MPRIS |
| Locking the screen, knowing it locked | private login call, distributed notification | `LockWorkStation`; logind |
| Joining the phone's network (direct link) | `networksetup` | `netsh wlan`; NetworkManager |
| Share menu and Services | app extension | Share target / "Send to"; desktop entries |
| Checking another app's identity on the local channel | code signature | needs a different trust model |
| Screen mirroring | launches scrcpy | same, scrcpy runs everywhere |

## First milestone

1. Choose the core's language (open question) and prove the hardest part first: connect to the phone, pair, and exchange encrypted messages from **Windows and Linux**. If Bluetooth can't be made reliable there, the rest doesn't matter.
2. Port the message layer and one feature end to end (notifications) with the shared UI.
3. Bring features over in the order the user uses them, keeping the Mac app working throughout.

## Open questions

- **Core language:** Go (matches Wails and GoobMessages desktop; Bluetooth libraries exist but L2CAP support is thin), Rust (best cross-platform Bluetooth, a second language in the ecosystem), or keep Swift on the Mac and write the others separately (no shared core)?
- **The Mac app:** rewritten on the shared core, or kept native with only its UI replaced? The native app works well and uses things only macOS has.
- **Media sources on Windows and Linux:** how GoobLink finds and trusts sources there (see the local channel question).
- **Local channel off the Mac:** how apps prove who they are to each other without code signatures.
- **Root-only features** (direct link, phone screenshot, hotspot button) are unchanged on the phone, but joining the phone's network differs per system.
