package mcp

// Alur OAuth penuh terhadap IdS palsu: discovery → registrasi dinamis →
// authorize URL (PKCE + state) → callback localhost (disimulasikan test
// sebagai "browser") → tukar token → tersimpan → bearer terkirim pada
// request berikutnya → refresh proaktif/reactive → disconnect.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeIdS struct {
	mu sync.Mutex

	issuedState  string
	issuedCode   string
	lastAuthQ    url.Values
	lastRefresh  string
	lastVerifier string
	// token endpoint: authorization code ke-N → "token-N"; refresh
	// ke-N → "token-refreshed-N". PKCE tanpa verifier ditolak.
	tokenCounter  int
	refreshes     int
	registrations int
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// newFakeOAuthStack menyalakan IdS palsu + MCP resource server yang
// menuntut bearer (hanya menerima "token-2" dan "token-refreshed-*",
// menyimulasikan token pertama yang sudah expired), lalu manager
// siap pakai.
func newFakeOAuthStack(t *testing.T) (*Manager, *fakeIdS, *string) {
	t.Helper()
	ids := &fakeIdS{}
	var mu sync.Mutex

	var idsSrv *httptest.Server
	idsSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			writeJSON(w, map[string]any{
				"issuer":                 idsSrv.URL,
				"authorization_endpoint": idsSrv.URL + "/authorize",
				"token_endpoint":         idsSrv.URL + "/token",
				"registration_endpoint":  idsSrv.URL + "/register",
				"scopes_supported":       []string{"repo", "read:org"},
			})
		case "/register":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["redirect_uris"] == nil || body["token_endpoint_auth_method"] != "none" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			ids.registrations++
			mu.Unlock()
			writeJSON(w, map[string]any{"client_id": "client-dynamic-1"})
		case "/authorize":
			mu.Lock()
			ids.lastAuthQ = r.URL.Query()
			ids.issuedState = r.URL.Query().Get("state")
			ids.issuedCode = "code-" + r.URL.Query().Get("state")
			redirect := r.URL.Query().Get("redirect_uri")
			state := ids.issuedState
			mu.Unlock()
			// "Consent" IdS: 302 ke callback localhost dengan code+state.
			http.Redirect(w, r, redirect+"?code="+ids.issuedCode+"&state="+state, http.StatusFound)
		case "/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "refresh_token" {
				if r.Form.Get("refresh_token") == "" || r.Form.Get("client_id") == "" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				mu.Lock()
				ids.refreshes++
				n := ids.refreshes
				ids.lastRefresh = r.Form.Get("refresh_token")
				mu.Unlock()
				writeJSON(w, map[string]any{
					"access_token":  fmt.Sprintf("token-refreshed-%d", n),
					"token_type":    "Bearer",
					"refresh_token": fmt.Sprintf("rt-refreshed-%d", n),
					"expires_in":    3600,
				})
				return
			}
			if r.Form.Get("code_verifier") == "" || r.Form.Get("client_id") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			ids.lastVerifier = r.Form.Get("code_verifier")
			ids.tokenCounter++
			n := ids.tokenCounter
			mu.Unlock()
			writeJSON(w, map[string]any{
				"access_token":  fmt.Sprintf("token-%d", n),
				"token_type":    "Bearer",
				"refresh_token": fmt.Sprintf("rt-%d", n),
				"expires_in":    3600,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(idsSrv.Close)

	accepted := ""
	var mcpSrv *httptest.Server
	// Handler MCP beneran (SDK): handshake initialize/tools/list sah —
	// dibungkus gate auth sederhana.
	delegate := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return echoAuthServer()
	}, nil)
	mcpSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Metadata protected resource (RFC 9728): menunjuk IdS palsu.
		if r.URL.Path == "/.well-known/oauth-protected-resource" {
			writeJSON(w, map[string]any{
				"resource":              mcpSrv.URL,
				"authorization_servers": []string{idsSrv.URL},
			})
			return
		}
		auth := r.Header.Get("Authorization")
		// "token-1" (authorization code pertama) dianggap sudah dicabut
		// server-side: memaksa jalur refresh reaktif saat connect.
		if auth == "" || auth == "Bearer token-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		accepted = auth
		mu.Unlock()
		delegate.ServeHTTP(w, r)
	}))
	t.Cleanup(mcpSrv.Close)

	m := New(testDB(t), nil)
	m.SetResultSpill(nil)
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{{
		Name: "remote", Transport: TransportHTTP, URL: mcpSrv.URL, Enabled: true,
	}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return m, ids, &accepted
}

// browserCallback mensimulasikan browser: GET authorize URL (IdS
// menjawab 302 ke callback dengan code+state), ikuti redirect MANUAL
// (tanpa auto-follow) sampai callback localhost menjawab 200.
func browserCallback(t *testing.T, authorizeURL string) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Get(authorizeURL)
	if err != nil {
		t.Fatalf("GET authorize: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("authorize HTTP %d (ingin 302): %s", resp.StatusCode, b)
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		t.Fatal("302 tanpa Location")
	}
	cb, err := client.Get(loc)
	if err != nil {
		t.Fatalf("GET callback: %v", err)
	}
	defer cb.Body.Close()
	if cb.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(cb.Body)
		t.Fatalf("callback HTTP %d: %s", cb.StatusCode, b)
	}
}

