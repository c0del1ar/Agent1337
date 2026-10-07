package mcp

// OAuth 2.1 client untuk server MCP remote (draft spesifikasi
// authorization MCP): discovery metadata, dynamic client registration,
// authorization code + PKCE dengan callback localhost, token exchange,
// dan refresh. Kredensial di sini mengikuti disiplin yang sama dengan
// Env/Headers: tidak pernah masuk audit, tidak pernah dikirim ke model,
// tidak pernah masuk log.
//
// Alur dipicu USER dari Settings ("Connect (OAuth)") — bukan otomatis
// saat 401 — karena butuh interaksi browser. ResumeAfterGate-nya dunia
// OAuth: token tersimpan, lalu server di-probe ulang.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SettingMCPOAuthPrefix + nama server = key settings tempat token
// disimpan. Plaintext di DB lokal — konsisten dengan posture
// provider.api_key (S11); DB hanya ada di workspace user.
const SettingMCPOAuthPrefix = "mcp.oauth."

// OAuthTokens adalah kredensial tersimpan satu server remote.
type OAuthTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	// ExpiresAt unix seconds; 0 = tidak diketahui (token tanpa expiry —
	// tidak pernah refresh proaktif, hanya reaktif saat 401).
	ExpiresAt int64  `json:"expires_at,omitempty"`
	ClientID  string `json:"client_id,omitempty"`
	// TokenURL diingat dari discovery supaya refresh tidak perlu
	// discovery ulang (server bisa saja sedang tidak bisa dihubungi).
	TokenURL string `json:"token_url,omitempty"`
}

// needsRefresh melaporkan apakah token sudah lewat masa aman (60s
// sebelum expiry proaktif di-refresh).
func (t *OAuthTokens) needsRefresh() bool {
	if t == nil || t.ExpiresAt == 0 || t.RefreshToken == "" {
		return false
	}
	return time.Now().Add(60*time.Second).Unix() >= t.ExpiresAt
}

// --- metadata discovery (RFC 8414 + protected resource metadata) ---

type protectedResourceMeta struct {
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported,omitempty"`
	Resource             string   `json:"resource,omitempty"`
}

type authServerMeta struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint,omitempty"`
	ScopesSupported       []string `json:"scopes_supported,omitempty"`
}

var oauthHTTPClient = &http.Client{Timeout: 15 * time.Second}

// discoverAuthorizationServer menemukan metadata authorization server
// untuk endpoint MCP yang diberikan (RFC 9728 + RFC 8414): metadata
// protected resource dulu (well-known di origin, lalu dengan path —
// server strict menuntut 401-probe, versi langsung ini menjangkau
// implementasi populer), lalu metadata authorization server milik
// issuer yang dirujuknya. Tanpa PRM: origin MCP diasumsikan juga IdS.
func discoverAuthorizationServer(ctx context.Context, mcpURL string) (*authServerMeta, error) {
	base, err := url.Parse(mcpURL)
	if err != nil {
		return nil, fmt.Errorf("url server tidak valid: %w", err)
	}
	origin := base.Scheme + "://" + base.Host

	var issuers []string
	for _, ep := range prmCandidates(mcpURL) {
		if prm, err := fetchJSON[protectedResourceMeta](ctx, ep); err == nil && len(prm.AuthorizationServers) > 0 {
			issuers = prm.AuthorizationServers
			break
		}
	}
	if len(issuers) == 0 {
		issuers = []string{origin}
	}

	for _, issuer := range issuers {
		for _, ep := range asCandidates(issuer) {
			meta, err := fetchJSON[*authServerMeta](ctx, ep)
			if err != nil {
				continue
			}
			if meta.AuthorizationEndpoint != "" && meta.TokenEndpoint != "" {
				if meta.Issuer == "" {
					meta.Issuer = ep
				}
				return meta, nil
			}
		}
	}
	return nil, fmt.Errorf("metadata authorization server tidak ditemukan untuk %s — server ini mungkin tidak mendukung OAuth; gunakan auth headers manual", origin)
}

// prmCandidates kandidat URL metadata protected resource (RFC 9728):
// dengan path dulu, lalu origin.
func prmCandidates(mcpURL string) []string {
	base, err := url.Parse(mcpURL)
	if err != nil {
		return nil
	}
	origin := base.Scheme + "://" + base.Host
	if base.Path != "" && base.Path != "/" {
		return []string{
			origin + "/.well-known/oauth-protected-resource" + strings.TrimSuffix(base.Path, "/"),
			origin + "/.well-known/oauth-protected-resource",
		}
	}
	return []string{origin + "/.well-known/oauth-protected-resource"}
}

