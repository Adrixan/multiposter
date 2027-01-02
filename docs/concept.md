# Multiposter: concept

Purpose: post the same photo with a short text (default "Guten Morgen!") to several chats and profiles in one go, on the
phone, and optionally delete or move the photo afterwards.

## Decisions
- Native Android app (chosen over a PWA share target and a Termux script), 2026-12-16.
- Phone only: no server and no workstation access.
- Unofficial WhatsApp automation (linked device through whatsmeow, with terms and ban risk) and a full Telegram user
  session are accepted.
- The app fetches the Telegram api_id itself from my.telegram.org (see Linking).
- No hand-off to the installed Telegram app (2026-12-17). Sign-in, group choice and sending happen inside Multiposter.
- Open source under AGPL-3.0-only, builds on GitHub, no store release (2026-12-29, see Distribution).

## Flow
1. Entry A: open the app. It shows a grid of the newest gallery photos (MediaStore, newest first). Tap one.
   Entry B: Gallery > Share > Multiposter. The shared photo is matched to its MediaStore entry when possible.
2. Post screen: small photo (a tap enlarges it) next to the caption (default "Guten Morgen!", last used text
   remembered), saved lists as chips, then the recipients. Stars or the last selection are ticked already, so the
   everyday post is: tap the photo, tap "Senden".
   - Up to eight recipients: one plain list, no search or filters.
   - More: search and filters, "Deine Auswahl" on top, then one block per service and kind under sticky headings.
     A single tick never moves its row; the selection block is rebuilt when a list, search or filter is used.
   - Several ticked recipients that are not a list yet can be saved as one ("Als Verteiler speichern").
   Text and selection of an unsent post carry over to the next photo. A rotation changes nothing.
3. The bar at the bottom edge always names the recipients and holds the one button that matters now. When sending
   is not possible it says why: no recipient, no text, caption over a service's limit, or a service with ticked
   recipients that is still loading or does not answer. In that case "Ohne … senden" leaves it out for this post only.
   The post goes to every recipient, one after the other, with progress and "Senden stoppen" (the current post
   finishes, the rest gets nothing). Only the recipients of the run are shown then, failed ones first afterwards.
   Failed posts can be sent again one by one or together. When a service gave no clear answer the row says "Unklar",
   and sending again asks first, because the post may already be online. From the first post on, caption and
   recipients stay fixed. A photo shared during a run opens when the run has ended.
4. After sending, the setting "Nach dem Senden" decides without another question: keep, delete or move (into a
   configurable folder, default `Pictures/Guten Morgen`); "Jedes Mal fragen" (default) offers the three as buttons.
   Delete and move still go through the system consent dialog (MediaStore `createDeleteRequest`,
   `createWriteRequest`). The gallery then shows the result in one line.
5. Settings show linked services first; the others wait behind "Weitere Plattformen anzeigen".

## Architecture
```
Android app (Kotlin, Compose)                      gocore (Go, gomobile bind -> AAR)
  UI + ViewModels                                    bridge   (gomobile API: strings, ints, errors)
  PhotoRepository (MediaStore, JPEG prep)            telegram (gotd/td, MTProto user session)
  Messenger interface ── GoMessenger adapter ──────► whatsapp (whatsmeow, linked device, sqlite)
                                                     signal (signalmeow, libsignal, SQLite)
  SettingsStore (DataStore)                          bluesky, mastodon, discord, wordpress, unofficial
```
- The Go library includes gotd/td (MIT; the library under tdl) and whatsmeow (MPL-2.0). SQLite for whatsmeow is modernc.org/sqlite (pure Go).
- `gocore/telegram` and `gocore/whatsapp` are plain Go packages with unit tests that never touch the network;
  `gocore/bridge` wraps the clients for gomobile (synchronous calls with timeouts, lists as JSON strings).
- The app prepares every photo before sending: decoded, downscaled to at most 2560 px on the long side,
  re-encoded as JPEG quality 90 into the app cache, which drops all EXIF data (GPS position never leaves the
  phone). The cache file is deleted after the run.

