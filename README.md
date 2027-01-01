# Multiposter

Android app that posts one photo with a caption to many places in one go: Telegram, WhatsApp and Signal chats,
Bluesky, Mastodon, X, Threads and Instagram profiles, Pinterest boards, Discord channels and WordPress blogs.
Afterwards you keep, move or delete the photo.

The app runs on the phone only. It has no server, no account of its own, no ads and no analytics, and it connects
directly to each service. The interface is in German.

| Choose a photo | Choose recipients | Send |
| --- | --- | --- |
| ![Gallery grid](docs/images/gallery.jpg) | ![Caption and recipient list](docs/images/compose.jpg) | ![Progress for each recipient](docs/images/sent.jpg) |

## Before you install

- Multiposter is **unofficial**. It has no connection to any of the services named here. Their names are trademarks
  of their owners.
- WhatsApp, Signal, X, Threads, Instagram and Pinterest are reached without an official interface. This can break
  their terms of use, and they can **block or delete your account**. Use a secondary account there.
- Bluesky, Mastodon, Discord and WordPress are reached through their official interfaces. Telegram allows
  own clients through its official API.
- There is no warranty. Any service can change and stop working with the app.

## Install

Requirements: Android 11 or newer on a 64-bit ARM phone (nearly every current phone).

1. Download `multiposter-<version>.apk` from the [latest release](https://github.com/Adrixan/multiposter/releases/latest)
   on your phone.
2. Open the file. Android asks once whether your browser may install apps. Allow it and tap **Install**.
3. For an update, install the new file over the old one. Your links and settings stay.

From 2027 Google plans to check worldwide that apps come from a registered developer
([details](https://developer.android.com/developer-verification)). Android will then ask for a one-time extra setup
before it installs apps like this one.

The app does not look for updates itself. On GitHub, **Watch › Custom › Releases** sends you a notice.

To check the download, compare its SHA-256 with `SHA256SUMS` in the release (`sha256sum -c SHA256SUMS`). Every release
is signed with the same certificate. `apksigner verify --print-certs` must show this SHA-256 digest:

```
ed8929b0aecfd1bdd41de42f09b48a84048b67aacdb91b39f3f3edcdda2cbfc2
```

## Everyday posting

1. Tap a photo, or share one from the gallery. The last caption and your starred or last used recipients
   are already set.
2. Change the caption or recipients if needed. With more than eight recipients you get search, filters and
   your selection on top. Tap a **Verteiler** chip to select a saved group of recipients.
3. Tap **Senden**. Failed posts can be sent again together or one by one. When a service gave no clear answer,
   the app asks before sending again.
4. Set **Nach dem Senden** in the settings to always keep, move or delete the photo without being asked.

## Link services

Open **Einstellungen** to link an account. Unlinked services are under
**Weitere Plattformen anzeigen**. Each new service has its own folder under Android’s private `noBackupFilesDir`.

| Service | What you do | What the app keeps |
| --- | --- | --- |
| X, Threads, Instagram, Pinterest | Sign in with username and password on the service’s own page inside the app | The signed-in session, never the password |
| Mastodon | Enter the server name, sign in on its page and allow access | Client credentials, profile, access token and caption limit |
| WordPress | Enter the address, sign in on the blog’s page and allow access | Site address, username and the application password that WordPress issued for the app |
| Bluesky | Enter handle and app password. A button opens the page that creates one | Profile, server and session tokens, never the app password |
| Discord | Paste a webhook link for each channel | Webhook ID, name and secret token. Anyone with the link can post |
| WhatsApp, Telegram | Enter phone number and code | Linked session |
| Signal | Scan a QR code shown on a second screen | Linked device keys, contacts and group data |

WhatsApp, Telegram and Signal have no username and password.

## Unofficial photo targets

Use a **secondary account**. X can suspend accounts permanently. Instagram can ban them too.
The automated tests use simulated servers only. Any service can change or refuse access.

1. Open **Einstellungen**, choose the service, then **Verwalten** and tap **Bei … anmelden**.
2. Sign in on the page of the service. The top bar shows its address. Complete security checks there. Use
   username and password, because Google and Apple do not allow their sign-in inside another app.
   Threads first asks which kind of account you want. Tap **Anmelden** or **Dein Instagram-Konto verwenden** there.
3. Pinterest lists your boards and Instagram offers a linked Facebook profile. Choose where to post.

| Target | Limits |
| --- | --- |
| Instagram | 2,200 characters. Facebook profiles only, no pages. |
| Threads | 500 characters. The session is first used at the upload. |
| Pinterest | 500 characters. Every ticked board becomes its own recipient. |
| X | 280 units and 5 MiB per JPEG. The count estimates links and complex emoji. |

For a **Facebook copy**, first link your personal Facebook profile in Instagram. Check Facebook separately after
posting. Multiposter can only confirm the Instagram post.

**If a post is refused**, the app shows an error code and the button **Mit der App von … posten**. It opens the app of the
service with your photo and text, and you publish there yourself. X may refuse automatic posts in general.

**If Instagram asks for verification during a send**, keep the results open.
1. Once sending finishes, tap **Instagram-Konto prüfen** below the affected account.
2. Complete any check on Instagram’s page. If Instagram provided no usable link, the app opens Instagram’s home page.
3. Return to the Instagram home feed and tap **Sitzung übernehmen**. Multiposter checks the account and keeps your
   Facebook choice. You can cancel without replacing the saved session.
4. Check your profile. Only if the photo is missing, tap **Erneut senden** on that row. If Instagram still refuses,
   use **Mit der App von Instagram posten** when offered.

An HTML response (`publish 200 html`) leaves publication uncertain. The account check is available in this case
too. There may be no verification prompt.

When a session ends, sign in again. Removing a target here deletes only its local
session. Revoke it at the service too. Check your profile before retrying an uncertain send.

## Publish to WordPress

Open **Einstellungen › WordPress › Verwalten**. Use an account that can upload media and publish posts.
Enter the HTTPS address, including any subfolder, e.g. `https://example.org/blog`. Sign in on the page of the blog
and allow access. WordPress then hands the app an
[application password](https://make.wordpress.org/core/2020/11/05/application-passwords-integration-guide/).
If the blog has no such page but offers application passwords in the profile, enter one by hand.

Free WordPress.com blogs without their own administration cannot be linked: their sign-in needs an app
registered with WordPress.com. Blogs linked with a token by an earlier version keep working.

Select one or more blogs as recipients. **Senden** immediately publishes one post per blog with the
photo and the caption below it, without a separate title. The site controls who can see it.
If publication fails, the uploaded photo may remain in the media library. Check the blog before retrying.
Removing a blog in Multiposter only forgets it on this phone. Revoke the application password in WordPress.

## Link Signal

For Signal, open **Einstellungen › Signal › Verknüpfen**. Display the code on a second device you own
using **Code teilen**, or photograph it with that device. In Signal on this phone, open
**Einstellungen › Gekoppelte Geräte › Gerät koppeln** and scan it within about 60 seconds.
The first scan pairs the account. Delete any copies afterwards. If only some recipients received a
message, check the chat before sending again.

Bluesky posts are public. Mastodon applies your account’s default visibility. Discord posts as the webhook.
When a post is marked **Unklar**, check the destination before trying again to avoid posting twice.

## Build it yourself

You need Linux, JDK 21, the Android SDK with NDK, Go, Rust and the tools that Signal's library asks for. `scripts/env.sh`
expects JDK and SDK under `~/.local/share/android`; set `JAVA_HOME` and `ANDROID_HOME` for other places.

```sh
scripts/check.sh                          # Go tests, licence list, Android tests, lint, debug build
scripts/build-gocore.sh                   # Go part as app/libs/gocore.aar
scripts/gradle.sh :app:assembleRelease    # unsigned without a keystore.properties
```

[docs/concept.md](docs/concept.md) describes the architecture, what is stored where and how each service is reached.
[docs/signal.md](docs/signal.md) covers Signal.

## Problems and security

Report bugs and ideas as an [issue](https://github.com/Adrixan/multiposter/issues). Leave out phone numbers, group names,
codes and screenshots of private chats. Report security problems through a
[private advisory](https://github.com/Adrixan/multiposter/security/advisories/new). [CHANGELOG.md](CHANGELOG.md) lists
what changed in each version.

## Licence

Copyright (C) 2026 Peter Aufner. Multiposter is free software under the
[GNU Affero General Public License, version 3](LICENSE). The libraries for WhatsApp and Signal require a licence of this
kind. The app lists all bundled projects with their licences under **Einstellungen › Open-Source-Lizenzen**
([file](app/src/main/assets/licenses.txt)).
