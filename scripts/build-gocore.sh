#!/usr/bin/env bash
# Builds app/libs/gocore.aar from gocore/bridge with gomobile (arm64 only: the app runs on a phone).
# gomobile and gobind come from the tool directive in gocore/go.mod, so their version is tracked in git.
# Signal's native library comes from scripts/build-libsignal.sh (a long build, only when its version changes).
# Needs Go, the Android SDK from scripts/env.sh and the NDK under $ANDROID_HOME/ndk.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=scripts/env.sh
source "$root/scripts/env.sh"

: "${ANDROID_HOME:?ANDROID_HOME is not set (scripts/env.sh)}"
if [[ -z "${ANDROID_NDK_HOME:-}" ]]; then
  ndk="$(find "$ANDROID_HOME/ndk" -mindepth 1 -maxdepth 1 -type d 2>/dev/null | sort -V | tail -n 1)"
  [[ -n "$ndk" ]] || { echo "build-gocore: no NDK under $ANDROID_HOME/ndk" >&2; exit 1; }
  export ANDROID_NDK_HOME="$ndk"
fi

tools="$root/build/gotools"
mkdir -p "$tools" "$root/app/libs"
cd "$root/gocore"
GOBIN="$tools" go install tool
export PATH="$tools:$PATH"

out="$root/app/libs/gocore.aar"
tmp="$(mktemp -d "$root/build/gocore.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

"$root/scripts/build-libsignal.sh" android
CGO_LDFLAGS="-L$("$root/scripts/build-libsignal.sh" android --print-dir) ${CGO_LDFLAGS:-}"
export CGO_LDFLAGS

# grpcnotrace: gRPC's trace page needs html/template, which stops the linker from dropping unused code (3x the size).
gomobile bind \
  -tags grpcnotrace \
  -target=android/arm64 \
  -androidapi 30 \
  -javapkg org.aufner.multiposter.gocore \
  -trimpath \
  -ldflags "-s -w" \
  -o "$tmp/gocore.aar" \
  ./bridge

mv "$tmp/gocore.aar" "$out"
echo "build-gocore: wrote ${out#"$root"/} ($(du -h "$out" | cut -f1))"
