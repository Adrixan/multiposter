#!/usr/bin/env bash
# Builds Signal's native library (libsignal_ffi.a) that gocore/signal links, for the phone (arm64) and for Go tests
# on this machine (x86_64). Everything lives outside the repository in $MULTIPOSTER_SIGNAL_HOME; finished archives are
# kept per version, so this only works when the version changes (about 35 minutes per target, 4 GB of disk space).
# Usage: scripts/build-libsignal.sh [android|host|all] [--print-dir]
# The version must fit go.mau.fi/mautrix-signal in gocore/go.mod: see pkg/libsignalgo/version.go there.
set -euo pipefail

version=v0.109.3
commit=ed4fb2a9f2d5b531db2bc16ecf047533aad185f1
rust=1.98.1
rustup_sha=dd881cd289f588cae10e098b675fe77e2dc66cba7246a2ef2381f33a0f363c13
rustup_version=1.29.4
protoc=37.1
protoc_sha=46f17ec11a31c78aee697c1e588924b8a3c85d72ffbd10690f6b617a331e4bd8
cmake=4.5.1

root="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=scripts/env.sh
source "$root/scripts/env.sh"
home="${MULTIPOSTER_SIGNAL_HOME:-$HOME/.local/share/multiposter-libsignal}"
want="${1:-all}"
case "$want" in android | host | all) ;; *)
  echo "Usage: scripts/build-libsignal.sh [android|host|all] [--print-dir]" >&2
  exit 2
  ;;
esac
out() { echo "$home/$version/$1"; }
if [[ "${2:-}" == "--print-dir" ]]; then
  out "$want"
  exit 0
fi

fetch() { # url sha256 file
  curl -fsSL --proto '=https' --retry 3 -o "$3.part" "$1"
  echo "$2  $3.part" | sha256sum --check --quiet
  mv "$3.part" "$3"
}

setup() {
  mkdir -p "$home/dl"
  export RUSTUP_HOME="$home/rustup" CARGO_HOME="$home/cargo" PROTOC="$home/protoc/bin/protoc"
  export PATH="$CARGO_HOME/bin:$home/protoc/bin:$home/cmake/bin:$PATH"
  if [[ ! -x "$CARGO_HOME/bin/rustup" ]]; then
    fetch "https://static.rust-lang.org/rustup/archive/$rustup_version/x86_64-unknown-linux-gnu/rustup-init" \
      "$rustup_sha" "$home/dl/rustup-init"
    chmod 700 "$home/dl/rustup-init"
    "$home/dl/rustup-init" -y --no-modify-path --profile minimal --default-toolchain "$rust"
  fi
  rustup toolchain install "$rust" --profile minimal --target aarch64-linux-android
  if [[ "$("$PROTOC" --version 2>/dev/null || true)" != "libprotoc $protoc" ]]; then
    fetch "https://github.com/protocolbuffers/protobuf/releases/download/v$protoc/protoc-$protoc-linux-x86_64.zip" \
      "$protoc_sha" "$home/dl/protoc.zip"
    rm -rf "$home/protoc"
    unzip -q "$home/dl/protoc.zip" -d "$home/protoc"
  fi
  if [[ ! -x "$home/cmake/bin/cmake" ]]; then
    uv venv --quiet "$home/cmake"
    uv pip install --quiet --python "$home/cmake/bin/python" "cmake==$cmake"
  fi
  if [[ "$(git -C "$home/src" rev-parse HEAD 2>/dev/null)" != "$commit" ]]; then
    rm -rf "$home/src"
    git clone --quiet --depth 1 --branch "$version" https://github.com/signalapp/libsignal.git "$home/src"
    [[ "$(git -C "$home/src" rev-parse HEAD)" == "$commit" ]] || {
      echo "build-libsignal: tag $version does not point to the pinned commit" >&2
      exit 1
    }
  fi
}

# Size matters on the phone only; the host archive is built for a short build.
build() { # android|host
  local dir target=() archive="$home/src/target/release/libsignal_ffi.a"
  dir="$(out "$1")"
  if [[ -s "$dir/libsignal_ffi.a" ]]; then
    echo "build-libsignal: $dir is ready"
    return
  fi
  setup
  export CARGO_PROFILE_RELEASE_OPT_LEVEL=s CARGO_PROFILE_RELEASE_LTO=off CARGO_PROFILE_RELEASE_CODEGEN_UNITS=16
  if [[ "$1" == android ]]; then
    local ndk bin
    ndk="$(find "$ANDROID_HOME/ndk" -mindepth 1 -maxdepth 1 -type d | sort -V | tail -n 1)"
    [[ -n "$ndk" ]] || { echo "build-libsignal: no NDK under $ANDROID_HOME/ndk" >&2; exit 1; }
    bin="$ndk/toolchains/llvm/prebuilt/linux-x86_64/bin"
    export ANDROID_NDK_HOME="$ndk" ANDROID_NDK_ROOT="$ndk"
    export CC_aarch64_linux_android="$bin/aarch64-linux-android30-clang"
    export CXX_aarch64_linux_android="$bin/aarch64-linux-android30-clang++"
    export AR_aarch64_linux_android="$bin/llvm-ar"
    export CARGO_TARGET_AARCH64_LINUX_ANDROID_LINKER="$bin/aarch64-linux-android30-clang"
    export BINDGEN_EXTRA_CLANG_ARGS_aarch64_linux_android="--target=aarch64-linux-android30 --sysroot=$bin/../sysroot"
    export CARGO_PROFILE_RELEASE_LTO=thin CARGO_PROFILE_RELEASE_CODEGEN_UNITS=1
    target=(--target aarch64-linux-android)
    archive="$home/src/target/aarch64-linux-android/release/libsignal_ffi.a"
  fi
  # The shared lock keeps a Gradle build and this one from running out of memory together.
  mkdir -p "$(dirname "$CMP_GRADLE_LOCK")"
  (cd "$home/src" && flock "$CMP_GRADLE_LOCK" nice -n 15 cargo "+$rust" build --locked -j 2 -p libsignal-ffi --release \
    --features log/release_max_level_info "${target[@]}")
  install_archive "$1" "$archive"
}

install_archive() { # android|host file
  local dir
  dir="$(out "$1")"
  mkdir -p "$dir"
  if [[ "$1" == android ]]; then
    # mautrix-signal links -lstdc++, which the NDK turns into the shared C++ runtime. These linker scripts come first
    # in the search path and pull in the static one, so the app needs no extra libc++_shared.so.
    printf 'INPUT(-lc++_static -lc++abi)\n' | tee "$dir/libc++.a" >"$dir/libstdc++.a"
  fi
  install -m 600 "$2" "$dir/libsignal_ffi.a.part"
  mv "$dir/libsignal_ffi.a.part" "$dir/libsignal_ffi.a"
  echo "build-libsignal: wrote $dir/libsignal_ffi.a"
}

if [[ "$want" == all ]]; then
  build android
  build host
else
  build "$want"
fi
