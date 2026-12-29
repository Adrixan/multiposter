# Session handoff: Multiposter

This repository starts with version 0.6.1. Earlier versions were developed privately. Rules and decisions are in
`AGENTS.md`, the design is in `docs/concept.md`, the changes per version are in `CHANGELOG.md`.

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
- Try the sign-in of X, Threads and Instagram with a real account on a phone and post one photo to each.
- Possible later: a built-in Telegram api_id pair cannot be published, so Telegram keeps its extra code step.
