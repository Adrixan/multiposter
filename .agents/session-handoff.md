# Session handoff: Multiposter

This repository starts with version 0.6.1. Earlier versions were developed privately. Rules and decisions are in
`AGENTS.md`, the design is in `docs/concept.md`, the changes per version are in `CHANGELOG.md`.

## 2027-01-02 | 0.6.8 (18)
- Investigated repeated `publish no_post` on X with no post created. Neither Multiposter's X path nor
  X's `CreateTweet` query ID (`XDnXQiTvqHPuGYj-cyt0dQ`) and 38 feature switches changed since 0.6.4.
- Aligned X requests with `gobird`, `OldTweetDeck` and `twikit` without imitating `x-client-transaction-id`:
  browser User-Agent, `Sec-Fetch-*`, `Accept`, `Accept-Language`, `X-Twitter-Client-Language`,
  `X-Client-UUID`, `X-Twitter-Client-DeviceID`, `X-Twitter-Client-User-ID`, composer `Referer` on
  `CreateTweet`, `"tagged_users": []` in `media_entities`, and absorbing rotated `ct0` cookies.
- Extended X post confirmation for wrapped `result.tweet` and `legacy.id_str` (flagging conflicts as
  `publish id_mismatch`) and split missing-post HTTP 200 replies into safe structural codes
  (`no_data`, `no_create`, `no_result`, `unavailable`, `tombstone`, `no_post`). Offline tests only;
  no live account used.

## 2027-01-01 | 0.6.7 (17)
- Reproduced `prepare 200 logged_out` after sign-in. The 0.6.6 test fixture assumed the Instagram ID
  appeared in USER_ID. A signed-in CurrentUserInitialData module can pair USER_ID zero with
  IS_INSTAGRAM_USER 1. Parse the fields together and ignore unrelated IDs and CSS references.
- Offline tests exercise a refreshed session through exactly one publication. A real logout, a challenge
  redirect or a missing page token still stops the send before upload. No live account used.

## 2027-01-01 | 0.6.6 (16)
- Diagnosed why Instagram posts still failed in 0.6.5 even after refreshing the session: 0.6.5 changed response
  handling and added in-app verification, but left the web upload and `/api/v1/media/configure/` requests
  incomplete compared to both reference implementations (`open-instagram-api` and `Matte`).
- Added Instagram web page bootstrap (`GET https://www.instagram.com/`) before upload to fetch `fb_dtsg`,
  compute `jazoest` from `fb_dtsg` (instead of `csrftoken`), read `server_revision` (`X-Instagram-AJAX`) and
  `x-ig-set-www-claim`, absorb rotated cookies (`csrftoken`, `mid`, `ig_did`, `datr`), and catch login or
  challenge redirects before uploading.
- Updated Instagram web upload/publish requests with browser `User-Agent`, `Sec-Fetch-*` headers, `image/jpeg`
  upload content type, `provenance_metadata`, `X-IG-WWW-Claim`, `X-Web-Session-ID`, `X-IG-Max-Touch-Points`,
  and `for (;;);` / `require_login` / `1357001` response handling. Added optional `datr` cookie retention and
  `CookieManager.flush()` in verification.
- Verified with offline simulated enforcement tests; live posting against a real Instagram account remains
  the maintainer's verification step.

## 2027-01-01 | 0.6.5 (15)
- Re-linking could not resume a check issued during publication. The failed row now opens a restricted Instagram
  page with the affected session. A confirmed refresh preserves the audience and requires the same account.
- Reproduced a false challenge on HTML mentioning a script name. HTML at publication stays uncertain.
  Keep the existing retry confirmation. No captured replies or live accounts used.
- UI review kept the existing Material controls and spacing. The action belongs with the affected profile.
  Show the account and the next step above the page, with no automatic completion from preloaded cookies.

