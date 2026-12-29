#!/usr/bin/env python3
"""Build the WaterdogPE plugin jar from compiled classes (standard library only).

    python3 tools/mkjar.py --version 0.1.0 --classes build/waterdog/classes \
        --native linux-x86_64=build/waterdog/delta-core-linux --native windows-x86_64=... --out dist

The resources in waterdog/resources go in as they are, with @VERSION@ filled in; each --native
(and --helper) file goes into native/<platform>/ under the name the plugin looks for. The result is
deterministic for the same inputs (fixed timestamps, sorted entries).
"""

from __future__ import annotations

import argparse
import os
import zipfile
from pathlib import Path

STAMP = (2020, 1, 1, 0, 0, 0)


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--version", required=True)
    ap.add_argument("--classes", required=True)
    ap.add_argument("--resources", default="waterdog/resources")
    ap.add_argument("--native", action="append", default=[], help="platform=core binary")
    ap.add_argument("--helper", action="append", default=[], help="platform=delta-jsonui binary")
    ap.add_argument("--out", default="dist")
    a = ap.parse_args()

    files: dict[str, bytes] = {"META-INF/MANIFEST.MF": b"Manifest-Version: 1.0\r\nCreated-By: delta-mkjar\r\n\r\n"}
    for p in sorted(Path(a.classes).rglob("*.class")):
        files[p.relative_to(a.classes).as_posix()] = p.read_bytes()
    for p in sorted(Path(a.resources).iterdir()):
        files[p.name] = p.read_bytes().replace(b"\r\n", b"\n").replace(b"@VERSION@", a.version.encode())
    for given, name in ((a.native, "delta-core"), (a.helper, "delta-jsonui")):
        for item in given:
            platform, _, path = item.partition("=")
            exe = ".exe" if platform.startswith("windows") else ""
            files[f"native/{platform}/{name}{exe}"] = Path(path).read_bytes()

    os.makedirs(a.out, exist_ok=True)
    out = Path(a.out) / f"delta-waterdog-{a.version}.jar"
    with zipfile.ZipFile(out, "w") as z:
        for k in ["META-INF/MANIFEST.MF"] + sorted(k for k in files if k != "META-INF/MANIFEST.MF"):
            zi = zipfile.ZipInfo(k, STAMP)
            zi.external_attr = 0o644 << 16
            zi.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(zi, files[k])
    print(out)


if __name__ == "__main__":
    main()