## Linking
Rule since 2026-12-29: username and password, or at most an app password, must suffice.
- X, Threads, Instagram and Pinterest: the app shows the service's own sign-in page (`ui/SignInPage.kt`). After the
  sign-in it reads the session of that page (`ui/SignInLogic.kt`) and hands it to the Go core, which looks up
  account, boards and a linked Facebook profile. The page loads https only, opens no other app and shows its host
  in the top bar. Its cookies and storage are cleared before and after.
  The WebView fills the screen with fixed layout parameters, because pages that take their height from the window would
  otherwise get a height of 0 and stay black. The app neither reads nor stores the password.
- Mastodon and WordPress use the same page with their official flows. They end at `multiposter://mastodon` and
  `multiposter://wordpress`. The page catches these addresses itself, so the app registers no link with Android.
- Google and Apple refuse their sign-in buttons in embedded pages. Username and password work.
- WhatsApp, Telegram and Signal know no password: phone number plus code, or a QR code.

- Telegram: the user's own `api_id` and `api_hash` (Telegram's terms: "You must obtain your own api_id"; borrowing
  the official clients' IDs is out). The app gets them itself: phone number once, a code from my.telegram.org (it arrives as a Telegram message), the app
  reads the existing app entry or creates one ("Multiposter", platform Android) and logs out of my.telegram.org.
  Then the normal login: code, and the 2FA password when set. Fallback when my.telegram.org changes or refuses:
  paste api_id and api_hash by hand. Network code for this lives in `gocore/myorg`.
- The fetch reads the old site layout and the 2026 redesign. Nobody has seen the signed-in 2026 pages: the parser
  follows the public site script and falls back to label order. After the first code the web session stays in memory,
  so a retry needs no new code; it never retries by itself and never creates a second entry after an unclear answer.
  "Diagnose kopieren" copies the page structure and the kind of each value, never the content.
- Optional built-in pair: a build with `multiposter.telegramApiId` and `multiposter.telegramApiHash` in the
  git-ignored `local.properties` (or env `TELEGRAM_APP_ID`, `TELEGRAM_APP_HASH`) skips the my.telegram.org step.
  Released builds so far have none.
- WhatsApp: pairing by phone number code (WhatsApp > Linked devices > Link with phone number), device name
  "Multiposter". The companion connects only while sending or listing groups.

### Signal
Multiposter pairs as a linked device through mautrix-signal (AGPL-3.0). This unofficial integration
requires a build of gocore with libsignal. Signal updates can break it.

1. Open **Einstellungen › Signal › Verknüpfen**. Use **Code teilen** to display the QR code on a
   second device you own. You can also take a photo of the screen with that device.
2. On this phone, open Signal › Einstellungen › Gekoppelte Geräte › Gerät koppeln. Scan the code
   on the other screen and confirm. Only share the code with your own devices. The first scan pairs
   the account. Delete all copies on the other device.
3. If the code expires, tap **Neuen Code erzeugen**. The server allows about 60 seconds per code
   (mautrix-signal v0.2612.0, `pkg/connector/login.go`). The two-minute timeout in
   `pkg/signalmeow/provisioning.go` covers the provisioning socket.

The picker lists Signal groups and chats. Captions have no app-side limit; Go sends captions over
2 KiB (2048 bytes) as a `long-message.txt` attachment. Signal unlinks inactive devices after 45 days
(the primary phone must open Signal at least every 30 days). If the app reports partial or uncertain
delivery, check the conversation in Signal before trying again. A retry can reach people who already
got the photo. If unlinking succeeds only locally, remove Multiposter in Signal under
**Gekoppelte Geräte**.

### Profiles, blogs and channel webhooks

- **Bluesky** publishes to your public profile. On bsky.app, open Einstellungen › Datenschutz und Sicherheit ›
  App-Passwörter and create an app password. Enter it with your handle. Keep your regular password private.
  The caption can contain up to 300 grapheme clusters and 3,000 UTF-8 bytes. Both limits apply.
- **Mastodon** uses your account’s default visibility. Enter your server name. Multiposter registers itself
  with that server and opens its sign-in page. Each HTTP or HTTPS link counts as
  23 characters. The server sets the total limit, with a fallback of 500.
- **Discord** posts as a webhook in a channel. Copy its link from Servereinstellungen › Integrationen ›
  Webhooks. Give it a local name or use its existing name. Adding the same ID updates the entry.
  Captions can contain 2,000 characters. Mentions do not notify people. Removing the entry here leaves
  the webhook active in Discord. Revoke a leaked link in Discord.

