#!/usr/bin/env python3
"""Prepare a Jellytool update for hosting: the macOS disk images, Windows installers
and the `latest.json` feed that points at them.

Nothing is uploaded. The script writes a folder (`--output`) and prints the
order to upload it in: the four installers first, `latest.json` last, so a feed
never names a file that isn't there yet.

    python3 build/jellytool/publish_update.py --version 0.1.7 \
      --arm64 Jellytool-macOS-Apple-Silicon.dmg --amd64 Jellytool-macOS-Intel.dmg \
      --windows-x64 Jellytool-Windows-x64-Setup.exe --windows-arm64 Jellytool-Windows-ARM64-Setup.exe \
      --base-url https://yj-airt-prod.oss-cn-shanghai.aliyuncs.com/jellytool \
      --notes-file notes.md --output /new/folder

The feed's address is built into the app (`package-multi.py --update-feed
<base-url>/latest.json`), so it is the same for every release.
"""

import argparse
import hashlib
import json
import platform
import re
import runpy
import shutil
import subprocess
import sys
from pathlib import Path
from urllib.parse import urlsplit

VERSION_RE = re.compile(r"^\d+\.\d+\.\d+$")
TARGETS = ("darwin/arm64", "darwin/amd64", "windows/amd64", "windows/arm64")
package_name = runpy.run_path(str(Path(__file__).with_name("package-multi.py")))["package_name"]
DEFAULT_PAGE = "https://www.jellytoken.com/"
# The names 0.2.3 looks its disk image up by, before the feed used the
# installers' own names. Drop them (--no-legacy-names) once no 0.2.3 is in use.
LEGACY_MAC_NAMES = {"darwin/arm64": "Jellytool-darwin-arm64.dmg", "darwin/amd64": "Jellytool-darwin-amd64.dmg"}


def https_url(value, what):
    parts = urlsplit(value)
    if parts.scheme != "https" or not parts.hostname or parts.username or parts.password or parts.fragment or parts.query \
            or re.search(r"""[\s'"\\]""", value):
        raise ValueError(f"{what} must be an HTTPS URL without credentials, a query or a fragment: {value}")
    return value.rstrip("/")


def sha256_of(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def verify_dmg(path):
    """The checks AGENTS.md asks of a DMG that is handed out. The app takes
    an update only when its Team ID is the running app's, and opens it
    through Gatekeeper, so an unsigned or un-notarized image would be
    downloaded by every user and then refused."""
    if platform.system() != "darwin" and platform.system() != "Darwin":
        raise RuntimeError("signatures can only be checked on a Mac; pass --skip-verify to publish unchecked")
    subprocess.run(["codesign", "--verify", "--strict", str(path)], check=True)
    info = subprocess.run(["codesign", "-dv", str(path)], capture_output=True, text=True).stderr
    team = re.search(r"^TeamIdentifier=(\S+)", info, re.M)
    if not team or team.group(1) == "not":
        raise RuntimeError(f"{path.name} has no Developer ID team: it is not signed")
    subprocess.run(["spctl", "-a", "-t", "open", "--context", "context:primary-signature", "-v", str(path)], check=True)
    subprocess.run(["xcrun", "stapler", "validate", str(path)], check=True)
    return team.group(1)


def build(version, images, base_url, notes, page, output, verify=True, legacy_names=True):
    """Map each OS/architecture target to its installer and write the release feed."""
    if not VERSION_RE.match(version):
        raise ValueError(f"version must look like 0.1.7: {version}")
    if set(images) != set(TARGETS):
        raise ValueError("provide all four installers for macOS and Windows (x64 and ARM64)")
    base_url, page = https_url(base_url, "base-url"), https_url(page, "page-url")
    output = Path(output)
    if output.exists():
        raise ValueError(f"{output} exists; give a new folder")
    teams = set()
    assets = {}
    for target, source in images.items():
        mac = target.startswith("darwin/")
        suffix = ".dmg" if mac else ".exe"
        source = Path(source)
        if source.suffix != suffix or not source.is_file() or not source.stat().st_size:
            raise ValueError(f"expected a nonempty {suffix} for {target}: {source}")
        if mac and verify:
            teams.add(verify_dmg(source))
        name = package_name(target) + (".dmg" if mac else "-Setup.exe")
        # The app looks its installer up by the file's own name (update.JellytoolAsset).
        assets[name] = {"url": f"{base_url}/{version}/{name}", "size": source.stat().st_size, "sha256": sha256_of(source), "_file": (source, name)}
    if len(teams) > 1:
        raise RuntimeError(f"the two images are signed by different teams: {sorted(teams)}")
    output.mkdir(parents=True)
    release_dir = output / version
    release_dir.mkdir()
    for asset in assets.values():
        source, name = asset.pop("_file")
        shutil.copyfile(source, release_dir / name)
    if legacy_names:
        # 0.2.3 looks its disk image up as Jellytool-darwin-<arch>.dmg: the same
        # entries under those names let it find this release.
        for target, old in LEGACY_MAC_NAMES.items():
            assets[old] = dict(assets[package_name(target) + ".dmg"])
    feed = {"product": "jellytool", "version": version, "notes": notes, "url": page, "assets": assets}
    (output / "latest.json").write_text(json.dumps(feed, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return feed


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--version", required=True, help="release version, such as 0.1.7")
    parser.add_argument("--arm64", type=Path, required=True, help="the Apple Silicon DMG")
    parser.add_argument("--amd64", type=Path, required=True, help="the Intel DMG")
    parser.add_argument("--windows-x64", type=Path, required=True, help="the Windows x64 setup EXE")
    parser.add_argument("--windows-arm64", type=Path, required=True, help="the Windows ARM64 setup EXE")
    parser.add_argument("--base-url", required=True, help="HTTPS folder the files are hosted in, no trailing file name")
    parser.add_argument("--page-url", default=DEFAULT_PAGE, help="the release page the app opens when it can't download")
    parser.add_argument("--notes-file", type=Path, help="Markdown release notes; <!-- lang:zh --> splits languages")
    parser.add_argument("--output", type=Path, required=True, help="new folder for the files to upload")
    parser.add_argument("--skip-verify", action="store_true", help="don't check the signatures (a local test only)")
    parser.add_argument("--no-legacy-names", action="store_true",
                        help="leave out the Jellytool-darwin-<arch>.dmg names 0.2.3 looks for, once no 0.2.3 is in use")
    args = parser.parse_args(argv)
    notes = args.notes_file.read_text(encoding="utf-8") if args.notes_file else ""
    try:
        images = {"darwin/arm64": args.arm64, "darwin/amd64": args.amd64,
                  "windows/amd64": args.windows_x64, "windows/arm64": args.windows_arm64}
        feed = build(args.version, images, args.base_url, notes, args.page_url,
                     args.output, verify=not args.skip_verify, legacy_names=not args.no_legacy_names)
    except (ValueError, RuntimeError, subprocess.CalledProcessError) as error:
        print(f"error: {error}", file=sys.stderr)
        return 1
    print(f"Prepared {feed['version']} in {args.output}. Upload in this order:")
    for name in sorted(p.relative_to(args.output) for p in (args.output / args.version).iterdir()):
        print(f"  1. {name}")
    print("  2. latest.json   (last; set Cache-Control: no-cache so the app sees it at once)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
