package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/product"
	"github.com/yetone/magpie/internal/provider"
)

// jellytoolHandler retains the existing supplier editor and Agent API. Every
// request is admitted before the general mux, including assets and POST bodies.
func jellytoolHandler(w Windows, gw *gateway.Server) http.Handler {
	next := handler(w, gw)
	login := &jellytoolLogin{}
	return noFramedAPI(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/api/jellytool/login" {
			login.route(w, rw, r)
			return
		}
		if p == "/api/jellytool/config" {
			jellytoolConnectionRoute(rw, r)
			return
		}
		if p == "/api/jellytool/key" {
			jellytoolConnectionRoute(rw, r)
			return
		}
		if p == "/api/jellytool/detect" {
			jellytoolConnectionRoute(rw, r)
			return
		}
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (p == "/" || p == "/index.html") {
			if r.URL.Query().Get("mode") != "" {
				http.Redirect(rw, r, "/?view=providers", http.StatusSeeOther)
				return
			}
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			page := versionedPage(jellytoolPage())
			sum := sha256.Sum256(page)
			rw.Header().Set("ETag", `"`+hex.EncodeToString(sum[:12])+`"`)
			rw.Header().Set("Cache-Control", "no-cache")
			http.ServeContent(rw, r, "index.html", time.Time{}, strings.NewReader(string(page)))
			return
		}
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && p == "/manifest.json" {
			b, _ := assets.ReadFile("assets/manifest.json")
			var manifest map[string]any
			_ = json.Unmarshal(b, &manifest)
			manifest["name"], manifest["short_name"] = product.Name, product.Name
			manifest["icons"] = []map[string]string{{"src": "icons/jellytoken.png", "sizes": "256x256", "type": "image/png"}}
			b, _ = json.Marshal(manifest)
			rw.Header().Set("Content-Type", "application/manifest+json")
			rw.Header().Set("Cache-Control", "no-cache")
			http.ServeContent(rw, r, "manifest.json", time.Time{}, strings.NewReader(string(b)))
			return
		}
		if r.Method == http.MethodGet && p == "/jellytool-model-config.js" {
			// The page uses the copy kept now; a stale one is fetched again
			// for the next load, never waited on here.
			jellytoolModelConfigKick()
			cfg, err := readJellytoolModelConfig()
			rw.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			rw.Header().Set("Cache-Control", "no-store")
			if err != nil {
				message, _ := json.Marshal(err.Error())
				_, _ = fmt.Fprintf(rw, "window.jellytoolModelConfigError = %s;", message)
			} else {
				data, _ := json.Marshal(cfg)
				_, _ = fmt.Fprintf(rw, "window.jellytoolModelConfig = %s;", data)
			}
			return
		}
		if r.Method == http.MethodGet && p == "/api/jellytool/models" {
			recommendations, err := plugin.JellytoolRecommendations()
			if err != nil {
				fail(rw, err)
				return
			}
			// The page reads only which text models the key's catalog lists.
			models := []map[string]any{}
			catalogError := false
			for _, pp := range plugin.Cached() {
				if pp.ID == "jellytoken" && pp.SignedIn {
					catalogError = pp.FellBack || pp.ListError != ""
					if !catalogError {
						for _, m := range pp.Models {
							models = append(models, map[string]any{"id": m.ID, "outputs": m.Outputs})
						}
					}
				}
			}
			writeJSON(rw, map[string]any{"models": models, "recommendations": recommendations, "catalogError": catalogError})
			return
		}
		next.ServeHTTP(rw, r)
	}))
}

// jellytoolConnectionRoute shares the bundled plugin's validation, probe and
// commit path. The key is never returned to the page or used by a generic
// provider transport.
var jellytoolManageConnection = plugin.JellytoolConnection

