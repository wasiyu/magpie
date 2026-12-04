package gui

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/product"
	"github.com/yetone/magpie/internal/provider"
)

// The website a sign-in opens and the model API its key is saved for come in
// a pair from the build's environment (product.Jellytoken): a key issued at
// that website is validated against that API regardless of later GUI edits.
// An attempt keeps the pair it started with.
const jellyLoginTTL = 10 * time.Minute

type jellyLoginState struct {
	Status           string `json:"status"`
	VerificationCode string `json:"verificationCode,omitempty"`
	ID               string `json:"id,omitempty"`
	Error            string `json:"error,omitempty"`
	Warnings         any    `json:"warnings,omitempty"`
	// A sign-in over a manual key changes the connection method; the page
	// then drops the old method's model picks as the save did on disk.
	MethodChanged bool `json:"methodChanged,omitempty"`
}

type jellytoolLogin struct {
	mu      sync.Mutex
	current *jellyLoginAttempt
}
type jellyLoginAttempt struct {
	jellyLoginState
	state    string // bearer token for callback only; not the GUI polling id
	private  *ecdh.PrivateKey
	server   *http.Server
	timer    *time.Timer
	revision string
	site     product.JellytokenSite
}

func (l *jellytoolLogin) route(w Windows, rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	if r.Context().Value(windowSchemeKey{}) == nil || w == nil {
		http.Error(rw, "Desktop window required", 403)
		return
	}
	if r.Method != http.MethodPost {
		rw.WriteHeader(405)
		return
	}
	var in struct{ Action, ID string }
	if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 2048)).Decode(&in) != nil {
		http.Error(rw, "Invalid login request", 400)
		return
	}
	if in.Action == "start" || in.Action == "replace" {
		st, err := l.start(r.Context(), w, in.Action == "replace")
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, st)
		return
	}
	l.mu.Lock()
	a := l.current
	if a == nil || in.ID == "" || in.ID != a.ID {
		l.mu.Unlock()
		fail(rw, errors.New("Unknown login"))
		return
	}
	switch in.Action {
	case "status":
	case "cancel":
		if a.Status == "waiting" {
			a.finish("cancelled", "")
			_ = a.server.Close()
		}
	default:
		l.mu.Unlock()
		http.Error(rw, "Unknown login action", 400)
		return
	}
	st := a.jellyLoginState
	l.mu.Unlock()
	writeJSON(rw, st)
}

// Caller holds the manager mutex. Release the decryption key on all terminal paths.
func (a *jellyLoginAttempt) finish(status, msg string) {
	a.Status = status
	a.VerificationCode = ""
	a.Error = msg
	a.private = nil
	a.timer.Stop()
}

func jellyLoginConfig(ctx context.Context) (revision string, signed bool, err error) {
	rows, err := provider.Stored()
	if err != nil {
		return "", false, err
	}
	for _, p := range rows {
		if p.ID == "jellytoken" && p.Off {
			return "", false, errors.New("Enable Jellytoken in Providers first")
		}
	}
	c, err := jellytoolManageConnection(ctx, map[string]any{"action": "loginConfig"})
	if err != nil {
		return "", false, err
	}
	base, bok := c["baseURL"].(string)
	signed, sok := c["signedIn"].(bool)
	revision, _ = c["revision"].(string)
	accountLogin, _ := c["accountLogin"].(bool)
	if !bok || !sok || base == "" || revision == "" {
		return "", false, errors.New("Could not read the Jellytoken connection")
	}
	if !jellyLoginReplaces(base, accountLogin) {
		return "", false, errors.New("Restore the default Jellytoken endpoint or enter your key manually")
	}
	return revision, signed, nil
}

// jellyLoginReplaces reports whether a sign-in may replace the saved
// connection at base. Nothing is sent to base: the callback saves this
// build's own API. A manual key keeps an address the user chose (another
// endpoint, or a staging Base URL typed in a production build) until they
// put the default back. The empty account reads as the production default.
// A key an earlier sign-in saved is replaced whatever environment's build
// made it, so a tester moving between builds signs in again.
func jellyLoginReplaces(base string, accountLogin bool) bool {
	if base == product.JellytokenAPI || base == product.Jellytoken().API {
		return true
	}
	return accountLogin && slices.Contains(product.JellytokenAPIs(), base)
}

