package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/product"
)

// jellytoolModelGroup is one model family in the recommendation order. Each
// tier lists candidate IDs; the page shows the first one the key's catalog
// lists, so a group gives at most one card per tier, and none when the key
// has none of them.
type jellytoolModelGroup struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Complex []string `json:"complex,omitempty"`
	Daily   []string `json:"daily,omitempty"`
	Simple  []string `json:"simple,omitempty"`
}

// jellytoolModelConfig is the version 3 recommendation table. Groups are in
// priority order. RefreshMinutes, when set, is how long a fetched copy is
// kept before it is asked for again.
type jellytoolModelConfig struct {
	Version        int                   `json:"version"`
	RefreshMinutes int                   `json:"refreshMinutes,omitempty"`
	Groups         []jellytoolModelGroup `json:"groups"`
}

const (
	jellytoolModelConfigMaxBytes = 256 << 10
	jellytoolModelConfigRefresh  = 6 * time.Hour
	jellytoolModelConfigRetry    = 10 * time.Minute
)

var (
	// jellytoolModelConfigURL is where the published table is fetched from;
	// empty turns fetching off. Tests point it at their own server.
	jellytoolModelConfigURL = func() string { return product.Jellytoken().ModelConfig }
	// The app's transport, its proxy included.
	jellytoolModelConfigClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: jellytoolHTTPSRedirect}
	// jellytoolModelConfigKick starts a fetch when the kept copy is stale,
	// without waiting for it. Tests that fetch on their own turn it off.
	jellytoolModelConfigKick  = func() { go refreshJellytoolModelConfig(context.Background(), false) }
	jellytoolModelConfigFetch = struct {
		sync.Mutex
		running bool
		tried   time.Time
	}{}
)

// jellytoolHTTPSRedirect follows a redirect only while it stays on HTTPS.
func jellytoolHTTPSRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) >= 5 {
		return fmt.Errorf("redirect to %s refused", req.URL.Redacted())
	}
	return nil
}

// The user's own table: when present it wins over the published one, so the
// owner can try a table before uploading it. Jellytool never writes it.
func jellytoolModelConfigPath() string {
	return filepath.Join(appdir.Config(), "model-recommendations.json")
}

// The last published table that was fetched and passed validation.
func jellytoolModelConfigCachePath() string {
	return filepath.Join(appdir.Config(), "model-recommendations.cache.json")
}

// ensureJellytoolModelConfig runs at start, under the instance lock. Releases
// before version 3 seeded model-recommendations.json with their defaults; a
// readable version 1 or 2 file there is moved aside to
// model-recommendations.json.v<N>.bak, since its fields (alwaysShow, latest,
// per-tier picks) no longer exist, and would otherwise pin the page to an old
// table over the published one. Anything else, malformed JSON included, is
// the user's and stays for the page to report. It then starts a fetch of the
// published table in the background.
func ensureJellytoolModelConfig() error {
	path := jellytoolModelConfigPath()
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var cfg struct {
			Version int `json:"version"`
		}
		if json.Unmarshal(data, &cfg) == nil && (cfg.Version == 1 || cfg.Version == 2) {
			if err := os.Rename(path, fmt.Sprintf("%s.v%d.bak", path, cfg.Version)); err != nil {
				return err
			}
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if jellytoolModelConfigURL() != "" {
		go func() {
			// Clients started together (a login, an update) don't all ask at once.
			time.Sleep(time.Duration(rand.Int64N(int64(20 * time.Second))))
			refreshJellytoolModelConfig(context.Background(), false)
		}()
	}
	return nil
}

// readJellytoolModelConfig is the table the page uses: the user's own file
// when there is one (an error in it is reported, never replaced), then the
// last fetched copy, then the one built into the app.
func readJellytoolModelConfig() (jellytoolModelConfig, error) {
	path := jellytoolModelConfigPath()
	data, err := os.ReadFile(path)
	if err == nil {
		return parseJellytoolModelConfig(data)
	}
	if _, statErr := os.Lstat(path); !os.IsNotExist(statErr) {
		return jellytoolModelConfig{}, err // a dangling link or unreadable file is the user's to fix
	}
	if data, err := os.ReadFile(jellytoolModelConfigCachePath()); err == nil {
		if cfg, err := parseJellytoolModelConfig(data); err == nil {
			return cfg, nil
		}
	}
	return jellytoolBundledModelConfig()
}

func jellytoolBundledModelConfig() (jellytoolModelConfig, error) {
	data, err := assets.ReadFile("assets/model-recommendations.json")
	if err != nil {
		return jellytoolModelConfig{}, err
	}
	return parseJellytoolModelConfig(data)
}

func parseJellytoolModelConfig(data []byte) (jellytoolModelConfig, error) {
	var cfg jellytoolModelConfig
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return cfg, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return cfg, fmt.Errorf("expected one JSON object")
	}
	if cfg.Version != 3 || cfg.Groups == nil {
		return cfg, fmt.Errorf("expected version 3 and a groups array")
	}
	if cfg.RefreshMinutes != 0 && (cfg.RefreshMinutes < 10 || cfg.RefreshMinutes > 7*24*60) {
		return cfg, fmt.Errorf("refreshMinutes must be between 10 and 10080")
	}
	groups, models := map[string]bool{}, map[string]bool{}
	for _, g := range cfg.Groups {
		if g.ID == "" || strings.Trim(g.ID, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return cfg, fmt.Errorf("group id %q must be lower-case letters, digits and hyphens", g.ID)
		}
		if groups[g.ID] {
			return cfg, fmt.Errorf("duplicate group %q", g.ID)
		}
		groups[g.ID] = true
		for _, ids := range [][]string{g.Complex, g.Daily, g.Simple} {
			for _, id := range ids {
				if id == "" || strings.TrimSpace(id) != id || strings.ContainsAny(id, "\r\n\t") {
					return cfg, fmt.Errorf("invalid model ID in group %q", g.ID)
				}
				if models[id] {
					return cfg, fmt.Errorf("duplicate model ID %q", id)
				}
				models[id] = true
			}
		}
	}
	return cfg, nil
}

