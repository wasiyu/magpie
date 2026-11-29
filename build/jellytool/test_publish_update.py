import hashlib
import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location("publish_update", Path(__file__).with_name("publish_update.py"))
publish = importlib.util.module_from_spec(spec)
spec.loader.exec_module(publish)

BASE = "https://jellytool-release.oss-cn-shanghai.aliyuncs.com/jellytool"


class PublishUpdateTests(unittest.TestCase):
    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        self.images = {}
        for arch in ("arm64", "amd64"):
            path = self.dir / f"image-{arch}.dmg"
            path.write_bytes(f"dmg for {arch}".encode() * 100)
            self.images[arch] = path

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
        # the keys internal/update's JellytoolAsset() asks for, and versioned files behind them
        self.assertEqual(sorted(on_disk["assets"]), ["Jellytool-darwin-amd64.dmg", "Jellytool-darwin-arm64.dmg"])
        arm = on_disk["assets"]["Jellytool-darwin-arm64.dmg"]
        self.assertEqual(arm["url"], BASE + "/Jellytool-0.2.0-darwin-arm64.dmg")
        file = self.dir / "out/Jellytool-0.2.0-darwin-arm64.dmg"
        self.assertEqual(arm["size"], file.stat().st_size)
        self.assertEqual(arm["sha256"], hashlib.sha256(file.read_bytes()).hexdigest())
        self.assertEqual(sorted(p.name for p in (self.dir / "out").iterdir()),
                         ["Jellytool-0.2.0-darwin-amd64.dmg", "Jellytool-0.2.0-darwin-arm64.dmg", "latest.json"])

    def test_refuses_what_the_app_would_refuse(self):
        for name, overrides in {
            "http base": dict(base_url="http://example.com/j"),
            "credentials": dict(base_url="https://u:p@example.com/j"),
            "bad version": dict(version="v0.2"),
            "one image": dict(images={"arm64": self.images["arm64"]}),
            "not a dmg": dict(images={"arm64": self.dir / "nope.dmg", "amd64": self.images["amd64"]}),
        }.items():
            with self.subTest(name), self.assertRaises(ValueError):
                self.build(output=self.dir / f"out-{name}", **overrides)

    def test_existing_output_is_not_written_over(self):
        self.build()
        with self.assertRaises(ValueError):
            self.build()


if __name__ == "__main__":
    unittest.main()
