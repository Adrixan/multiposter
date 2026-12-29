#!/usr/bin/env python3
"""Writes app/src/main/assets/licenses.txt: every bundled project with its licence text.

Run it after a dependency change (needs network for the libsignal list): scripts/licenses.py
scripts/licenses.py --check fails when a bundled Go module or Android library is missing (offline).
A licence or Android group nobody has reviewed stops the run. Sections are separated by a form feed,
their first line is the title.
"""

import os
import re
import subprocess
import sys
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ASSET = ROOT / "app/src/main/assets/licenses.txt"
PORTS = ROOT / "gocore/unofficial/LICENSES.txt"
# Reviewed 2026-12-29: commercial use is allowed by all of them. The GNU licences require the source of the whole app.
REVIEWED = {
    "GNU AFFERO GENERAL PUBLIC LICENSE": "AGPL-3.0",
    "GNU GENERAL PUBLIC LICENSE": "GPL-3.0",
    "Mozilla Public License": "MPL-2.0",
    "Apache License": "Apache-2.0",
    "Redistribution and use in source": "BSD",
    "Permission is hereby granted, free of charge": "MIT",
    "Permission to use, copy, modify": "ISC",
}
COPYLEFT = ("AGPL-3.0", "GPL-3.0", "MPL-2.0")
# Groups whose POMs name the Apache License 2.0.
APACHE_GROUPS = (
    "androidx.", "com.google.accompanist", "com.google.guava", "com.google.zxing", "com.squareup.okio",
    "io.coil-kt.coil3", "org.jetbrains", "org.jspecify",
)


def go_modules():
    env = {**os.environ, "GOOS": "android", "GOARCH": "arm64", "CGO_ENABLED": "1"}
    form = "{{with .Module}}{{if not .Main}}{{with .Replace}}{{.Path}}|{{.Version}}|{{.Dir}}{{else}}" \
        "{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}{{end}}"
    out = subprocess.run(["go", "list", "-deps", "-f", form, "./bridge"], cwd=ROOT / "gocore", env=env,
                         check=True, capture_output=True, text=True).stdout
    return sorted({tuple(line.split("|")) for line in out.splitlines() if line})


def android_libraries():
    lines = (ROOT / "app/gradle.lockfile").read_text().splitlines()
    found = [line.split("=")[0] for line in lines if "releaseRuntimeClasspath" in line]
    unknown = [name for name in found if not name.startswith(APACHE_GROUPS)]
    if unknown:
        sys.exit(f"licenses: review these Android libraries first: {unknown}")
    return found


def license_files(folder):
    names = re.compile(r"(licen[sc]e|copying|notice|patents)(?!-logo)", re.I)
    return sorted(p for p in Path(folder).iterdir() if p.is_file() and names.match(p.name))


def kind_of(name, text):
    for phrase, kind in REVIEWED.items():
        if phrase in text:
            return kind
    sys.exit(f"licenses: review the licence of {name} first")


def go_sections(modules):
    texts = {}
    for path, version, folder in modules:
        text = "\n\n".join(p.read_text(errors="replace").strip("\n") for p in license_files(folder))
        # The first file is the module's own licence, the others cover parts it includes.
        kind = kind_of(path, license_files(folder)[0].read_text(errors="replace"))
        texts.setdefault((kind, text), []).append(f"{path} {version}")
    sections = [(kind, names, text) for (kind, text), names in texts.items()]
    sections.sort(key=lambda s: (COPYLEFT.index(s[0]) if s[0] in COPYLEFT else 9, s[1]))
    return [f"{', '.join(names)} ({kind})\n{text}" for kind, names, text in sections]


def signal_sections():
    script = (ROOT / "scripts/build-libsignal.sh").read_text()
    commit = re.search(r"^commit=(\w+)", script, re.M)[1]
    url = f"https://raw.githubusercontent.com/signalapp/libsignal/{commit}/acknowledgments/acknowledgments-android.md"
    with urllib.request.urlopen(url, timeout=30) as reply:
        parts = re.split(r"^## ", reply.read().decode(), flags=re.M)[1:]
    return [f"libsignal: {part.replace('```', '').strip()}" for part in parts]


def main():
    modules, libraries = go_modules(), android_libraries()
    if "--check" in sys.argv:
        known = ASSET.read_text()
        missing = [f"{p} {v}" for p, v, _ in modules if f"{p} {v}" not in known]
        missing += [name for name in libraries if name not in known]
        sys.exit(f"licenses: run scripts/licenses.py, missing: {missing}" if missing else 0)
    apache = next(t for t in (p.read_text() for _, _, d in modules for p in license_files(d))
                  if "Apache License" in t and "APPENDIX" in t)
    ports = PORTS.read_text().strip()
    sections = go_sections(modules)
    sections += ["Android, Jetpack Compose, Kotlin, Coil, Okio, ZXing (Apache-2.0)\n" + "\n".join(libraries) + "\n\n" + apache.strip("\n")]
    sections += [f"X, Threads, Pinterest, Instagram (MIT)\n{ports}"]
    sections += signal_sections()
    ASSET.write_text("\f".join(section.replace("\f", "") for section in sections) + "\n")
    print(f"licenses: {len(modules)} Go modules, {len(libraries)} Android libraries, {len(sections)} sections")


main()
