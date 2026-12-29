#!/usr/bin/env bash
# All local checks: Go tests and vet, Android unit tests, lint, detekt, ktlint and the debug build.
# The Android part first builds app/libs/gocore.aar (scripts/build-gocore.sh), since the app links the bridge.
# Usage: scripts/check.sh [--android-only|--go-only]
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
mode="${1:-all}"
if [[ "$mode" != "--android-only" ]]; then
  scripts/build-libsignal.sh host
  CGO_LDFLAGS="-L$(scripts/build-libsignal.sh host --print-dir) ${CGO_LDFLAGS:-}"
  (export CGO_LDFLAGS && cd gocore && go vet ./... && go test ./...)
fi
if [[ "$mode" != "--go-only" ]]; then
  scripts/licenses.py --check
  shellcheck -x scripts/*.sh
  scripts/build-gocore.sh
  scripts/gradle.sh --console=plain :app:testDebugUnitTest :app:lintDebug detekt ktlintCheck :app:assembleDebug
fi
echo "All checks passed."
