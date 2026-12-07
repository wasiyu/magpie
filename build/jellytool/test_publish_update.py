import hashlib
import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location("publish_update", Path(__file__).with_name("publish_update.py"))
publish = importlib.util.module_from_spec(spec)
spec.loader.exec_module(publish)

BASE = "https://yj-airt-prod.oss-cn-shanghai.aliyuncs.com/jellytool"


class PublishUpdateTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        self.images = {}
        for target in publish.TARGETS:
            name = target.replace("/", "-") + (".exe" if target.startswith("windows/") else ".dmg")
            path = self.dir / name
            path.write_bytes(name.encode() * 100)
            self.images[target] = path

    def build(self, **overrides):
        args = dict(version="0.2.0", images=self.images, base_url=BASE, notes="- New\n<!-- lang:zh -->\n- 新", page="https://www.jellytoken.com/",
                    output=self.dir / "out", verify=False)
        args.update(overrides)
        return publish.build(**args)

    def test_feed_matches_what_the_app_reads(self):
        feed = self.build()
        on_disk = json.loads((self.dir / "out/latest.json").read_text(encoding="utf-8"))
        self.assertEqual(feed, on_disk)
        self.assertEqual(on_disk["product"], "jellytool")
        expected = {
            "darwin/arm64": "Jellytool-macOS-Apple-Silicon.dmg",
            "darwin/amd64": "Jellytool-macOS-Intel.dmg",
            "windows/amd64": "Jellytool-Windows-x64-Setup.exe",
            "windows/arm64": "Jellytool-Windows-ARM64-Setup.exe",
        }
        # each installer under its own file name, and the two Mac names 0.2.3 looks for
        self.assertEqual(sorted(on_disk["assets"]), sorted([*expected.values(), "Jellytool-darwin-arm64.dmg", "Jellytool-darwin-amd64.dmg"]))
        self.assertEqual(on_disk["assets"]["Jellytool-darwin-arm64.dmg"], on_disk["assets"]["Jellytool-macOS-Apple-Silicon.dmg"])
        self.assertEqual(on_disk["assets"]["Jellytool-darwin-amd64.dmg"], on_disk["assets"]["Jellytool-macOS-Intel.dmg"])
        for target, name in expected.items():
            relative = "0.2.0/" + name
            asset = on_disk["assets"][name]
            self.assertEqual(asset["url"], BASE + "/" + relative)
            image = self.dir / "out" / relative
            self.assertEqual(image.read_bytes(), self.images[target].read_bytes())
            self.assertEqual(asset["size"], image.stat().st_size)
            self.assertEqual(asset["sha256"], hashlib.sha256(image.read_bytes()).hexdigest())
        self.assertEqual(sorted(p.name for p in (self.dir / "out").iterdir()), ["0.2.0", "latest.json"])

    def test_legacy_names_can_be_left_out(self):
        feed = self.build(legacy_names=False)
        self.assertEqual(sorted(feed["assets"]), sorted(["Jellytool-macOS-Apple-Silicon.dmg", "Jellytool-macOS-Intel.dmg",
                                                          "Jellytool-Windows-x64-Setup.exe", "Jellytool-Windows-ARM64-Setup.exe"]))

    def test_refuses_what_the_app_would_refuse(self):
        for name, overrides in {
            "http base": dict(base_url="http://example.com/j"),
            "credentials": dict(base_url="https://u:p@example.com/j"),
            "bad version": dict(version="v0.2"),
            "missing Windows": dict(images={k: v for k, v in self.images.items() if k.startswith("darwin/")}),
            "not a dmg": dict(images={**self.images, "darwin/arm64": self.dir / "nope.dmg"}),
        }.items():
            with self.subTest(name), self.assertRaises(ValueError):
                self.build(output=self.dir / f"out-{name}", **overrides)

    def test_existing_output_is_not_written_over(self):
        self.build()
        with self.assertRaises(ValueError):
            self.build()


if __name__ == "__main__":
    unittest.main()
