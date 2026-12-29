#!/usr/bin/env bash
# Runs the Gradle wrapper under the shared Gradle lock. Usage: scripts/gradle.sh <tasks and options>
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=scripts/env.sh
source "$root/scripts/env.sh"
if [[ "${1:-}" == "--help" || $# -eq 0 ]]; then
  echo "Usage: scripts/gradle.sh <Gradle tasks> (runs ./gradlew under the lock $CMP_GRADLE_LOCK)"
  exit 0
fi
mkdir -p "$(dirname "$CMP_GRADLE_LOCK")"
cd "$root"
exec flock "$CMP_GRADLE_LOCK" ./gradlew "$@"
