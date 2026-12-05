//go:build jellytool

package gui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func jellytoolConfigScript(t *testing.T, h http.Handler) string {
	t.Helper()
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/jellytool-model-config.js", nil))
	if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("config script: %d %v", r.Code, r.Header())
	}
	return r.Body.String()
}

func TestJellytoolModelConfigMovesOldTablesAside(t *testing.T) {
	h := jellytoolFixture(t)
	path := jellytoolModelConfigPath()
	if err := ensureJellytoolModelConfig(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("start wrote a table the user didn't")
	}
	if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"gpt","name":"GPT","complex":["gpt-6.2-astra"`) {
		t.Fatalf("bundled table not served: %s", s)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}

	// Tables earlier releases seeded (version 1 and 2) are moved aside, so
	// they no longer pin the page to an old table.
	for _, version := range []string{"1", "2"} {
		old := []byte(`{"version":` + version + `,"tiers":{"daily":[{"id":"own-model","alwaysShow":true}]}}`)
		if err := os.WriteFile(path, old, 0600); err != nil {
			t.Fatal(err)
		}
		if err := ensureJellytoolModelConfig(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("version %s table left in place", version)
		}
		if got, _ := os.ReadFile(path + ".v" + version + ".bak"); !bytes.Equal(got, old) {
			t.Fatalf("version %s table not kept aside: %s", version, got)
		}
	}

	// The user's own version 3 table stays and wins.
	own := []byte(`{"version":3,"groups":[{"id":"mine","daily":["own-model"]}]}`)
	if err := os.WriteFile(path, own, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ensureJellytoolModelConfig(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, own) {
		t.Fatal("start replaced the user's table")
	}
	if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"mine"`) || strings.Contains(s, "gpt-6.2-astra") {
		t.Fatalf("user's table not served: %s", s)
	}

	// Malformed JSON is reported, and never replaced, whatever it claims.
	for _, broken := range [][]byte{[]byte(`{"version":3,"groups":`), []byte(`{"version":2,"tiers":`)} {
		if err := os.WriteFile(path, broken, 0600); err != nil {
			t.Fatal(err)
		}
		if s := jellytoolConfigScript(t, h); !strings.Contains(s, "jellytoolModelConfigError") || strings.Contains(s, "gpt-6.2-astra") {
			t.Fatalf("bad user JSON silently replaced: %s", s)
		}
		if err := ensureJellytoolModelConfig(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, broken) {
			t.Fatalf("invalid configuration %s was overwritten", broken)
		}
	}
}

