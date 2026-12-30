# Multiposter

Phone-only Android app: post one gallery photo with a caption ("Guten Morgen!") to several Telegram, WhatsApp and
Signal chats, Bluesky, Mastodon, Instagram, Threads and X profiles, Pinterest boards, WordPress blogs and
Discord channels in one go, then keep, delete or move the photo. All code runs inside the app. Concept and
decisions: [docs/concept.md](docs/concept.md). State: `.agents/session-handoff.md`.
This repository is **public**: no private data, local paths, account names or quotes from messages in any file or commit.

## Decisions
- Native Android app; phone only, all code lives inside the app, no server (2026-12-16).
- Unofficial WhatsApp automation (whatsmeow linked device) and a Telegram user session (gotd) are accepted, terms and
  ban risk included. The user is warned before linking.
- Telegram setup without manual steps: the app fetches the user's own api_id/api_hash from my.telegram.org itself
  (login code there, then it creates the app entry). Borrowing the official clients' IDs breaks Telegram's terms
  ("You must obtain your own api_id"). Pasting the pair by hand stays as fallback.
- The whole Telegram flow stays in the app (2026-12-17): no hand-off to the installed Telegram client.
- More platforms (2026-12-27): only ones usable without registering an app: Bluesky (app password), Mastodon (the app
  registers itself with the server), Discord (channel webhooks), Signal (linked device; second screen for the QR code
  accepted). Slack and Threema stay out.
- X, Threads, Pinterest and Instagram (2026-12-28) through unofficial photo posts. Facebook is an optional Instagram
  co-post only. Separate no-backup session stores, stop on a challenge, require upload confirmation. Never fall back to
  a text post or repeat a publication automatically. Tests stay offline and use only simulated credentials.
- Linking (2026-12-29): username and password, or at most an app password, must suffice; never anything like cookie
  inspection. Sign-in happens on the service's own page (`ui/SignInPage.kt`); never ask for session values, tokens or
  numeric IDs. No sign-in of the app's own with a password, no evasion of a security check.
- Refused posts (2026-12-30): X's request signature against automation is not imitated. A post that was surely refused can
  be finished in the service's own app instead (`ui/HandOver.kt`); an unclear one cannot. Error codes shown to the user
  contain only the step, the status and a code word (`social.Explain`).
- Distribution (2026-12-29): open source under AGPL-3.0-only with signed APKs on GitHub releases. No store release.
  mautrix-signal (AGPL-3.0) and `go.mau.fi/libsignal` (GPL-3.0) require the full source for everyone who gets an APK: a
  release always belongs to a pushed tag. Run `scripts/licenses.py` after every dependency change.

## Layout
- `app/`: Android app, Kotlin, Jetpack Compose, Material 3 (Bioluminescent Night), DataStore, coroutines,
  hand-written DI (`AppContainer`). Package `org.aufner.multiposter`.
- `gocore/`: Go module, packages `telegram` (gotd/td), `whatsapp` (whatsmeow + modernc.org/sqlite), `signal`
  (mautrix-signal + libsignal), `bluesky`, `mastodon`, `discord`, `wordpress`, `unofficial` (private stores via `social`), `bridge` (gomobile API). Bound to `app/libs/gocore.aar` by `scripts/build-gocore.sh` (needs the NDK).
- Contracts the two halves share: `app/src/main/kotlin/org/aufner/multiposter/domain/` and
  `gocore/bridge` (see the concept's Architecture). Change them only together.

## Constraints
- Security: session data and the Telegram api_hash only in app-private storage (exception: an optional built-in
  pair, see docs/concept.md; such an APK is never published, the pair never in git or logs); `allowBackup=false`; never log
  captions, group names, phone numbers, codes, passwords or paths; no network code outside `gocore`
  (exception: the sign-in page, a WebView).
- Photos are re-encoded before sending (EXIF, including GPS, removed).
- Permissions: `INTERNET`, `READ_MEDIA_IMAGES` (`READ_EXTERNAL_STORAGE` maxSdk 32), `FOREGROUND_SERVICE` and
  `FOREGROUND_SERVICE_DATA_SYNC` (only `PairingService`, only while a WhatsApp or Signal pairing runs). Exported: launcher and
  the `ACTION_SEND image/*` share activity only.
- WhatsApp pairing diagnosis (`gocore/whatsapp/trace.go`, `pairlog.go`): fixed texts, error classes and seconds only,
  never library messages, numbers, codes, keys or JIDs. Every pairing failure carries a reason (`whatsapp.Reason...`);
  a new one needs its `MessengerError` and German text.
- No analytics, crash reporting, ads, Firebase or Play Services.
- Go tests never touch the network or real accounts (fakes, gotd `tgmock`). Live tests with real accounts
  are the maintainer's step.

- The sign-in page needs a WebView with fixed `LayoutParams` (MATCH_PARENT). Without them Android reports a page
  height of 0 and pages that fill the window (X, Threads, Instagram) stay black.
- Meta answers a connection with too many requests with an empty 429, for the page or for the cookie banner's button. The
  app explains it (`PageProblem`) and never works around it. A visit without a sign-in keeps its cookies, so that the
  service does not see a new device each time; any finished session is wiped (`keepsVisit`).

## Release
- `keystore.properties` (git-ignored) names `storeFile`, `storePasswordFile`, `keyAlias`; `app/build.gradle.kts` signs
  the release build with it (APK Signature Scheme v3; minSdk 30) and leaves it unsigned without the file. Never commit
  or print keys or passwords. Losing the key means every phone must uninstall (and re-link) for the next update.
- Certificate SHA-256
  `ED:89:29:B0:AE:CF:D1:BD:D4:1D:E4:2F:09:B4:8A:84:04:8B:67:AA:CD:B9:1B:39:F3:F3:ED:CD:DA:2C:BF:C2` (also in README).
- Steps: raise `versionCode` and `versionName`, run `scripts/check.sh`, merge and push, then `scripts/release.sh`. It
  builds from the clean, pushed `main`, compares the certificate, tags `v<version>` and creates the GitHub release with
  the APK and `SHA256SUMS`. Release notes come from `CHANGELOG.md`.
- R8 keeps the gomobile classes through the aar's consumer rules (`go.**`, `gocore.**`).

## Toolchain and commands
- `scripts/env.sh` (JDK 21, Android SDK under `~/.local/share/android`, set per repo). Every Gradle run:
  `scripts/gradle.sh <tasks>` (shared flock). Stop daemons afterwards (`scripts/gradle.sh --stop`).
- `scripts/build-libsignal.sh android|host [--print-dir]` provides the native Signal library outside the repo
  (`~/.local/share/multiposter-libsignal/<version>`); its version follows the mautrix-signal version in `gocore/go.mod`.
- Go: `scripts/check.sh --go-only` (tests and vet, links the host libsignal); vulnerabilities: `govulncheck ./...` or `osv-scanner`.
- All checks: `scripts/check.sh` (Go tests and vet, Android unit tests, lint, detekt, ktlint, debug build); the Android part builds `app/libs/gocore.aar` first, so Kotlin code may use the bridge classes
  (`org.aufner.multiposter.gocore.bridge.Telegram`, `WhatsApp`, `Bridge`). gomobile and gobind are tool
  dependencies in `gocore/go.mod` (`go install tool`), never installed globally.
- Versions: latest stable past the 24 h cooldown (looked up 2026-12-16), Gradle lockfiles record resolutions.