// asCandidates kandidat URL metadata authorization server (RFC 8414):
// issuer ber-path (mis. Keycloak realm) memakai bentuk path-first.
func asCandidates(issuer string) []string {
	issuer = strings.TrimSuffix(issuer, "/")
	u, err := url.Parse(issuer)
	if err == nil && u.Path != "" && u.Path != "/" {
		return []string{
			issuer + "/.well-known/oauth-authorization-server",
			issuer + "/.well-known/openid-configuration",
		}
	}
	return []string{
		issuer + "/.well-known/oauth-authorization-server",
		issuer + "/.well-known/openid-configuration",
	}
}

// oauthTruncate membatasi panjang teks error.
func oauthTruncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// fetchJSON GET JSON generik dengan batas ukuran.
func fetchJSON[T any](ctx context.Context, url string) (T, error) {
	var out T
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("HTTP %d dari %s", resp.StatusCode, url)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("metadata tidak bisa diparse dari %s: %w", url, err)
	}
	return out, nil
}

// --- dynamic client registration (RFC 7591) ---

// registerClient mendaftarkan klien publik (PKCE, tanpa secret) ke
// authorization server. Server tanpa registration_endpoint ditolak
// dengan pesan jelas — fallback-nya adalah auth headers manual.
func registerClient(ctx context.Context, meta *authServerMeta, redirectURI string) (string, error) {
	if meta.RegistrationEndpoint == "" {
		return "", fmt.Errorf("authorization server tidak mendukung dynamic client registration (tanpa registration_endpoint) — buat client_id manual atau pakai auth headers")
	}
	body := map[string]any{
		"client_name":                "Agent1337 MCP",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, meta.RegistrationEndpoint, strings.NewReader(string(b)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("registrasi client gagal (HTTP %d): %s", resp.StatusCode, oauthTruncate(string(b), 300))
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&reg); err != nil {
		return "", err
	}
	if reg.ClientID == "" {
		return "", fmt.Errorf("registrasi client tidak mengembalikan client_id")
	}
	return reg.ClientID, nil
}

// --- PKCE ---

// pkcePair membuat verifier + challenge S256 (RFC 7636).
func pkcePair() (verifier, challenge string, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func randomState() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// --- callback localhost + authorize URL ---

// oauthFlow adalah satu sesi otorisasi yang menunggu user di browser.
type oauthFlow struct {
	server       string
	authorizeURL string
	redirectURI  string
	state        string
	verifier     string
	clientID     string
	tokenURL     string
	scopes       string
	codeCh       chan string
	srv          *http.Server
	cancel       context.CancelFunc
}

// oauthBegin menjalankan discovery + registrasi + menyalakan listener
// callback di 127.0.0.1 (port ephemeral), lalu mengembalikan flow yang
// siap dibuka di browser.
func (m *Manager) oauthBegin(ctx context.Context, name string) (*oauthFlow, error) {
	sc, ok := m.cfg.Get(name)
	if !ok {
		return nil, fmt.Errorf("server MCP %q tidak terdaftar", name)
	}
	if sc.TransportKind() == TransportStdio {
		return nil, fmt.Errorf("OAuth hanya untuk server remote (http/sse) — server %q berjalan lokal via stdio", name)
	}

	meta, err := discoverAuthorizationServer(ctx, sc.URL)
	if err != nil {
		return nil, err
	}

	flow := &oauthFlow{
		server:   name,
		tokenURL: meta.TokenEndpoint,
	}
	// Callback listener: loopback saja, port ephemeral — provider lain
	// di mesin yang sama tidak bisa menerima callback milik ini.
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if e := q.Get("error"); e != "" {
			http.Error(w, "Authorization gagal: "+e+" "+q.Get("error_description"), http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		gotState := q.Get("state")
		// State dibandingkan constant-time: callback dari tab/scan lain
		// tidak boleh bisa menambatkan code pilihan sendiri.
		if code == "" || subtle.ConstantTimeCompare([]byte(gotState), []byte(flow.state)) != 1 {
			http.Error(w, "callback tidak valid (state/code tidak cocok)", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<html><body><h3>Authorization complete</h3>You can close this window and return to Agent1337.</body></html>")
		select {
		case flow.codeCh <- code:
		default:
		}
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	flow.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = flow.srv.Serve(listener) }()

	port := listener.Addr().(*net.TCPAddr).Port
	flow.redirectURI = fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	flow.clientID, err = registerClient(ctx, meta, flow.redirectURI)
	if err != nil {
		_ = flow.srv.Close()
		return nil, err
	}

	verifier, challenge, err := pkcePair()
	if err != nil {
		_ = flow.srv.Close()
		return nil, err
	}
	flow.verifier = verifier
	state, err := randomState()
	if err != nil {
		_ = flow.srv.Close()
		return nil, err
	}
	flow.state = state

	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {flow.clientID},
		"redirect_uri":          {flow.redirectURI},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	// RFC 8707 resource indicator: server MCP yang strict menuntutnya
	// agar token di-scope ke resource ini; IdS lain mengabaikannya.
	q.Set("resource", sc.URL)
	if len(meta.ScopesSupported) > 0 {
		flow.scopes = strings.Join(meta.ScopesSupported, " ")
		q.Set("scope", flow.scopes)
	}
	flow.authorizeURL = meta.AuthorizationEndpoint + "?" + q.Encode()
	flow.codeCh = make(chan string, 1)
	return flow, nil
}

// oauthComplete menunggu callback (batas: ctx pemanggil), menukar code
// dengan token, menyimpannya ke settings, lalu me-refresh daftar tool.
func (m *Manager) oauthComplete(ctx context.Context, f *oauthFlow) error {
	defer func() {
		_ = f.srv.Close()
	}()
	var code string
	select {
	case code = <-f.codeCh:
	case <-ctx.Done():
		return fmt.Errorf("otorisasi browser tidak selesai: %w", ctx.Err())
	}

	tokens, err := oauthTokenRequest(ctx, f.tokenURL, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {f.verifier},
		"client_id":     {f.clientID},
		"redirect_uri":  {f.redirectURI},
		"resource":      {m.resourceURI(f.server)},
	})
	if err != nil {
		return err
	}
	tokens.ClientID = f.clientID
	tokens.TokenURL = f.tokenURL
	if err := m.saveOAuthTokens(f.server, tokens); err != nil {
		return err
	}
	// Server yang sama kini bisa connect dengan bearer baru — probe.
	return m.Refresh(ctx)
}

// oauthTokenRequest POST form ke token endpoint dan mem-parse respons.
func oauthTokenRequest(ctx context.Context, tokenURL string, form url.Values) (*OAuthTokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token endpoint menolak (HTTP %d): %s", resp.StatusCode, oauthTruncate(string(b), 300))
	}
	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		TokenType    string `json:"token_type"`
	}
	if err := json.Unmarshal(b, &parsed); err != nil {
		return nil, fmt.Errorf("respons token tidak bisa diparse: %w", err)
	}
	if parsed.AccessToken == "" {
		return nil, fmt.Errorf("respons token tanpa access_token")
	}
	tok := &OAuthTokens{AccessToken: parsed.AccessToken, RefreshToken: parsed.RefreshToken}
	if parsed.ExpiresIn > 0 {
		tok.ExpiresAt = time.Now().Add(time.Duration(parsed.ExpiresIn) * time.Second).Unix()
	}
	return tok, nil
}

// refreshTokens memperbarui token tersimpan lewat refresh grant.
// Method ini dipakai dua jalur: proaktif (dekat expiry) dan reaktif
// (401 saat connect).
func (m *Manager) refreshTokens(ctx context.Context, name string) error {
	tok, err := m.loadOAuthTokens(ctx, name)
	if err != nil || tok == nil || tok.RefreshToken == "" {
		return fmt.Errorf("tidak ada refresh token tersimpan untuk %q", name)
	}
	tokenURL := tok.TokenURL
	if tokenURL == "" {
		return fmt.Errorf("token URL tidak tersimpan — hubungkan ulang lewat Connect (OAuth)")
	}
	newTok, err := oauthTokenRequest(ctx, tokenURL, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {tok.ClientID},
		"resource":      {m.resourceURI(name)},
	})
	if err != nil {
		return err
	}
	// Server boleh tidak mengirim refresh_token baru — yang lama tetap.
	if newTok.RefreshToken == "" {
		newTok.RefreshToken = tok.RefreshToken
	}
	newTok.ClientID = tok.ClientID
	newTok.TokenURL = tok.TokenURL
	if err := m.saveOAuthTokens(name, newTok); err != nil {
		return err
	}
	return nil
}

// --- penyimpanan token (settings DB) ---

func oauthSettingKey(name string) string {
	return SettingMCPOAuthPrefix + name
}

func (m *Manager) saveOAuthTokens(name string, tok *OAuthTokens) error {
	b, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if s, ok := m.servers[name]; ok {
		s.oauth = tok
	}
	m.mu.Unlock()
	return m.db.SetSetting(context.Background(), oauthSettingKey(name), string(b))
}

func (m *Manager) loadOAuthTokens(ctx context.Context, name string) (*OAuthTokens, error) {
	raw, ok, err := m.db.GetSetting(ctx, oauthSettingKey(name))
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil, err
	}
	var tok OAuthTokens
	if err := json.Unmarshal([]byte(raw), &tok); err != nil {
		return nil, fmt.Errorf("token tersimpan rusak: %w", err)
	}
	return &tok, nil
}

// deleteOAuthTokens memutus kredensial OAuth satu server (Disconnect).
func (m *Manager) deleteOAuthTokens(name string) error {
	m.mu.Lock()
	if s, ok := m.servers[name]; ok {
		s.oauth = nil
	}
	m.mu.Unlock()
	return m.db.SetSetting(context.Background(), oauthSettingKey(name), "")
}

// resourceURI memetakan nama server ke resource indicator (RFC 8707):
// URL endpoint MCP-nya.
func (m *Manager) resourceURI(name string) string {
	if sc, ok := m.cfg.Get(name); ok {
		return sc.URL
	}
	return ""
}
