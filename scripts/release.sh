#!/usr/bin/env bash
# Publishes the version in app/build.gradle.kts as a GitHub release: signed APK plus SHA256SUMS.
# Runs only from a clean main that equals origin/main, so that the source of every APK is public.
# Needs keystore.properties (see AGENTS.md), gh with write access and the tools of scripts/env.sh.
# Usage: scripts/release.sh [--dry-run]   (--dry-run builds and checks, but creates no tag and no release)
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
# shellcheck source=scripts/env.sh
source scripts/env.sh
certificate=ed8929b0aecfd1bdd41de42f09b48a84048b67aacdb91b39f3f3edcdda2cbfc2
repository=Adrixan/multiposter

fail() { echo "release: $*" >&2; exit 1; }

version="$(sed -n 's/^ *versionName = "\(.*\)"$/\1/p' app/build.gradle.kts)"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "no version found"
tag="v$version"
notes="$(awk -v head="## $version " 'index($0, head) == 1 { on = 1; next } /^## / { on = 0 } on' CHANGELOG.md)"
[[ -n "${notes//[[:space:]]/}" ]] || fail "CHANGELOG.md has no entry for $version"
[[ -f keystore.properties ]] || fail "no keystore.properties, the APK would be unsigned"

if [[ "${1:-}" != "--dry-run" ]]; then
  [[ "$(git branch --show-current)" == main ]] || fail "not on main"
  [[ -z "$(git status --porcelain)" ]] || fail "the working tree has changes"
  git fetch --quiet --tags origin
  [[ "$(git rev-parse HEAD)" == "$(git rev-parse origin/main)" ]] || fail "main is not pushed"
  if git rev-parse --quiet --verify "refs/tags/$tag" >/dev/null; then fail "$tag exists already"; fi
fi

scripts/build-gocore.sh
scripts/gradle.sh --console=plain :app:lintRelease :app:assembleRelease
scripts/gradle.sh --stop >/dev/null

out="$root/build/release"
rm -rf "$out"
mkdir -p "$out"
apk="multiposter-$version.apk"
cp app/build/outputs/apk/release/app-release.apk "$out/$apk"
signed_by="$("$(tf_build_tools)/apksigner" verify --print-certs "$out/$apk" | sed -n 's/^.*certificate SHA-256 digest: //p')"
[[ "$signed_by" == "$certificate" ]] || fail "wrong or missing signature"
(cd "$out" && sha256sum "$apk" > SHA256SUMS)
echo "Built $out/$apk"
[[ "${1:-}" != "--dry-run" ]] || exit 0

git tag -a "$tag" -m "Multiposter $version"
git push origin "$tag"
gh release create "$tag" --repo "$repository" --verify-tag --title "Multiposter $version" --notes "$notes" \
  "$out/$apk" "$out/SHA256SUMS"
