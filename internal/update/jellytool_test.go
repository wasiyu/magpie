//go:build jellytool

package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestJellytoolFeedIdentity(t *testing.T) {
	rel := Release{Product: "jellytool", Version: "0.2.0", URL: "https://downloads.example/jellytool"}
	var release atomic.Value
	release.Store(rel)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(release.Load().(Release))
	}))
	defer srv.Close()
	t.Setenv("JELLYTOOL_UPDATE_FEED", srv.URL)
	t.Setenv("MAGPIE_UPDATE_FEED", "http://127.0.0.1:1/not-jellytool")
	if r, err := Latest(context.Background()); err != nil || r.Version != "0.2.0" {
		t.Fatal(r, err)
	}
	for _, tc := range []struct{ product, version, url string }{
		{"", "0.2.0", rel.URL},
		{"magpie", "0.2.0", rel.URL},
		{"jellytool", "dev", rel.URL},
		{"jellytool", "0.2.0", ""},
		{"jellytool", "0.2.0", "http://downloads.example/app"},
		{"jellytool", "0.2.0", "javascript:alert(1)"},
		{"jellytool", "0.2.0", "https://user:password@downloads.example/app"},
	} {
		rel.Product, rel.Version, rel.URL = tc.product, tc.version, tc.url
		release.Store(rel)
		if _, err := Latest(context.Background()); err == nil {
			t.Errorf("invalid Jellytool release accepted: %+v", tc)
		}
	}
}

// Jellytool's releases carry no magpie signature. One that names no assets
// only opens the release page; one that names assets is taken unsigned when
// each asset can be downloaded safely, and refused when one can't.
func TestJellytoolUnsignedRelease(t *testing.T) {
	onSystem(t, "darwin", "arm64", false) // the disk image is a Mac's
	rel := Release{Product: "jellytool", Version: "9.0.0", URL: "https://downloads.example/jellytool"}
	var release atomic.Value
	release.Store(rel)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(release.Load().(Release))
	}))
	defer srv.Close()
	t.Setenv("JELLYTOOL_UPDATE_FEED", srv.URL)
	if r, err := Latest(context.Background()); err != nil || r.Version != "9.0.0" {
		t.Fatalf("an unsigned page-only release: %v %v", r, err)
	}
	sum := strings.Repeat("ab", 32)
	good := Asset{URL: "https://downloads.example/a.dmg", Size: 10, SHA256: sum}
	rel.Assets = map[string]Asset{JellytoolAsset(): good}
	release.Store(rel)
	if r, err := Latest(context.Background()); err != nil || !HasJellytoolAsset(r) {
		t.Fatalf("an unsigned release with a safe asset: %v %v", r, err)
	}
	for name, bad := range map[string]Asset{
		"http":        {URL: "http://downloads.example/a.dmg", Size: 10, SHA256: sum},
		"credentials": {URL: "https://u:p@downloads.example/a.dmg", Size: 10, SHA256: sum},
		"no checksum": {URL: good.URL, Size: 10},
		"short sum":   {URL: good.URL, Size: 10, SHA256: "abcd"},
		"not hex":     {URL: good.URL, Size: 10, SHA256: strings.Repeat("zz", 32)},
		"no size":     {URL: good.URL, SHA256: sum},
	} {
		rel.Assets = map[string]Asset{JellytoolAsset(): bad}
		release.Store(rel)
		if _, err := Latest(context.Background()); err == nil {
			t.Errorf("%s: a release with an unsafe asset was taken", name)
		}
	}
}

func dmgServer(t *testing.T, body []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func fetchFixture(t *testing.T, body []byte, signer func(context.Context, string, string) error) (*Release, string, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	oldDir, oldSigner := jellytoolDir, jellytoolSigner
	jellytoolDir = func() (string, error) { return dir, nil }
	jellytoolSigner = signer
	t.Cleanup(func() { jellytoolDir, jellytoolSigner = oldDir, oldSigner })
	srv, hits := dmgServer(t, body)
	sum := sha256.Sum256(body)
	rel := &Release{Product: "jellytool", Version: "0.2.0", Assets: map[string]Asset{
		JellytoolAsset(): {URL: srv.URL + "/a.dmg", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])},
	}}
	return rel, dir, hits
}