## 2026-12-31 | 0.6.4 (14)
- Pinterest worked with 0.6.3. X reached publication and returned a parseable reply. The earlier 404 hypothesis
  does not explain this case. A simulated reply with the photo in `media_entities2` reproduced `publish no_photo`.
  Check the post and photo IDs in both formats and keep mismatches uncertain. Never send a second post.
- Instagram sign-in previously ended on stable cookies even during verification. Wait for the feed or save-login
  page and retain the two optional device cookies shared by the Instagram hosts. Existing links remain valid.
  Sign in again to refresh the session. A service challenge still stops the send.
- Tests use simulated sessions. The actual X reply and the trigger for Instagram’s check are unknown.

## 2026-12-30 | 0.6.3 (13): failed posts
- Reported with 0.6.2: posts to Instagram, X and Pinterest failed. The photo was on neither the Instagram nor the X profile.
- Pinterest: the app stopped at the first "still processing" answer. It now polls for up to a minute.
- Instagram: photo and post now use the website's requests, as Threads already did. White bars for unusual formats.
- X: the failure matches the known 404 for a missing `x-client-transaction-id`. That is an inference; the new error code
  will show it. The app does not imitate the signature. The user can finish the post in the X app.
- The co-post fields for Facebook are unverified with the website's request.
- Not checked: a real post. All tests use simulated services.

## 2026-12-29 | 0.6.2 (12): refused sign-ins
- Reported with 0.6.1: Threads showed `net::ERR_HTTP_RESPONSE_CODE_FAILURE`, the cookie banner of Instagram could not be
  closed, X ended with "Die Plattform hat die Anfrage abgelehnt" after the sign-in.
- X: the account check called an address without the API version, which answers 404 to everybody. Now
  `/i/api/1.1/account/verify_credentials.json`; a made-up session gets a proper 401 there. The CreateTweet ID and its
  feature switches are renewed as well. Their validity cannot be tested without an account.
- Threads and Instagram: Meta answered one test connection with an empty 429. That gives exactly the reported error page,
  and a 429 for the banner's request leaves the banner open. That the reporting phone got the same answer is an inference.
  The app cannot lift such a limit. It explains it now and keeps the banner's answer between visits.
- Checked in the emulator with the real public pages: all four services reach their fields; simulated 429 for the page and
  for the banner; retry; the banner stays closed after reopening; an invented leftover session is wiped.
- Not checked: a real sign-in and a real post. X may refuse the post, because its web client also sends a computed request
  signature (`x-client-transaction-id`) that this app does not imitate on purpose.

## 2026-12-29 | First public release, 0.6.1 (11)
- Reported: the sign-in pages of X, Threads and Instagram showed a black or unusable page on a phone, Pinterest worked.
- Cause: the WebView in `ui/SignInPage.kt` had no layout parameters. Compose then uses WRAP_CONTENT and Android gives
  the page a window height of 0. Pages that fill the window collapse, pages that scroll (Pinterest) work.
- Fix: `MATCH_PARENT` for both sides. The sign-in page also has a reload button now and handles the keyboard once.
- Checked with the public sign-in pages in a phone-sized browser: at a height near 0 X and Instagram are blank and
  Threads is unusable, at a normal height all three show their fields. In the emulator a page of the same kind was
  black before and complete after the fix, including typing with the keyboard and a simulated sign-in to the end.
- Threads first asks for the kind of account. No address skips that screen, so the app explains the step.
- Not checked: a sign-in with a real account. Agents never use real accounts.
- Tests and emulator checks use fake messengers, because the arm64 Go library does not start in an x86 emulator.

## Next
- Maintainer verification on 0.6.8: keep the existing X account and try a fresh photo to X. If X still
  refuses or drops the post without `x-client-transaction-id`, record the exact `Fehlercode:` (for
  example `publish no_result` or `publish unavailable`) so we know the exact reply shape.
- Possible later: a built-in Telegram api_id pair cannot be published, so Telegram keeps its extra code step.
