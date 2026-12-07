package update

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// Jellytool does not replace itself. An update is a disk image the app
// downloads to the user's Downloads folder, checks, and opens; the user
// drags the new Jellytool over the old one.
//
// What vouches for the file is not magpie's ed25519 signature (Jellytool's
// releases don't carry it) but, in turn:
//   - the feed's sha256 and size, checked by fetch: a download cut short or
//     changed on the way is refused;
//   - the image's own Developer ID signature, checked here against the team
//     that signed the running app: a file swapped on the host by anyone else
//     is refused;
//   - Gatekeeper, which checks the notarization when the image is opened,
//     because the file is marked as downloaded (quarantine).

// JellytoolAsset names the disk image this Mac takes from a Jellytool feed:
// the installer's own file name, as package-multi.py's package_name gives it
// (Jellytool-macOS-Apple-Silicon.dmg, Jellytool-macOS-Intel.dmg). An Intel
// build under Rosetta takes the Apple silicon image (arch). Off a Mac it is
// "", which no feed names: Windows updates open the download page.
//
// 0.2.3 looked for Jellytool-darwin-<arch>.dmg; publish_update.py keeps those
// names beside these until no 0.2.3 is in use.
func JellytoolAsset() string {
	if goos != "darwin" {
		return ""
	}
	if arch() == "arm64" {
		return "Jellytool-macOS-Apple-Silicon.dmg"
	}
	return "Jellytool-macOS-Intel.dmg"
}

// HasJellytoolAsset is whether rel offers a disk image for this Mac.
func HasJellytoolAsset(rel *Release) bool {
	name := JellytoolAsset()
	_, ok := rel.Assets[name]
	return ok && name != ""
}

// checkJellytoolAssets refuses a feed that names a file it can't be
// downloaded from safely: an address that isn't HTTPS or holds credentials,
// no checksum, or no size.
func (rel *Release) checkJellytoolAssets() error {
	for name, a := range rel.Assets {
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("%s needs an HTTPS address without credentials", name)
		}
		if len(a.SHA256) != 64 || strings.Trim(strings.ToLower(a.SHA256), "0123456789abcdef") != "" {
			return fmt.Errorf("%s needs a SHA-256 checksum", name)
		}
		if a.Size <= 0 {
			return fmt.Errorf("%s needs its size", name)
		}
	}
	return nil
}

// jellytoolDir is where the disk image goes, a var for tests.
var jellytoolDir = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Downloads"), nil
}

// FetchJellytool downloads rel's disk image for this Mac to the Downloads
// folder, checks it against bundle's signer (the running app's .app), and
// returns its path. One already there in full is not fetched again.
func FetchJellytool(ctx context.Context, rel *Release, bundle string) (string, error) {
	name := JellytoolAsset()
	a, ok := rel.Assets[name]
	if !ok {
		return "", fmt.Errorf("release %s has no %s", rel.Version, name)
	}
	if parse(rel.Version) == nil || strings.ContainsAny(rel.Version, `/\`) {
		return "", fmt.Errorf("release version %q can't name a file", rel.Version)
	}
	dir, err := jellytoolDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("Jellytool-%s-%s.dmg", rel.Version, arch()))
	for try := 0; try <= len(retryWaits); try++ {
		if try > 0 {
			step(ctx, StepRetry)
			select {
			case <-ctx.Done():
				return "", err
			case <-time.After(retryWaits[try-1]):
			}
		}
		step(ctx, StepDownload)
		// a try the network broke off keeps what came; the next asks for the rest
		if err = fetch(ctx, a, path); err == nil || ctx.Err() != nil || !Network(err) {
			break
		}
	}
	if err != nil {
		return "", err
	}
	step(ctx, StepSignature)
	if err := jellytoolSigner(ctx, bundle, path); err != nil {
		os.Remove(path)
		return "", err
	}
	markDownloaded(ctx, path)
	return path, nil
}

// jellytoolSigner accepts the disk image only if its signature is intact
// and made by the team that signed bundle; a var for tests.
var jellytoolSigner = func(ctx context.Context, bundle, dmg string) error {
	if b, err := proc.CommandContext(ctx, "codesign", "--verify", "--strict", dmg).CombinedOutput(); err != nil {
		return fmt.Errorf("the downloaded installer's signature is broken: %s", strings.TrimSpace(string(b)))
	}
	got := team(ctx, dmg)
	if got == "" {
		return errors.New("the downloaded installer is not signed by a developer team")
	}
	// a build with no team of its own (made locally, unsigned) has nothing
	// to compare with: the image is still signed, notarized and checked by
	// Gatekeeper
	if bundle == "" {
		return nil
	}
	if want := team(ctx, bundle); want != "" && want != got {
		return fmt.Errorf("the downloaded installer is signed by %q, not %q", got, want)
	}
	return nil
}

// markDownloaded gives the file the quarantine mark a browser would, so
// Gatekeeper checks the image (and the app in it) when it is opened. A
// file written by a program has none, and goes unchecked.
func markDownloaded(ctx context.Context, path string) {
	if goos != "darwin" {
		return
	}
	mark := fmt.Sprintf("0083;%x;Jellytool;", time.Now().Unix())
	if b, err := proc.CommandContext(ctx, "xattr", "-w", "com.apple.quarantine", mark, path).CombinedOutput(); err != nil {
		log.Printf("update: couldn't mark %s as downloaded: %v: %s", filepath.Base(path), err, strings.TrimSpace(string(b)))
	}
}

// OpenInstaller opens a downloaded disk image in Finder.
func OpenInstaller(path string) error {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("the downloaded installer %s is gone", filepath.Base(path))
	}
	if b, err := proc.Command("open", path).CombinedOutput(); err != nil {
		return fmt.Errorf("open %s: %v: %s", filepath.Base(path), err, strings.TrimSpace(string(b)))
	}
	return nil
}