func TestOAuthFullFlow(t *testing.T) {
	m, ids, accepted := newFakeOAuthStack(t)

	// Belum terhubung: status kosong, probe gagal 401.
	if connected, _ := m.OAuthStatus(context.Background(), "remote"); connected {
		t.Fatal("belum connect tapi status connected")
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if st := m.Status(); st[0].Err == "" {
		t.Fatal("server 401 seharusnya tercatat error sebelum OAuth")
	}

	// Alur penuh: begin → (browser) callback → complete.
	flow, err := m.oauthBegin(context.Background(), "remote")
	if err != nil {
		t.Fatalf("oauthBegin: %v", err)
	}
	if !strings.Contains(flow.authorizeURL, "/authorize?") {
		t.Fatalf("authorizeURL = %q, ingin endpoint IdS", flow.authorizeURL)
	}
	au, _ := url.Parse(flow.authorizeURL)
	q := au.Query()
	for _, want := range []string{"code_challenge", "code_challenge_method", "client_id", "resource"} {
		if q.Get(want) == "" {
			t.Errorf("authorize URL tanpa %s: %v", want, q)
		}
	}
	if q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) < 43 {
		t.Fatalf("PKCE challenge salah: %v", q)
	}
	if ids.registrations != 1 {
		t.Fatalf("registrations = %d, ingin 1", ids.registrations)
	}

	// "Browser": kunjungi authorize, ikuti 302 ke callback localhost.
	browserCallback(t, flow.authorizeURL)

	// Complete: tukar token (PKCE verifier terkirim), simpan, probe.
	if err := m.oauthComplete(context.Background(), flow); err != nil {
		t.Fatalf("oauthComplete: %v", err)
	}
	if ids.lastVerifier == "" || len(ids.lastVerifier) < 43 {
		t.Fatalf("PKCE verifier salah: %q", ids.lastVerifier)
	}

	// token-1 dicabut server-side → connect 401 → refresh reaktif →
	// token-refreshed-1 diterima, dan giliran tetap mendapat tools.
	if ids.refreshes != 1 {
		t.Fatalf("refreshes = %d, ingin 1 (reaktif atas token-1)", ids.refreshes)
	}
	if *accepted != "Bearer token-refreshed-1" {
		t.Fatalf("bearer terkirim = %q, ingin token-refreshed-1", *accepted)
	}
	connected, expiresAt := m.OAuthStatus(context.Background(), "remote")
	if !connected || expiresAt == 0 {
		t.Fatalf("status OAuth = %v/%d, ingin connected + expiry", connected, expiresAt)
	}
	tools := m.Tools()
	if len(tools) == 0 || tools[0].Name != "mcp_remote__echo" {
		t.Fatalf("tools = %v, ingin tool dari server terautentikasi", toolNames(tools))
	}
}

func TestOAuthRefreshFlow(t *testing.T) {
	m, ids, accepted := newFakeOAuthStack(t)

	// Token PERTAMA sudah kedaluwarsa: refresh proaktif harus jalan
	// sebelum connect, menghasilkan token-refreshed-1.
	flow, err := m.oauthBegin(context.Background(), "remote")
	if err != nil {
		t.Fatalf("oauthBegin: %v", err)
	}
	browserCallback(t, flow.authorizeURL)
	if err := m.oauthComplete(context.Background(), flow); err != nil {
		t.Fatalf("oauthComplete: %v", err)
	}

	// Paksa expired: needsRefresh() true → ensureWebLocked refresh.
	m.mu.Lock()
	if s, ok := m.servers["remote"]; ok && s.oauth != nil {
		s.oauth.ExpiresAt = time.Now().Add(-time.Minute).Unix()
	}
	m.mu.Unlock()

	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if ids.refreshes != 1 || *accepted != "Bearer token-refreshed-1" {
		t.Fatalf("refresh proaktif tidak jalan: refreshes=%d accepted=%q", ids.refreshes, *accepted)
	}
	if st := m.Status(); st[0].Err != "" {
		t.Fatalf("server error setelah refresh: %s", st[0].Err)
	}
}

func TestOAuthDisconnect(t *testing.T) {
	m, _, _ := newFakeOAuthStack(t)
	flow, err := m.oauthBegin(context.Background(), "remote")
	if err != nil {
		t.Fatalf("oauthBegin: %v", err)
	}
	browserCallback(t, flow.authorizeURL)
	if err := m.oauthComplete(context.Background(), flow); err != nil {
		t.Fatalf("oauthComplete: %v", err)
	}
	if connected, _ := m.OAuthStatus(context.Background(), "remote"); !connected {
		t.Fatal("harus connected sebelum disconnect")
	}

	if err := m.OAuthDisconnect("remote"); err != nil {
		t.Fatalf("OAuthDisconnect: %v", err)
	}
	if connected, _ := m.OAuthStatus(context.Background(), "remote"); connected {
		t.Fatal("token masih ada setelah disconnect")
	}
}

func TestOAuthRejectsStdioAndBadState(t *testing.T) {
	m, _, _ := newFakeOAuthStack(t)
	remoteCfg, _ := m.cfg.Get("remote")
	// Simpan stdio BERSAMA remote (Save mengganti seluruh config).
	if err := m.Save(context.Background(), Config{Servers: []ServerConfig{
		remoteCfg,
		{Name: "local", Command: "echo", Enabled: true},
	}}); err != nil {
		t.Fatalf("Save stdio: %v", err)
	}
	if _, err := m.oauthBegin(context.Background(), "local"); err == nil {
		t.Fatal("OAuth di server stdio harus ditolak")
	}

	// Callback dengan state yang salah ditolak — code tidak sampai.
	flow, err := m.oauthBegin(context.Background(), "remote")
	if err != nil {
		t.Fatalf("oauthBegin: %v", err)
	}
	u, _ := url.Parse(flow.authorizeURL)
	redirect := u.Query().Get("redirect_uri")
	resp, err := http.Get(redirect + "?code=x&state=tampered")
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	resp.Body.Close()
	select {
	case c := <-flow.codeCh:
		t.Fatalf("code diterima meski state salah: %q", c)
	default:
	}
}