// refreshJellytoolModelConfig fetches the published table when the kept copy
// is older than its refresh time (or always, with force), one fetch at a time
// and at most once per jellytoolModelConfigRetry after a failure. An unchanged
// table answers 304 to the kept ETag. A copy that fails validation is never
// kept, so a bad upload leaves every client on the last good one.
func refreshJellytoolModelConfig(ctx context.Context, force bool) {
	url := jellytoolModelConfigURL()
	if url == "" {
		return
	}
	cache := jellytoolModelConfigCachePath()
	f := &jellytoolModelConfigFetch
	f.Lock()
	if f.running || !force && (time.Since(f.tried) < jellytoolModelConfigRetry || !jellytoolModelConfigStale(cache)) {
		f.Unlock()
		return
	}
	f.running, f.tried = true, time.Now()
	f.Unlock()
	defer func() { f.Lock(); f.running = false; f.Unlock() }()

	if err := fetchJellytoolModelConfig(ctx, url, cache); err != nil {
		log.Println("model recommendations:", err)
	}
}

func jellytoolModelConfigStale(cache string) bool {
	info, err := os.Stat(cache)
	if err != nil {
		return true
	}
	every := jellytoolModelConfigRefresh
	if data, err := os.ReadFile(cache); err == nil {
		if cfg, err := parseJellytoolModelConfig(data); err == nil && cfg.RefreshMinutes > 0 {
			every = time.Duration(cfg.RefreshMinutes) * time.Minute
		}
	}
	return time.Since(info.ModTime()) >= every
}

func fetchJellytoolModelConfig(ctx context.Context, url, cache string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	// The ETag is sent only for a copy that still reads as a table: a 304
	// would otherwise keep a damaged copy, and the page on the built-in one,
	// until the published table next changes.
	if etag, _ := os.ReadFile(cache + ".etag"); len(etag) > 0 {
		if kept, err := os.ReadFile(cache); err == nil {
			if _, err := parseJellytoolModelConfig(kept); err == nil {
				req.Header.Set("If-None-Match", strings.TrimSpace(string(etag)))
			}
		}
	}
	res, err := jellytoolModelConfigClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotModified:
		now := time.Now()
		return os.Chtimes(cache, now, now)
	case http.StatusOK:
	default:
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, jellytoolModelConfigMaxBytes+1))
	if err != nil {
		return err
	}
	if len(data) > jellytoolModelConfigMaxBytes {
		return fmt.Errorf("larger than %d bytes", jellytoolModelConfigMaxBytes)
	}
	if _, err := parseJellytoolModelConfig(data); err != nil {
		return fmt.Errorf("published table rejected: %w", err)
	}
	if err := edit.WriteAtomic(cache, data); err != nil {
		return err
	}
	if tag := res.Header.Get("ETag"); tag != "" {
		return edit.WriteAtomic(cache+".etag", []byte(tag))
	}
	_ = os.Remove(cache + ".etag")
	return nil
}
