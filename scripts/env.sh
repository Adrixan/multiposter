# shellcheck shell=bash
# Toolchain environment for the scripts (sourced, not executed). JDK 21 and the Android SDK from the
# Ansible role android_build under ~/.local/share/android; set per repo, never globally.
export JAVA_HOME="${JAVA_HOME:-$HOME/.local/share/android/jdk-21}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/.local/share/android/sdk}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH"
# Several agents share the machine (4 cores, 7 GB): one Gradle build and one emulator at a time.
export CMP_GRADLE_LOCK="${CMP_GRADLE_LOCK:-$HOME/.local/share/android/gradle.lock}"
export CMP_EMULATOR_LOCK="${CMP_EMULATOR_LOCK:-$HOME/.local/share/android/emulator.lock}"
tf_build_tools() {
  find "$ANDROID_HOME/build-tools" -mindepth 1 -maxdepth 1 -type d 2>/dev/null | sort -V | tail -1
}