func TestFetchJellytoolDownloadsChecksAndKeeps(t *testing.T) {
	onSystem(t, "darwin", "arm64", false) // the disk image is a Mac's
	body := []byte(strings.Repeat("jellytool disk image ", 500))
	var signed []string
	rel, dir, hits := fetchFixture(t, body, func(_ context.Context, bundle, dmg string) error {
		signed = append(signed, bundle+"|"+filepath.Base(dmg))
		return nil
	})
	path, err := FetchJellytool(context.Background(), rel, "/Applications/Jellytool.app")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "Jellytool-0.2.0-"+arch()+".dmg"); path != want {
		t.Fatalf("path %s, want %s", path, want)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, body) {
		t.Fatal("the file is not the release's")
	}
	if len(signed) != 1 || !strings.HasPrefix(signed[0], "/Applications/Jellytool.app|Jellytool-0.2.0-") {
		t.Fatalf("signature check: %v", signed)
	}
	// the whole file already there is not fetched again
	if _, err := FetchJellytool(context.Background(), rel, ""); err != nil || hits.Load() != 1 {
		t.Fatalf("second fetch: err %v, %d requests", err, hits.Load())
	}
}

func TestFetchJellytoolRefusesWhatDoesNotCheck(t *testing.T) {
	onSystem(t, "darwin", "arm64", false) // the disk image is a Mac's
	body := []byte(strings.Repeat("x", 4096))
	ok := func(context.Context, string, string) error { return nil }

	// bytes that differ from the feed's checksum
	rel, dir, _ := fetchFixture(t, body, ok)
	a := rel.Assets[JellytoolAsset()]
	a.SHA256 = strings.Repeat("0", 64)
	rel.Assets[JellytoolAsset()] = a
	if _, err := FetchJellytool(context.Background(), rel, ""); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("a changed file was taken: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.dmg")); len(left) != 0 {
		t.Fatalf("a refused file was left: %v", left)
	}

	// a signature that isn't the app's team's
	rel, dir, _ = fetchFixture(t, body, func(context.Context, string, string) error { return errors.New("signed by another team") })
	if _, err := FetchJellytool(context.Background(), rel, "/x.app"); err == nil || !strings.Contains(err.Error(), "another team") {
		t.Fatalf("a wrongly signed file was taken: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.dmg")); len(left) != 0 {
		t.Fatalf("a refused file was left: %v", left)
	}

	// a version that would name another folder's file, and no asset for this Mac
	rel, _, _ = fetchFixture(t, body, ok)
	rel.Version = "0.2.0-../../x"
	if _, err := FetchJellytool(context.Background(), rel, ""); err == nil {
		t.Fatal("a version with a path was taken")
	}
	rel.Version, rel.Assets = "0.2.0", map[string]Asset{}
	if _, err := FetchJellytool(context.Background(), rel, ""); err == nil {
		t.Fatal("a release with no asset for this Mac was taken")
	}
}

// A Mac looks its installer up by its platform, the label package-multi.py
// puts in the installer's name; an Intel build under Rosetta takes Apple
// silicon's. Off a Mac nothing is looked for: Windows opens the download
// page. The feed's key and the file name come from one table there, so they
// can't drift apart.
func TestJellytoolAssetIsThePlatformKey(t *testing.T) {
	for _, c := range []struct {
		os, arch string
		tr       bool
		want     string
	}{
		{"darwin", "arm64", false, "macOS-Apple-Silicon"},
		{"darwin", "amd64", false, "macOS-Intel"},
		{"darwin", "amd64", true, "macOS-Apple-Silicon"},
		{"windows", "amd64", false, ""},
		{"windows", "arm64", false, ""},
		{"linux", "amd64", false, ""},
	} {
		onSystem(t, c.os, c.arch, c.tr)
		if got := JellytoolAsset(); got != c.want {
			t.Errorf("%s/%s translated=%v: JellytoolAsset = %q, want %q", c.os, c.arch, c.tr, got, c.want)
		}
		// a feed with an empty name never offers a Mac's download elsewhere
		if c.want == "" && HasJellytoolAsset(&Release{Assets: map[string]Asset{"": {}}}) {
			t.Errorf("%s/%s: an empty asset name counts as this machine's", c.os, c.arch)
		}
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "build", "jellytool", "package-multi.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{`"darwin/arm64": "macOS-Apple-Silicon"`, `"darwin/amd64": "macOS-Intel"`} {
		if !strings.Contains(string(script), row) {
			t.Errorf("package-multi.py no longer has %s; JellytoolAsset must follow it", row)
		}
	}
	// the key is that label, and the installer is "Jellytool-" + it
	if !strings.Contains(string(script), `return "Jellytool-" + platform_name(target)`) {
		t.Error("package-multi.py's installer name no longer starts with the platform label")
	}
}
