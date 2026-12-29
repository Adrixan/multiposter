# Signal (linked device)

Multiposter posts to Signal as a linked device of the user's own account, through
[mautrix-signal](https://github.com/mautrix/signal)'s `signalmeow` library (v0.2612.0, AGPL-3.0). Signal does
not support third-party linked devices: a Signal update can break the integration, and the app carries the
repair cost. This was accepted on 2026-12-27. The 0.3.0 release APK grew from 31 MB to 55 MB (native library stored uncompressed).

## Linking
- The app shows a QR code with a `sgnl://linkdevice` address. The phone's own Signal app must scan it from a
  second screen (computer, tablet, another phone, or a photo of the code): Signal, Einstellungen, Gekoppelte
  Geräte, Gerät koppeln. Scanning from the same phone's screen is impossible, the camera needs the code in
  front of it.
- The address stays valid for about a minute: Signal's server closes the provisioning socket after roughly
  60 s (the library's own ceiling is two minutes). After that `WaitLinked` reports `link_expired` and the app
  offers a new code. A new code cancels the earlier attempt.
- Whoever scans the code first links the device, so the code belongs only on your own screens.
- The device name shown under Linked devices is "Multiposter" by default.

## What is stored
One SQLite store in the app-private directory (`noBackupFilesDir/signal`, directory 0700, files 0600):
- The device session: ACI/PNI identity key pairs, registration IDs, device ID, password, account entropy pool
  and backup keys as delivered by the phone during linking.
- Group master keys and the contact list (names, ACIs, profile keys) from Signal's storage service, plus the
  account record (profile name for "Notiz an mich").
- No message history: the app never downloads or stores chats. It only sends.
`LogOut` deletes the store even when Signal cannot be reached; the device then stays listed on the phone
until removed there (token `remote_logout_failed`).

## Inactivity
Signal unlinks linked devices after 45 days without use, and the primary phone must open Signal at least once
every 30 days to keep the account (Signal support, "Linked Devices",
https://support.signal.org/hc/en-us/articles/360007320551-Linked-Devices, checked 2026-12-27). Posting from
Multiposter counts as use.

## Sending
- The JPEG travels as an attachment with width, height and content type; the caption is the message body.
- A caption over 2 KiB (2048 bytes) travels as a `text/plain` attachment named `long-message.txt`, the rule
  Signal's own clients follow (`SignalServiceMessageLimits.MAX_INLINE_BODY_SIZE_BYTES` in Signal-Android);
  signalmeow does not implement it, `gocore/signal` does.
- Group disappearing-message timers are respected (`ExpireTimer` from the group's current state).
- Targets: groups (kind `group`), named contacts and Note to Self (kind `chat`). Groups the account left and
  announcement-only groups without admin rights are hidden.

## Failure tokens
`SignalFailure(message)` in the bridge returns one stable token, never library text:
- Linking: `link_expired`, `link_canceled`, `link_network`, `link_rejected` (refused, device limit, rate
  limit), `link_outdated` (the account's other devices require a capability this client lacks; an app update
  fixes it), `link_unknown`.
- Sending: `partial` (some recipients missed the photo), `maybe_delivered` (a timeout or lost connection hit
  during sending; check Signal before repeating), `send`, `upload`, `network`, `timeout`.
- State: `not_linked`, `already_linked`, `store` (damaged or unreadable store, never reported as "not
  linked"), `bad_input`, `closed`, `remote_logout_failed`.

## Licence
mautrix-signal is AGPL-3.0. Everyone who gets the app must be able to get the complete corresponding source under
compatible terms. Multiposter is therefore published as a whole under AGPL-3.0-only ([LICENSE](../LICENSE)).
