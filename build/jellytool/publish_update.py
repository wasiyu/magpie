#!/usr/bin/env python3
"""Prepare a Jellytool update for hosting: the two signed, notarized macOS
disk images and the `latest.json` feed that points at them.

Nothing is uploaded. The script writes a folder (`--output`) and prints the
order to upload it in: the disk images first, `latest.json` last, so a feed
never names a file that isn't there yet.

    python3 build/jellytool/publish_update.py --version 0.1.7 \
      --arm64 Jellytool-macOS-Apple-Silicon.dmg --amd64 Jellytool-macOS-Intel.dmg \
      --base-url https://jellytool-release.oss-cn-shanghai.aliyuncs.com/jellytool \
      --notes-file notes.md --output /new/folder

The feed's address is built into the app (`package-multi.py --update-feed
<base-url>/latest.json`), so it is the same for every release.
"""

import argparse
import hashlib
import json
import platform
import re
import shutil
import subprocess
import sys
from pathlib import Path
from urllib.parse import urlsplit

VERSION_RE = re.compile(r"^\d+\.\d+\.\d+$")
# arch -> the key internal/update's JellytoolAsset() looks for
ASSET_KEYS = {"arm64": "Jellytool-darwin-arm64.dmg", "amd64": "Jellytool-darwin-amd64.dmg"}
DEFAULT_PAGE = "https://www.jellytoken.com/"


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


def build(version, images, base_url, notes, page, output, verify=True):
    """images maps "arm64"/"amd64" to a DMG path; returns the feed written."""
    if not VERSION_RE.match(version):
        raise ValueError(f"version must look like 0.1.7: {version}")
    if sorted(images) != sorted(ASSET_KEYS):
        raise ValueError("both the arm64 and the amd64 disk image are needed: a missing one leaves that Mac with no update")
    base_url, page = https_url(base_url, "base-url"), https_url(page, "page-url")
    output = Path(output)
    if output.exists():
        raise ValueError(f"{output} exists; give a new folder")
    teams = set()
    assets = {}
    for arch, source in images.items():
        source = Path(source)
        if source.suffix != ".dmg" or not source.is_file():
            raise ValueError(f"not a .dmg file: {source}")
        if verify:
            teams.add(verify_dmg(source))
        name = f"Jellytool-{version}-darwin-{arch}.dmg"
        assets[ASSET_KEYS[arch]] = {"url": f"{base_url}/{name}", "size": source.stat().st_size, "sha256": sha256_of(source), "_file": (source, name)}
    if len(teams) > 1:
        raise RuntimeError(f"the two images are signed by different teams: {sorted(teams)}")
    output.mkdir(parents=True)
    for asset in assets.values():
        source, name = asset.pop("_file")
        shutil.copyfile(source, output / name)
    feed = {"product": "jellytool", "version": version, "notes": notes, "url": page, "assets": assets}
    (output / "latest.json").write_text(json.dumps(feed, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return feed


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--version", required=True, help="release version, such as 0.1.7")
    parser.add_argument("--arm64", type=Path, required=True, help="the Apple Silicon DMG")
    parser.add_argument("--amd64", type=Path, required=True, help="the Intel DMG")
    parser.add_argument("--base-url", required=True, help="HTTPS folder the files are hosted in, no trailing file name")
    parser.add_argument("--page-url", default=DEFAULT_PAGE, help="the release page the app opens when it can't download")
    parser.add_argument("--notes-file", type=Path, help="Markdown release notes; <!-- lang:zh --> splits languages")
    parser.add_argument("--output", type=Path, required=True, help="new folder for the files to upload")
    parser.add_argument("--skip-verify", action="store_true", help="don't check the signatures (a local test only)")
    args = parser.parse_args(argv)
    notes = args.notes_file.read_text(encoding="utf-8") if args.notes_file else ""
    try:
        feed = build(args.version, {"arm64": args.arm64, "amd64": args.amd64}, args.base_url, notes, args.page_url,
                     args.output, verify=not args.skip_verify)
    except (ValueError, RuntimeError, subprocess.CalledProcessError) as error:
        print(f"error: {error}", file=sys.stderr)
        return 1
    print(f"Prepared {feed['version']} in {args.output}. Upload in this order:")
    for name in sorted(p.name for p in args.output.glob("*.dmg")):
        print(f"  1. {name}")
    print("  2. latest.json   (last; set Cache-Control: no-cache so the app sees it at once)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