func (l *jellytoolLogin) start(ctx context.Context, w Windows, replace bool) (jellyLoginState, error) {
	revision, signed, err := jellyLoginConfig(ctx)
	if err != nil {
		return jellyLoginState{}, err
	}
	if signed && !replace {
		return jellyLoginState{Status: "connected"}, nil
	}
	l.mu.Lock()
	if a := l.current; a != nil && (a.Status == "waiting" || a.Status == "saving") {
		st := a.jellyLoginState
		l.mu.Unlock()
		return st, nil
	}
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		l.mu.Unlock()
		return jellyLoginState{}, err
	}
	pub, err := x509.MarshalPKIXPublicKey(private.PublicKey())
	if err != nil {
		l.mu.Unlock()
		return jellyLoginState{}, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		l.mu.Unlock()
		return jellyLoginState{}, err
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	// Match verificationCode on the console, including leading zeroes.
	code := fmt.Sprintf("%06d", binary.BigEndian.Uint32(nonce[:4])%1_000_000)
	a := &jellyLoginAttempt{jellyLoginState: jellyLoginState{Status: "waiting", ID: rand.Text(), VerificationCode: code}, state: base64.RawURLEncoding.EncodeToString(nonce[:]), private: private, revision: revision, site: product.Jellytoken()}
	l.current = a
	a.server = &http.Server{ReadTimeout: 10 * time.Second, WriteTimeout: 80 * time.Second, MaxHeaderBytes: 8192, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { l.callback(a, w, ln.Addr().String(), rw, r) })}
	a.timer = time.AfterFunc(jellyLoginTTL, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if a.Status == "waiting" {
			a.finish("failed", "Jellytoken sign-in expired")
			_ = a.server.Close()
		}
	})
	st := a.jellyLoginState
	l.mu.Unlock()
	go func() { _ = a.server.Serve(ln); _ = ln.Close() }()
	q := url.Values{"port": {fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)}, "state": {a.state}, "pub": {base64.RawURLEncoding.EncodeToString(pub)}}
	if err := w.OpenURL(a.site.Login + "/connect/jellytool?" + q.Encode()); err != nil {
		l.mu.Lock()
		if a.Status == "waiting" {
			a.finish("failed", "Could not open the system browser")
			_ = a.server.Close()
		}
		l.mu.Unlock()
		return jellyLoginState{}, errors.New("Could not open the system browser")
	}
	return st, nil
}

func openJellyLoginKey(a *jellyLoginAttempt, f url.Values) (string, error) {
	invalid := errors.New("Invalid Jellytoken sign-in response")
	decode := base64.RawURLEncoding.DecodeString
	pub, err := decode(f.Get("peer"))
	if err != nil {
		return "", invalid
	}
	peer, err := ecdh.P256().NewPublicKey(pub)
	if err != nil {
		return "", invalid
	}
	secret, err := a.private.ECDH(peer)
	if err != nil {
		return "", invalid
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return "", invalid
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", invalid
	}
	iv, err := decode(f.Get("iv"))
	if err != nil || len(iv) != gcm.NonceSize() {
		return "", invalid
	}
	sealed, err := decode(f.Get("sealed"))
	if err != nil {
		return "", invalid
	}
	key, err := gcm.Open(nil, iv, sealed, []byte(a.state))
	if err != nil || len(key) > 4096 || len(strings.TrimSpace(string(key))) == 0 {
		return "", invalid
	}
	return string(key), nil
}

func (l *jellytoolLogin) callback(a *jellyLoginAttempt, w Windows, host string, rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("Referrer-Policy", "no-referrer")
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path != "/callback" || r.Host != host {
		http.NotFound(rw, r)
		return
	}
	if r.Method != http.MethodPost {
		rw.WriteHeader(405)
		return
	}
	if r.Header.Get("Origin") != a.site.Login {
		rw.WriteHeader(403)
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/x-www-form-urlencoded" {
		rw.WriteHeader(415)
		return
	}
	r.Body = http.MaxBytesReader(rw, r.Body, 12<<10)
	if r.ParseForm() != nil || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("state")), []byte(a.state)) != 1 {
		rw.WriteHeader(403)
		return
	}
	l.mu.Lock()
	if l.current != a || a.Status != "waiting" {
		l.mu.Unlock()
		rw.WriteHeader(410)
		return
	}
	if r.PostForm.Get("error") == "cancelled" {
		a.finish("cancelled", "")
		l.mu.Unlock()
		fmt.Fprintln(rw, "已取消，可以返回 Jellytoken助手。")
		go a.server.Shutdown(context.Background())
		return
	}
	key, err := openJellyLoginKey(a, r.PostForm)
	if err != nil {
		l.mu.Unlock()
		rw.WriteHeader(400)
		return
	}
	a.finish("saving", "")
	l.mu.Unlock()
	// Let the accepted POST finish even if the browser closes the tab.
	go a.server.Shutdown(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	revision, _, err := jellyLoginConfig(ctx)
	var result map[string]any
	if err == nil && revision != a.revision {
		err = errors.New("connection changed")
	}
	if err == nil {
		result, err = manageJellytoolSetup(ctx, map[string]any{"action": "save", "baseURL": a.site.API, "key": key, "requireRevision": a.revision, "accountLogin": true})
	}
	l.mu.Lock()
	if err != nil {
		a.finish("failed", "The website sent the key, but setup did not finish. Check the Jellytoken connection settings.")
	} else {
		a.finish("connected", "")
		a.Warnings = result["warnings"]
		a.MethodChanged = result["methodChanged"] == true
	}
	l.mu.Unlock()
	if err != nil {
		http.Error(rw, "已收到密钥，请返回 Jellytoken助手 查看接入状态。", 409)
		return
	}
	fmt.Fprintln(rw, "已连接，可以返回 Jellytoken助手。")
	w.ShowMain("")
}
