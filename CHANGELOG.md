# Changelog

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