- **WordPress** supports multiple [linked blogs](../README.md#publish-to-wordpress). The app opens the blog's page
  `authorize-application.php`, which returns an application password after the user allows access. Connections use
  HTTPS Basic authentication with it and the WordPress REST API. Linking tries the
  plain permalink route if the normal route is unavailable. Tokens of WordPress.com blogs linked by an
  earlier version go only to `public-api.wordpress.com`. The app checks edit access.
  Redirects are refused. Each site gets its own target key. Relinking the same key replaces its credential.
  Uploading the JPEG and publishing the post are separate requests. A post counts as delivered only when
  WordPress returns a post ID and the status `publish`. A lost reply can mean the post is already live.

### Unofficial photo targets
For X, Threads, Pinterest and Instagram, Multiposter uses Go ports of the photo requests of existing open-source clients. Their MIT notices are part of
**Einstellungen › Open-Source-Lizenzen**. No external runtime, no password in the app, no automated challenge handling, no automatic resubmission.
Each service has its own private account file. Only a selected destination receives the JPEG and text.
The store never puts session values in list keys. Removing a destination only deletes local access.
- Instagram photos go through the requests of its website (open-instagram-api, Matte), because the session comes from
  there. With such a session the phone app's address took the upload but refused the post. Photos outside 3:4 to 1.91:1 get white bars
  (`frame.go`). The account check and the linked Facebook profile follow instagrapi. If the account has a linked
  Facebook profile, the user chooses between Instagram alone and both. The profile ID changes the target key and the
  Send bar warns about the wider audience. Instagram confirms its own post only.
  If a send requires verification, the result row can open an Instagram check in the app. A validated website
  path stays in memory for that result. The page starts with the selected account’s cookies and clears them
  on exit. Only an explicit confirmation from the feed or post-login page can refresh the session. Go checks the
  account ID locally and with Instagram before saving. Verification never submits a photo.
- Threads follows threads-api-python. The session prefix holds the numeric account ID.
  First contact happens at upload. Only the image feed endpoint can publish.
- Pinterest follows py3pin. The app lists the account's own boards. The board ID identifies the target. Only the fixed Pinterest upload
  bucket receives a separate multipart request, without login cookies. A positive storage response
  and a matching processing signature must precede Pin creation. The app asks for that signature for up to a minute.
- X follows gobird with a bundled CreateTweet query ID (reviewed 2027-01-02). The account check needs the versioned
  address `/i/api/1.1/…`; without the version X answers 404 to everybody. Its upload origin is fixed. Requests send
  the web client's browser headers, `Sec-Fetch-*`, composer referer, client/device/user headers and `tagged_users`
  array, and absorb rotated `ct0` cookies without imitating `x-client-transaction-id`. The app checks the media
  ID after FINALIZE and checks the published photo ID in the reply. It reads `media_entities2` and the older
  `legacy` lists on the post itself, including wrapped posts and `legacy.id_str`. A missing post, missing photo or
  conflicting IDs leave the result uncertain with a short structural code (`no_data`, `no_create`, `no_result`,
  `unavailable`, `tombstone`, `no_post`, `id_mismatch`, `no_photo`, `photo_mismatch`).
  Error 226 ends the attempt. The original gobird fallback at that point would send only text.
  X's own web client also sends a computed signature (`x-client-transaction-id`) against automation. Without it X can
  answer 404 or drop the mutation. The app does not imitate it.
- A failed request carries a short code made of step, HTTP status and error name (`social.Explain`). The app shows it.
  Free text from a service never gets that far. A 4xx answer to the publication is a refusal; a 5xx answer, a lost reply
  or an unreadable one stays unclear.
- After a refusal the user can hand photo and text to the service's own app (`ui/HandOver.kt`) and publish there. This is
  not offered for an unclear result, which could appear twice.
- An expired session or a challenge stops the request. A lost or ambiguous publication reply requires
  checking the destination before a manual retry. A failed upload can leave temporary media on the service.
  See [linking instructions](../README.md#unofficial-photo-targets).

## Security and privacy
- The Go clients store each service’s data in a separate directory under Android’s private
  `noBackupFilesDir` (directory mode 0700, files 0600).
  - `bluesky/account.json` holds the DID, handle, server address and access and refresh tokens.
    The app discards the app password.
  - `mastodon/account.json` holds the server, client credentials, access token, account ID, username and
    caption limit. During sign-in, `mastodon/account.json.pending` holds the client details and, when supported,
    the PKCE verifier and state. Completing sign-in removes the pending file.
  - `discord/account.json` holds webhook IDs, tokens and display names. Treat the tokens like passwords.
  - `wordpress/account.json` holds the site addresses, direct usernames and application passwords,
    and WordPress.com blog IDs with tokens from earlier versions. Saved lists use the site address or ID only.
  - `instagram/`, `threads/`, `pinterest/` and `x/` each have an `account.json` for the supplied session
    fields, a generated device ID, the target ID and label, and any requested Facebook profile ID.
    Instagram sign-in waits for the home page or save-login prompt. It keeps optional `mid`, `ig_did` and `datr`
    cookies only when the WebView supplies the same values for both Instagram hosts. Before uploading, Multiposter
    loads Instagram's web home page for its current `fb_dtsg` token, revision header and rotated cookies, and
    sends the browser fetch headers required by Instagram's web endpoints. Older sessions remain readable.
    These files rely on Android app isolation. The app does not add separate file encryption.
  - `signal/signal.db` holds linked-device keys, sessions, contacts and group information.
- The Signal address stays out of logs and saved UI state. ZXing generates the QR code on the phone.
  Only **Code teilen** writes a PNG, in `cacheDir/signal-qr/`. A private FileProvider grants temporary
  read access to that image. Expiry, a replacement code, leaving the screen or finishing the link
  removes the file. The next app start clears leftovers after process death. Other apps can keep copies.
- The existing pairing service keeps WhatsApp or Signal connected while you switch apps. Multiposter
  needs no camera permission. Signal scans the code.
- The settings file keeps the last caption and target keys, stars and named lists. These keys contain
  the platform name and target ID. They never need webhook tokens.
- Session data (gotd session file, whatsmeow database) and a fetched or pasted api_hash live only in the app's private
  storage. A built-in pair is readable in the APK, so such an APK is never published; the pair never goes into git or logs.
  `android:allowBackup="false"`, no data extraction, nothing on external storage.
- No logs of captions, names, credentials, webhook links, phone numbers, codes or paths. Release builds strip `android.util.Log`.
- Permissions: `INTERNET`, `READ_MEDIA_IMAGES` (API 33+; `READ_EXTERNAL_STORAGE` up to API 32). Partial photo
  access on Android 14+ works, then only the chosen photos appear.
- Exported components: the launcher activity and the share target (`ACTION_SEND`, `image/*`) only.
- No analytics, crash reporting, ads, Firebase or Play Services.
- Unlinking a profile removes the local session even if the server cannot confirm logout.
  In that case the app prompts you to revoke access on the service.

- If a store is damaged, **Einstellungen › Zurücksetzen** deletes the local data of that one service (Signal, Bluesky,
  Mastodon, Discord, WordPress and unofficial photo targets) so it can be linked again. It cannot sign out on the service.

## Distribution
- GitHub releases carry one signed APK (arm64 only) with `SHA256SUMS`. The app itself does not look for updates.
- No Google Play release. Google Play rejects apps that access a service in violation of its terms
  ([Device and Network Abuse](https://support.google.com/googleplay/android-developer/answer/9888379?hl=en)), which puts
  X, Threads, Instagram, Pinterest and WhatsApp at risk.
- Licence: `go.mau.fi/libsignal` (GPL-3.0), which the WhatsApp library needs, and Signal's own code with mautrix-signal
  (AGPL-3.0) decide it. Whoever gets the app must be able to get its complete source under those terms and may pass it on
  ([GPL FAQ](https://www.gnu.org/licenses/gpl-faq.html)). Everything else is Apache-2.0, MIT, BSD, ISC or MPL-2.0.
- Facebook: no own sign-in, because it would not lead to a post. Meta removed posting to personal profiles in 2018
  ([changes](https://developers.facebook.com/docs/graph-api/changelog/breaking-changes)) and blocks its official sign-in
  in in-app pages ([notice](https://developers.facebook.com/blog/post/2021/06/28/deprecating-support-fb-login-authentication-android-embedded-browsers/)).
  No maintained, freely licensed client that posts photos to a profile was found. The way in stays Instagram with a
  linked Facebook profile.

## Out of scope (now)
- Several photos per post, albums, videos, scheduled posting, per-group captions.
- Slack and Threema.
- Store release; workstation access; 32-bit phones.
