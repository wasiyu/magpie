//go:build jellytool

package gui

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/product"
)

type jellyLoginBrowser struct {
	Windows
	urls []string
}

func (w *jellyLoginBrowser) OpenURL(u string) error { w.urls = append(w.urls, u); return nil }
func (*jellyLoginBrowser) ShowMain(string)          {}

// Use the system browser's public protocol over a real loopback listener. No
// website, platform browser, model API or non-fixture credential is involved.
func TestJellytoolBrowserLogin(t *testing.T) {
	jellytoolFixture(t)
	for _, env := range []string{"production", "staging"} {
		for _, tc := range []string{"new", "saved", "replace", "saved custom", "unknown", "custom", "approach", "cancel", "manual during login"} {
			t.Run(env+"/"+tc, func(t *testing.T) {
				was := product.JellytokenEnv
				product.JellytokenEnv = env
				t.Cleanup(func() { product.JellytokenEnv = was })
				site := product.Jellytoken()
				original := jellytoolManageConnection
				t.Cleanup(func() { jellytoolManageConnection = original })
				base := site.API
				if tc == "custom" {
					base = "https://example.invalid/custom"
				}
				if tc == "approach" {
					// an address one character from this build's: a manual key there
					// is the user's own, not this environment's
					base = site.API + "beta"
				}
				signed := tc == "saved" || tc == "replace" || tc == "saved custom"
				if tc == "saved custom" {
					base = "https://example.invalid/custom"
				}
				revision := "initial"
				saves := 0
				jellytoolManageConnection = func(_ context.Context, in map[string]any) (map[string]any, error) {
					if in["action"] == "loginConfig" {
						if tc == "unknown" {
							return map[string]any{}, nil
						}
						return map[string]any{"baseURL": base, "signedIn": signed, "revision": revision}, nil
					}
					saves++
					if in["action"] != "save" || in["key"] != "fixture-key" || in["baseURL"] != site.API || in["requireRevision"] != "initial" || in["accountLogin"] != true {
						t.Errorf("unexpected save or destination")
					}
					return map[string]any{"first": true}, nil
				}
				var l jellytoolLogin
				w := new(jellyLoginBrowser)
				st, err := l.start(t.Context(), w, tc == "replace" || tc == "saved custom")
				if tc == "unknown" || tc == "custom" || tc == "approach" || tc == "saved custom" {
					if err == nil || len(w.urls) > 0 {
						t.Fatal("unexpected browser start")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if tc == "saved" {
					if st.Status != "connected" || len(w.urls) != 0 {
						t.Fatal("existing key started browser")
					}
					return
				}
				a := l.current
				t.Cleanup(func() { a.timer.Stop(); _ = a.server.Close() })
				again, err := l.start(t.Context(), w, tc == "replace" || tc == "saved custom")
				if err != nil || again.ID != st.ID || len(w.urls) != 1 {
					t.Fatal("repeat click opened another flow")
				}
				target, err := url.Parse(w.urls[0])
				if err != nil || target.Scheme+"://"+target.Host != site.Login || target.Path != "/connect/jellytool" {
					t.Fatal("incorrect login destination")
				}
				q := target.Query()
				// The console derives its six digits from the first four state bytes, big endian.
				nonce, err := base64.RawURLEncoding.DecodeString(q.Get("state"))
				if err != nil || len(nonce) != 32 {
					t.Fatal("invalid browser nonce")
				}
				code := 0
				for _, b := range nonce[:4] {
					code = (code*256 + int(b)) % 1_000_000
				}
				payload, err := json.Marshal(st)
				if err != nil || !strings.Contains(string(payload), fmt.Sprintf(`"verificationCode":"%06d"`, code)) {
					t.Fatal("desktop did not return the browser's verification code")
				}
				cb := "http://127.0.0.1:" + q.Get("port") + "/callback"
				if tc == "cancel" {
					rw := httptest.NewRecorder()
					r := httptest.NewRequest("POST", "/api/jellytool/login", strings.NewReader(`{"action":"cancel","id":"`+st.ID+`"}`))
					l.route(w, rw, r.WithContext(context.WithValue(r.Context(), windowSchemeKey{}, "wails")))
					if rw.Code != 200 || a.Status != "cancelled" || a.private != nil || saves != 0 {
						t.Fatal("cancellation left a pending login")
					}
					return
				}
				enc := base64.RawURLEncoding
				der, err := enc.DecodeString(q.Get("pub"))
				if err != nil {
					t.Fatal(err)
				}
				pk, err := x509.ParsePKIXPublicKey(der)
				if err != nil {
					t.Fatal(err)
				}
				// Go decodes SPKI P-256 as ECDSA, which carries the same uncompressed point.
				pub, err := pk.(interface {
					ECDH() (*ecdh.PublicKey, error)
				}).ECDH()
				if err != nil {
					t.Fatal(err)
				}
				peer, err := ecdh.P256().GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				secret, err := peer.ECDH(pub)
				if err != nil {
					t.Fatal(err)
				}
				block, err := aes.NewCipher(secret)
				if err != nil {
					t.Fatal(err)
				}
				gcm, err := cipher.NewGCM(block)
				if err != nil {
					t.Fatal(err)
				}
				iv := make([]byte, 12)
				rand.Read(iv)
				state := q.Get("state")
				form := url.Values{"state": {state}, "iv": {enc.EncodeToString(iv)}, "peer": {enc.EncodeToString(peer.PublicKey().Bytes())}, "sealed": {enc.EncodeToString(gcm.Seal(nil, iv, []byte("fixture-key"), []byte(state)))}}
				client := &http.Client{Transport: &http.Transport{}, Timeout: 3 * time.Second}
				t.Cleanup(client.CloseIdleConnections)
				post := func(origin string, want int) {
					t.Helper()
					req, err := http.NewRequest("POST", cb, strings.NewReader(form.Encode()))
					if err != nil {
						t.Fatal(err)
					}
					req.Header.Set("Origin", origin)
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					resp, err := client.Do(req)
					if err != nil {
						t.Fatal(err)
					}
					defer resp.Body.Close()
					b, err := io.ReadAll(resp.Body)
					if err != nil || resp.StatusCode != want || strings.Contains(string(b), "fixture-key") {
						t.Fatalf("callback %d want %d", resp.StatusCode, want)
					}
				}
				post("null", 403)
				form.Set("state", "wrong")
				post(site.Login, 403)
				form.Set("state", state)
				if tc == "manual during login" {
					signed = true
					revision = "updated"
					post(site.Login, 409)
				} else {
					post(site.Login, 200)
				}
				l.mu.Lock()
				defer l.mu.Unlock()
				if tc == "manual during login" {
					if saves != 0 || a.Status != "failed" {
						t.Fatal("manual change was overwritten")
					}
				} else if saves != 1 || a.Status != "connected" {
					t.Fatal("did not register exactly once")
				}
				b, _ := json.Marshal(a.jellyLoginState)
				if strings.Contains(string(b), state) || strings.Contains(string(b), "fixture-key") {
					t.Fatal("GUI poll exposed callback secrets")
				}
			})
		}
	}
}

// A sign-in replaces the default address, and any account key an earlier
// build's sign-in left, whatever environment made it, so a tester moving
// between builds signs in again. A manual key the user pointed at another
// address is theirs, and stays until they put the default back.
func TestJellytoolLoginReplaces(t *testing.T) {
	was := product.JellytokenEnv
	t.Cleanup(func() { product.JellytokenEnv = was })
	productionAPI := "https://aiservice.jellytoken.com/v1"
	stagingAPI := "https://pre-aiservice.gamenow.club/v1"
	for _, tc := range []struct {
		name         string
		env          string
		base         string
		accountLogin bool
		want         bool
	}{
		{"production default, manual", "production", productionAPI, false, true},
		{"production default, signed in", "production", productionAPI, true, true},
		{"production build, staging account key", "production", stagingAPI, true, true},
		{"production build, staging manual key", "production", stagingAPI, false, false},
		{"production build, another address", "production", "https://example.invalid/custom", true, false},
		{"staging default, manual", "staging", stagingAPI, false, true},
		{"staging build, production account key", "staging", productionAPI, true, true},
		{"staging build, production manual key", "staging", productionAPI, false, true},
		{"staging build, another address", "staging", "https://example.invalid/custom", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			product.JellytokenEnv = tc.env
			if got := jellyLoginReplaces(tc.base, tc.accountLogin); got != tc.want {
				t.Fatalf("jellyLoginReplaces(%q, %v) = %v", tc.base, tc.accountLogin, got)
			}
		})
	}
}