func jellytoolConnectionRoute(rw http.ResponseWriter, r *http.Request) {
	in := map[string]any{}
	if r.Method == http.MethodGet && r.URL.Path == "/api/jellytool/config" {
		in["action"] = "config"
	} else if r.Method == http.MethodPost {
		var body struct {
			Key     string   `json:"key"`
			BaseURL *string  `json:"baseURL"`
			API     *string  `json:"api"`
			Models  []string `json:"models"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
			fail(rw, err)
			return
		}
		if body.Key != "" {
			in["key"] = body.Key
		}
		if body.BaseURL != nil {
			in["baseURL"] = *body.BaseURL
		}
		if body.API != nil {
			in["api"] = *body.API
		}
		in["action"] = "save"
		if r.URL.Path == "/api/jellytool/detect" {
			in["action"] = "detect"
			in["models"] = body.Models
		}
	} else {
		rw.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	result, err := manageJellytoolSetup(ctx, in)
	if err != nil {
		fail(rw, err)
		return
	}
	if in["action"] == "config" && result != nil {
		// the page marks a staging build's Get started, so a tester can tell
		// which website its sign-in opens
		result["env"] = product.Jellytoken().Env
	}
	writeJSON(rw, result)
}

func manageJellytoolSetup(ctx context.Context, in map[string]any) (map[string]any, error) {
	hasSavedSelection := false
	if in["action"] == "save" {
		stored, err := provider.Stored()
		if err != nil {
			return nil, err
		}
		for _, p := range stored {
			if p.ID == "jellytoken" {
				hasSavedSelection = true
				break
			}
		}
	}
	result, err := jellytoolManageConnection(ctx, in)
	if err != nil {
		return nil, err
	}
	if in["action"] == "save" {
		provider.PluginSignedIn(plugin.Saved{Provider: "jellytoken", Account: "jellytoken"})
		provider.Changed()
		// Only the first key entered through this guide starts without model
		// picks. Existing accounts, including old vendor-list defaults, retain
		// their configured behavior when upgrading or replacing a key.
		if result["first"] == true && !hasSavedSelection {
			p, err := provider.Find("jellytoken")
			if err == nil {
				p.NoModels = true
				err = provider.Save(*p)
			}
			if err != nil {
				return nil, err
			}
		}
		// Moving between a browser sign-in and a manual key replaces the
		// credential the picks were made for, so they start over: the provider
		// serves none (Select none, not the vendor list) until models are
		// chosen again. Agents stay wired; nothing is disconnected.
		if result["methodChanged"] == true {
			p, err := provider.Find("jellytoken")
			if err == nil {
				p.Models, p.NoModels, p.BestInFamily = nil, true, false
				p.PickedFrom, p.Delisted, p.DelistedAt = nil, nil, time.Time{}
				err = provider.Save(*p)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

// Only the existing shell, provider editor and Agent scripts enter this app.
// Library's static stylesheet also supplies the shared switch controls.
func jellytoolAppIcon() []byte {
	b, _ := assets.ReadFile("assets/icons/jellytool-app.png")
	return b
}

func jellytoolIcon() []byte {
	b, _ := assets.ReadFile("assets/icons/jellytoken.png")
	return b
}

var jellytoolBrandLogo = lazyre.New(`(?s)<span class="logo"[^>]*>.*?</span>`)

func jellytoolPage() []byte {
	b, _ := assets.ReadFile("assets/index.html")
	b = jellytoolBrandLogo.ReplaceAll(b, []byte(`<span class="logo" aria-hidden="true"><img src="icons/jellytoken.png" width="22" height="22" alt=""></span>`))
	s := strings.ReplaceAll(string(b), "<title>magpie</title>", "<title>"+html.EscapeString(product.Name)+"</title>")
	s = strings.ReplaceAll(s, `href="icons/favicon.svg" type="image/svg+xml"`, `href="icons/jellytoken.png" type="image/png"`)
	s = strings.ReplaceAll(s, "<span>magpie</span>", "<span>"+html.EscapeString(product.Name)+"</span>")
	s = strings.ReplaceAll(s, `content="magpie"`, `content="`+html.EscapeString(product.Name)+`"`)
	s = strings.ReplaceAll(s, `href="icons/apple-touch-icon.png"`, `href="icons/jellytoken.png"`)
	s = strings.Replace(s, "</head>", `<link rel="stylesheet" href="jellytool.css"></head>`, 1)
	s = strings.Replace(s, `<script src="start.js"></script>`, `<script src="jellytool-model-config.js"></script><script src="jellytool.js"></script><script src="start.js"></script>`, 1)
	return []byte(s)
}
