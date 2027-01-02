# Changelog

## 0.6.8 (2027-01-02)
- X requests now send the web client's browser User-Agent, `Sec-Fetch-*`, `Accept`, `Accept-Language`,
  `X-Twitter-Client-Language`, `X-Client-UUID`, `X-Twitter-Client-DeviceID`, `X-Twitter-Client-User-ID`,
  and `Referer: https://x.com/compose/post` on `CreateTweet`, include `"tagged_users": []` in
  `media_entities`, and absorb rotated `ct0` cookies across requests. `x-client-transaction-id` stays
  unimplemented by design.
- X publication replies now recognize wrapped `result.tweet` payloads and `legacy.id_str` while keeping
  conflicting IDs uncertain (`publish id_mismatch`). Missing-post replies now distinguish safe structural
  codes (`publish no_data`, `publish no_create`, `publish no_result`, `publish unavailable`,
  `publish tombstone`, `publish no_post`) without exposing server text.
- Existing X links stay valid; updating the app does not resend anything. Offline tests cover the web
  protocol headers, rotated `ct0` persistence and reply shapes. Live posting against a real X account
  remains unverified.

## 0.6.7 (2027-01-01)
- Instagram could show `prepare 200 logged_out` after a successful sign-in. Multiposter now checks the
  Instagram sign-in flag for the current user. A zero in Meta’s shared user ID field can coexist with
  an active Instagram session.
- Keep your linked account. That error stopped the attempt before upload. If the photo is still missing,
  send it to Instagram alone. Updating the app does not resend anything.
- Offline tests cover session refresh, a single confirmed photo post and stops for signed-out sessions
  and security checks. Posting with a live account remains unverified.

## 0.6.6 (2027-01-01)
- Fixed: Instagram web publication omitted the website's fetch headers, browser User-Agent, page token
  (`fb_dtsg`), matching `jazoest` checksum and revision headers, causing `/api/v1/media/configure/` to answer
  with an HTML page (`publish 200 html`) even after refreshing the session.
- Multiposter now loads Instagram's home page before uploading to fetch the current page tokens, absorb rotated
  session cookies and stop early on a login redirect or challenge before any photo upload.
- Instagram photo uploads now match the website's `image/jpeg` content type, provenance metadata and fetch
  headers, and sign-in/verification preserve the optional `datr` device cookie when shared by both hosts.
- Existing Instagram links stay valid. Tested offline against simulated Instagram web enforcement; live posting
  remains subject to Instagram's own checks.

## 0.6.5 (2027-01-01)
- When Instagram asks for verification during a send, wait for the other destinations to finish. Tap
  **Instagram-Konto prüfen** under the affected account. Complete any check on Instagram’s page, return to its
  home feed and tap **Sitzung übernehmen**. Your recipient lists and Facebook choice stay intact.
- A generic web page could trigger a false security warning. Multiposter now marks an HTML reply to publication
  as **Unklar** (`publish 200 html`). Check your profile before retrying. Verification never resends your photo.
- Tested with simulated accounts. Instagram decides which checks it offers and whether it accepts a post.

## 0.6.4 (2026-12-31)
- X could report `publish no_photo` for a successful post. Multiposter now checks the uploaded photo ID in both
  reply formats. Check your profile before retrying an earlier post.
- Instagram sign-in now waits for the feed or the save-login prompt so you can finish a security check on the page.
  Multiposter keeps Instagram’s device cookies with the linked account when available.
- **Sign in to Instagram again** under **Einstellungen › Instagram › Verwalten** to update the saved session.
  Choose the same profile and Facebook setting. Instagram may still ask you to verify your account.
- Tested with simulated services. No automatic retries.

## 0.6.3 (2026-12-30)
- Fixed: Pinterest posts ended with an error while Pinterest was still processing the photo. The app now waits up to a
  minute for it.
- Fixed: Instagram took the photo but refused the post. The app now publishes the way the Instagram website does.
- New: Instagram shows only photos between 3:4 and 1.91:1. Taller or wider photos get white bars there, nothing is cut
  off.
- New: a failed post to X, Threads, Pinterest or Instagram names the error code of the service, for example
  `Fehlercode: publish 404`. A clear refusal now counts as "Nicht gesendet" instead of "Unklar".
- New: **Mit der App von … posten** below such a failed post opens the app of the service with photo and text. You
  finish the post there. X may refuse automatic posts in general, so this can be the only way for X.

## 0.6.2 (2026-12-29)
- Fixed: X reported "Die Plattform hat die Anfrage abgelehnt" after a sign-in that had worked. The app asked X for the
  account name at an address that no longer exists.
- Fixed: photo posts to X use the current form of X's request.
- Fixed: if Threads or Instagram takes no more requests from your internet connection, the app now says so, instead of
  the browser's page with `ERR_HTTP_RESPONSE_CODE_FAILURE`.
- Fixed: the answer to a cookie banner stays valid if you close the sign-in and open it again. After a sign-in the app
  still deletes everything the page stored.
- New: a hint above the page if the service ignores a button, for example in the cookie banner.

## 0.6.1 (2026-12-29)
First public release.

- Fixed: the sign-in pages of X, Threads and Instagram stayed black or could not be used on a phone. They now fill the
  screen.
- New: **Neu laden** reloads a sign-in page.
- New: a short explanation of the extra step in the Threads sign-in.
- New: the app shows its own licence and a link to the source under **Einstellungen › Open-Source-Lizenzen**.
- Licence: GNU AGPL, version 3.