func TestJellytoolModelConfigRejectsInvalidTables(t *testing.T) {
	jellytoolFixture(t)
	if _, err := jellytoolBundledModelConfig(); err != nil {
		t.Fatalf("bundled table rejected: %v", err)
	}
	// Each case differs from this accepted table in one thing.
	valid := `{"version":3,"refreshMinutes":60,"groups":[{"id":"a-1","name":"A","complex":["x"],"daily":["y"]},{"id":"b","simple":["MiniMax-M4"]}]}`
	if _, err := parseJellytoolModelConfig([]byte(valid)); err != nil {
		t.Fatalf("rejected a valid table: %v", err)
	}
	for _, body := range []string{
		`{"version":2,"groups":[]}`,
		`{"version":3}`,
		`{"version":3,"groups":[],"typo":true}`,
		`{"version":3,"groups":[]} {}`,
		`{"version":3,"refreshMinutes":5,"groups":[]}`,
		`{"version":3,"refreshMinutes":20000,"groups":[]}`,
		`{"version":3,"groups":[{"id":""}]}`,
		`{"version":3,"groups":[{"id":"GPT"}]}`,
		`{"version":3,"groups":[{"id":"a"},{"id":"a"}]}`,
		`{"version":3,"groups":[{"id":"a","tiers":{}}]}`,
		`{"version":3,"groups":[{"id":"a","daily":[" x"]}]}`,
		`{"version":3,"groups":[{"id":"a","daily":[""]}]}`,
		`{"version":3,"groups":[{"id":"a","daily":["x"],"simple":["x"]}]}`,
		`{"version":3,"groups":[{"id":"a","daily":["x"]},{"id":"b","complex":["x"]}]}`,
	} {
		if _, err := parseJellytoolModelConfig([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

// jellytoolPublished serves the published table from a test server and
// counts the asks; body and status change what it answers.
type jellytoolPublished struct {
	asks, notModified atomic.Int32
	status            atomic.Int32
	body              atomic.Value // string
}

func servePublishedJellytoolTable(t *testing.T) *jellytoolPublished {
	t.Helper()
	p := &jellytoolPublished{}
	p.status.Store(200)
	p.body.Store(`{"version":3,"groups":[{"id":"remote","daily":["remote-model"]}]}`)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.asks.Add(1)
		body := p.body.Load().(string)
		tag := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(body)))
		if r.Header.Get("If-None-Match") == tag {
			p.notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", tag)
		w.WriteHeader(int(p.status.Load()))
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	url, client, kick := jellytoolModelConfigURL, jellytoolModelConfigClient, jellytoolModelConfigKick
	jellytoolModelConfigURL, jellytoolModelConfigClient = func() string { return srv.URL + "/model-recommendations.json" }, srv.Client()
	jellytoolModelConfigKick = func() {} // the test fetches when it means to
	t.Cleanup(func() {
		jellytoolModelConfigURL, jellytoolModelConfigClient, jellytoolModelConfigKick = url, client, kick
	})
	jellytoolModelConfigFetch.Lock()
	jellytoolModelConfigFetch.tried = time.Time{}
	jellytoolModelConfigFetch.Unlock()
	t.Cleanup(func() {
		jellytoolModelConfigFetch.Lock()
		jellytoolModelConfigFetch.tried = time.Time{}
		jellytoolModelConfigFetch.Unlock()
	})
	return p
}

func TestJellytoolModelConfigFetchesThePublishedTable(t *testing.T) {
	h := jellytoolFixture(t)
	p := servePublishedJellytoolTable(t)
	ctx := context.Background()
	cache := jellytoolModelConfigCachePath()

	refreshJellytoolModelConfig(ctx, true)
	if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"remote"`) {
		t.Fatalf("fetched table not served: %s", s)
	}

	// A fresh copy is not asked for again, nor is one asked for within the
	// retry pause.
	refreshJellytoolModelConfig(ctx, false)
	if n := p.asks.Load(); n != 1 {
		t.Fatalf("a fresh copy was asked for again: %d asks", n)
	}

	// An unchanged table answers 304 to the kept ETag and stays fresh.
	old := time.Now().Add(-7 * time.Hour)
	if err := os.Chtimes(cache, old, old); err != nil {
		t.Fatal(err)
	}
	refreshJellytoolModelConfig(ctx, true)
	if p.notModified.Load() != 1 {
		t.Fatal("the kept ETag was not sent")
	}
	if info, err := os.Stat(cache); err != nil || time.Since(info.ModTime()) > time.Minute {
		t.Fatalf("a 304 did not keep the copy fresh: %v", err)
	}

	// A damaged kept copy is asked for whole, not with its ETag, so a 304
	// can't keep it.
	if err := os.WriteFile(cache, []byte("{damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	refreshJellytoolModelConfig(ctx, true)
	if p.notModified.Load() != 1 {
		t.Fatal("a damaged copy was asked for with its ETag")
	}
	if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"remote"`) {
		t.Fatalf("damaged copy not replaced: %s", s)
	}

	// A bad upload, an error status and an oversized body each keep the
	// last good copy.
	good, _ := os.ReadFile(cache)
	for _, bad := range []struct {
		status int
		body   string
	}{
		{200, `{"version":3,"groups":[{"id":"Bad"}]}`},
		{200, `<html>not json</html>`},
		{503, `{"version":3,"groups":[]}`},
		{200, `{"version":3,"groups":[],"pad":"` + strings.Repeat("x", jellytoolModelConfigMaxBytes) + `"}`},
	} {
		p.status.Store(int32(bad.status))
		p.body.Store(bad.body)
		refreshJellytoolModelConfig(ctx, true)
		if got, _ := os.ReadFile(cache); !bytes.Equal(got, good) {
			t.Fatalf("%d %.40s replaced the last good copy: %s", bad.status, bad.body, got)
		}
		if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"remote"`) {
			t.Fatalf("page lost the last good copy: %s", s)
		}
	}

	// A stale copy is asked for again without force, past the retry pause.
	p.status.Store(200)
	p.body.Store(`{"version":3,"refreshMinutes":30,"groups":[{"id":"newer","daily":["m"]}]}`)
	if err := os.Chtimes(cache, old, old); err != nil {
		t.Fatal(err)
	}
	jellytoolModelConfigFetch.Lock()
	jellytoolModelConfigFetch.tried = time.Time{}
	jellytoolModelConfigFetch.Unlock()
	refreshJellytoolModelConfig(ctx, false)
	if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"newer"`) {
		t.Fatalf("stale copy not refreshed: %s", s)
	}
	// The table's own refreshMinutes sets when it is stale.
	recent := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(cache, recent, recent); err != nil {
		t.Fatal(err)
	}
	if jellytoolModelConfigStale(cache) {
		t.Fatal("a 20-minute-old copy of a 30-minute table is stale")
	}
	recent = time.Now().Add(-40 * time.Minute)
	if err := os.Chtimes(cache, recent, recent); err != nil {
		t.Fatal(err)
	}
	if !jellytoolModelConfigStale(cache) {
		t.Fatal("a 40-minute-old copy of a 30-minute table is fresh")
	}

	// A redirect off HTTPS is not followed.
	if jellytoolHTTPSRedirect(httptest.NewRequest("GET", "http://example.invalid/t.json", nil), nil) == nil {
		t.Fatal("a redirect to plain HTTP was allowed")
	}
	if jellytoolHTTPSRedirect(httptest.NewRequest("GET", "https://example.invalid/t.json", nil), nil) != nil {
		t.Fatal("a redirect within HTTPS was refused")
	}

	// The user's own table wins over the fetched one.
	if err := os.WriteFile(jellytoolModelConfigPath(), []byte(`{"version":3,"groups":[{"id":"mine"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s := jellytoolConfigScript(t, h); !strings.Contains(s, `"id":"mine"`) || strings.Contains(s, `"id":"newer"`) {
		t.Fatalf("user's table did not win: %s", s)
	}
}
