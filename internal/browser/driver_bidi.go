package browser

// driver_bidi.go — keluarga firefox (Firefox, LibreWolf, Waterfox, Zen,
// Floorp) via WebDriver BiDi. Stock Firefox TIDAK bicara CDP, jadi
// go-rod tidak bisa mengendalikannya; BiDi adalah protokol resminya —
// WebSocket JSON-RPC-style di ws://127.0.0.1:<port>/session yang
// dinyalakan dengan --remote-debugging-port (ADR 0005).
//
// Operasi yang diimplementasi persis kontrak tabHandle: navigate
// (wait "complete" dengan fallback "interactive"), eval arrow-function
// (script.callFunction), klik pointer trusted via input.performActions,
// type (keystroke ≤ batas, di atas itu value-setter + event input/change
// yang dipahami React/Vue), screenshot, dialog prompt otomatis-dismiss,
// hapus cookie per domain (storage.deleteCookies).
//
// Proses firefox dikelola proctree (process group) supaya mati bersama
// app; --no-remote + profil dir terpisah wajib agar tidak menyentuh
// instance Firefox harian user.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"agent1337/internal/proctree"
)

const (
	bidiDialTotal   = 25 * time.Second // tunggu remote agent siap
	bidiDialEvery   = 300 * time.Millisecond
	bidiCallTimeout = 30 * time.Second
	// typeKeystrokesMax panjang teks yang masih diketik per-char (trusted
	// keystroke). Di atasnya: value-setter + event (satu frame, hasilnya
	// sama untuk form React/Vue; laporan bisa ribuan char).
	typeKeystrokesMax = 128
)

// bidiResp satu pesan WS (respons atau event).
type bidiResp struct {
	Type    string          `json:"type"` // success | error | event
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   string          `json:"error"`
	Message string          `json:"message"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// bidiDriver browser keluarga firefox.
type bidiDriver struct {
	bin        string
	headless   bool
	profileDir string
	port       int
	log        *slog.Logger

	cmd  *exec.Cmd
	tree *proctree.Tree
	conn *websocket.Conn
	wsMu sync.Mutex // write serial

	mu      sync.Mutex
	pending map[uint64]chan bidiResp
	nextID  uint64
	closed  bool
	// prompts contextID → callback (dialog JS tab tersebut).
	prompts map[string]func(string)

	done chan struct{}
	once sync.Once
}

// newBIDIDriver luncurkan Firefox + sambungkan BiDi.
func newBIDIDriver(bin string, headless bool, profileDir string, log *slog.Logger) (*bidiDriver, error) {
	if err := mkProfileDir(profileDir); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("free port: %w", err)
	}
	args := []string{"--no-remote", "--profile", profileDir, "--remote-debugging-port", strconv.Itoa(port)}
	if headless {
		args = append(args, "--headless")
	}
	cmd := exec.Command(bin, args...)
	proctree.SetProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("launch Firefox (%s): %w", bin, err)
	}
	tree, err := proctree.New(cmd)
	if err != nil {
		_ = tree.Kill()
		return nil, err
	}

	d := &bidiDriver{
		bin: bin, headless: headless, profileDir: profileDir, log: log,
		cmd: cmd, tree: tree, port: port,
		pending: map[uint64]chan bidiResp{},
		prompts: map[string]func(string){},
		done:    make(chan struct{}),
	}
	conn, err := dialBidiWait(port, bidiDialTotal, bidiDialEvery)
	if err != nil {
		_ = tree.Kill()
		return nil, err
	}
	d.conn = conn
	go d.readPump()

	// session.new WAJIB pesan pertama; langganan event dialog menyusul.
	if _, err := d.call("session.new", map[string]any{
		"capabilities": map[string]any{
			"alwaysMatch": map[string]any{"acceptInsecureCerts": true},
		},
	}); err != nil {
		d.Close("session.new gagal")
		return nil, fmt.Errorf("BiDi session.new: %w (browser mungkin terlalu lama — BiDi butuh Firefox ≥ 128)", err)
	}
	if _, err := d.call("session.subscribe", map[string]any{
		"events": []string{"browsingContext.userPromptOpened"},
	}); err != nil {
		d.log.Warn("browser: langganan event dialog BiDi gagal", "err", err)
	}
	d.log.Info("browser: firefox diluncurkan (BiDi)",
		"binary", bin, "headless", headless, "profile", profileDir, "port", port)
	return d, nil
}

// dialBidiWait tunggu remote agent naik lalu dial WebSocket.
func dialBidiWait(port int, total, every time.Duration) (*websocket.Conn, error) {
	url := fmt.Sprintf("ws://127.0.0.1:%d/session", port)
	deadline := time.Now().Add(total)
	for {
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("BiDi endpoint %s not ready within %v: %w", url, total, err)
		}
		time.Sleep(every)
	}
}

// call kirim command dan tunggu respons (id-matched). Result BiDi sudah
// di-decode dari bentuk {type,value} ke JSON polos.
func (d *bidiDriver) call(method string, params any) (json.RawMessage, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, errors.New("BiDi browser connection already closed")
	}
	d.nextID++
	id := d.nextID
	ch := make(chan bidiResp, 1)
	d.pending[id] = ch
	d.mu.Unlock()

	payload := map[string]any{"id": id, "method": method, "params": params}
	d.wsMu.Lock()
	err := d.conn.WriteJSON(payload)
	d.wsMu.Unlock()
	if err != nil {
		d.mu.Lock()
		delete(d.pending, id)
		d.mu.Unlock()
		return nil, fmt.Errorf("%s: send: %w", method, err)
	}

	select {
	case r, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("%s: browser connection lost", method)
		}
		if r.Type == "error" {
			return nil, fmt.Errorf("%s: %s %s — %s", method, r.Error, r.Message, bidiHint(r.Error))
		}
		// Result command BiDi = JSON polos (bukan nilai ter-serialisasi)
		// — nilai ter-serialisasi hanya di script.callFunction dan
		// didekode EvalJS (bidi_json.go).
		return r.Result, nil
	case <-time.After(bidiCallTimeout):
		d.mu.Lock()
		delete(d.pending, id)
		d.mu.Unlock()
		return nil, fmt.Errorf("%s: timeout after %v", method, bidiCallTimeout)
	case <-d.done:
		return nil, fmt.Errorf("%s: browser closed while awaiting response", method)
	}
}

// bidiHint pesan actionable untuk error BiDi yang umum.
func bidiHint(errName string) string {
	switch errName {
	case "unknown command":
		return "browser tidak mendukung command BiDi ini — perbarui browser"
	case "invalid session id":
		return "sesi BiDi mati — tutup sesi browser dan panggil browser_open lagi"
	default:
		return ""
	}
}

// readPump satu goroutine pembaca WS: respons id-matched → pending,
// event → dispatcher (dialog prompt).
func (d *bidiDriver) readPump() {
	for {
		var r bidiResp
		if err := d.conn.ReadJSON(&r); err != nil {
			d.mu.Lock()
			d.closed = true
			for id, ch := range d.pending {
				close(ch)
				delete(d.pending, id)
			}
			d.mu.Unlock()
			d.once.Do(func() { close(d.done) })
			return
		}
		switch r.Type {
		case "event":
			if r.Method == "browsingContext.userPromptOpened" {
				d.onUserPrompt(r.Params)
			}
		default:
			d.mu.Lock()
			ch, ok := d.pending[r.ID]
			if ok {
				delete(d.pending, r.ID)
			}
			d.mu.Unlock()
			if ok {
				ch <- r
			}
		}
	}
}

// onUserPrompt dialog JS terbuka: catat ke tab yang punya, dismiss
// otomatis agar JS halaman tidak memblokir aksi berikutnya.
func (d *bidiDriver) onUserPrompt(params json.RawMessage) {
	var p struct {
		Context string `json:"context"`
		Message string `json:"message"`
	}
	if err := decodeJSON(params, &p); err != nil {
		return
	}
	d.mu.Lock()
	cb := d.prompts[p.Context]
	d.mu.Unlock()
	if cb != nil {
		cb(p.Message)
	}
	go func() {
		_, _ = d.call("browsingContext.handleUserPrompt", map[string]any{
			"context": p.Context, "accept": false,
		})
	}()
}

func (d *bidiDriver) NewTab(ctx context.Context) (tabHandle, error) {
	raw, err := d.call("browsingContext.create", map[string]any{"type": "tab"})
	if err != nil {
		return nil, fmt.Errorf("open tab: %w", err)
	}
	var res struct {
		Context string `json:"context"`
	}
	if err := decodeJSON(raw, &res); err != nil || res.Context == "" {
		return nil, fmt.Errorf("open tab: invalid response")
	}
	return &bidiTab{d: d, ctxID: res.Context}, nil
}

// ClearCookies hapus cookie+storage satu domain (storage.deleteCookies).
func (d *bidiDriver) ClearCookies(_ context.Context, domain string) error {
	_, err := d.call("storage.deleteCookies", map[string]any{
		"filter": map[string]any{"domain": domain},
	})
	if err != nil {
		return fmt.Errorf("clear cookies for %s: %w", domain, err)
	}
	return nil
}

func (d *bidiDriver) Close(reason string) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	pending := d.pending
	d.pending = map[uint64]chan bidiResp{}
	for _, ch := range pending {
		close(ch)
	}
	d.mu.Unlock()
	d.once.Do(func() { close(d.done) })
	d.wsMu.Lock()
	_ = d.conn.Close()
	d.wsMu.Unlock()
	if d.tree != nil {
		_ = d.tree.Kill()
	}
	d.log.Info("browser: firefox ditutup", "reason", reason)
}

func (d *bidiDriver) Family() Family { return FamilyFirefox }
func (d *bidiDriver) Binary() string { return d.bin }

// ---- tab -----------------------------------------------------------------

// bidiTab satu browsing context BiDi. Callback dialog diregistrasi via
// WatchPrompts (kontrak interface — manager memanggilnya tepat setelah
// tab dibuat).
type bidiTab struct {
	d        *bidiDriver
	ctxID    string
	promptMu sync.Mutex
}

// callWrapper dengan contextID otomatis.
func (t *bidiTab) call(method string, params map[string]any) (json.RawMessage, error) {
	params["context"] = t.ctxID
	return t.d.call(method, params)
}

func (t *bidiTab) Navigate(_ context.Context, rawURL string, timeout time.Duration) (string, error) {
	// wait "complete" bisa lama di halaman berat — timeout client yang
	// membatasi; gagal → coba "interactive" sekali (SPA yang tak pernah
	// 'complete' tetap bisa di-snapshot).
	raw, err := t.call("browsingContext.navigate", map[string]any{"url": rawURL, "wait": "complete"})
	if err != nil {
		raw, err = t.call("browsingContext.navigate", map[string]any{"url": rawURL, "wait": "interactive"})
		if err != nil {
			return "", fmt.Errorf("navigate to %s: %w", rawURL, err)
		}
	}
	var res struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(raw, &res); err != nil || res.URL == "" {
		return rawURL, nil
	}
	return res.URL, nil
}

// EvalJS script.callFunction: js adalah arrow-function, args BiDi values.
func (t *bidiTab) EvalJS(_ context.Context, js string, args ...any) (json.RawMessage, error) {
	params := map[string]any{
		"functionDeclaration": js,
		"target":              map[string]any{"context": t.ctxID},
		"awaitPromise":        false,
		"resultOwnership":     "none",
	}
	argv := make([]map[string]any, 0, len(args))
	for _, a := range args {
		argv = append(argv, bidiArg(a))
	}
	params["arguments"] = argv

	raw, err := t.call("script.callFunction", params)
	if err != nil {
		return nil, fmt.Errorf("eval js: %w", err)
	}
	// callFunction result: {type:"success", result:{...}} | {type:"exception", ...}
	var res struct {
		Type      string          `json:"type"`
		Result    json.RawMessage `json:"result"`
		Exception struct {
			Text string `json:"text"`
		} `json:"exception"`
	}
	if err := decodeJSON(raw, &res); err != nil {
		return nil, fmt.Errorf("parse callFunction result: %w", err)
	}
	if res.Type == "exception" {
		return nil, fmt.Errorf("eval js error: %s", res.Exception.Text)
	}
	return decodeBidiValue(res.Result)
}

// bidiArg serialisasi argumen JS sederhana ke bentuk BiDi.
func bidiArg(a any) map[string]any {
	switch v := a.(type) {
	case string:
		return map[string]any{"type": "string", "value": v}
	case bool:
		return map[string]any{"type": "boolean", "value": v}
	case int:
		return map[string]any{"type": "number", "value": float64(v)}
	case int64:
		return map[string]any{"type": "number", "value": float64(v)}
	case float64:
		return map[string]any{"type": "number", "value": v}
	default:
		b, _ := json.Marshal(a)
		return map[string]any{"type": "string", "value": string(b)}
	}
}

// locate center koordinat pusat elemen (scrollIntoView dulu) — dipakai
// Click. null berarti elemen tidak ada.
func (t *bidiTab) locate(ref string) (float64, float64, error) {
	raw, err := t.EvalJS(context.Background(),
		`(ref) => {
		  const el = document.querySelector('[data-a1337-ref='+JSON.stringify(ref)+']');
		  if (!el) return null;
		  el.scrollIntoView({block: 'center', inline: 'center'});
		  const r = el.getBoundingClientRect();
		  return {x: Math.round(r.x + r.width/2), y: Math.round(r.y + r.height/2)};
		}`, ref)
	if err != nil {
		return 0, 0, err
	}
	var pos *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	if err := decodeJSON(raw, &pos); err != nil {
		return 0, 0, fmt.Errorf("parse element position: %w", err)
	}
	if pos == nil {
		return 0, 0, fmt.Errorf("element no longer exists (stale ref)")
	}
	return pos.X, pos.Y, nil
}

func (t *bidiTab) Click(_ context.Context, ref string) error {
	x, y, err := t.locate(ref)
	if err != nil {
		return err
	}
	// Pointer trusted: BiDi input.performActions (setara click CDP).
	_, err = t.d.call("input.performActions", map[string]any{
		"context": t.ctxID,
		"actions": []map[string]any{{
			"type":       "pointer",
			"id":         "a1337-mouse",
			"parameters": map[string]any{"pointerType": "mouse"},
			"actions": []map[string]any{
				{"type": "pointerMove", "x": int(x), "y": int(y), "origin": "viewport"},
				{"type": "pointerDown", "button": 0},
				{"type": "pointerUp", "button": 0},
			},
		}},
	})
	if err != nil {
		return fmt.Errorf("click: %w", err)
	}
	return nil
}

func (t *bidiTab) Type(_ context.Context, ref, text string, pressEnter bool) error {
	// Fokus dulu — kedua jalur keystroke maupun value-set butuh ini.
	raw, err := t.EvalJS(context.Background(),
		`(ref) => {
		  const el = document.querySelector('[data-a1337-ref='+JSON.stringify(ref)+']');
		  if (!el) return null;
		  el.focus();
		  return el.tagName.toLowerCase();
		}`, ref)
	if err != nil {
		return err
	}
	var tag *string
	if err := decodeJSON(raw, &tag); err != nil {
		return err
	}
	if tag == nil {
		return fmt.Errorf("element no longer exists (stale ref)")
	}
	if *tag == "select" {
		return errors.New("element is a <select> — use click (setting select value not supported yet)")
	}

	if len([]rune(text)) <= typeKeystrokesMax {
		// Trusted keystroke: satu command performActions berisi seluruh
		// karakter + opsional Enter.
		var keys []map[string]any
		for _, r := range text {
			k := string(r)
			keys = append(keys,
				map[string]any{"type": "keyDown", "value": k},
				map[string]any{"type": "keyUp", "value": k},
			)
		}
		if pressEnter {
			keys = append(keys,
				map[string]any{"type": "keyDown", "value": "Enter"},
				map[string]any{"type": "keyUp", "value": "Enter"},
			)
		}
		_, err = t.d.call("input.performActions", map[string]any{
			"context": t.ctxID,
			"actions": []map[string]any{{"type": "key", "id": "a1337-key", "actions": keys}},
		})
		return err
	}

	// Teks panjang: value-setter asli elemen + event input/change —
	// jalur yang sama dipakai testing-library; React/Vue menerima.
	raw, err = t.EvalJS(context.Background(),
		`(ref, text) => {
		  const el = document.querySelector('[data-a1337-ref='+JSON.stringify(ref)+']');
		  if (!el) return false;
		  const proto = Object.getPrototypeOf(el);
		  const setter = Object.getOwnPropertyDescriptor(proto, 'value');
		  if (setter && setter.set) setter.set.call(el, text); else el.value = text;
		  el.dispatchEvent(new Event('input', {bubbles: true}));
		  el.dispatchEvent(new Event('change', {bubbles: true}));
		  return true;
		}`, ref, text)
	if err != nil {
		return err
	}
	var ok bool
	if err := decodeJSON(raw, &ok); err != nil || !ok {
		return fmt.Errorf("failed to type text (element missing?)")
	}
	if pressEnter {
		_, err = t.d.call("input.performActions", map[string]any{
			"context": t.ctxID,
			"actions": []map[string]any{{"type": "key", "id": "a1337-key", "actions": []map[string]any{
				{"type": "keyDown", "value": "Enter"},
				{"type": "keyUp", "value": "Enter"},
			}}},
		})
	}
	return err
}

func (t *bidiTab) Screenshot(_ context.Context) ([]byte, error) {
	raw, err := t.call("browsingContext.captureScreenshot", map[string]any{})
	if err != nil {
		return nil, fmt.Errorf("screenshot: %w", err)
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := decodeJSON(raw, &res); err != nil || res.Data == "" {
		return nil, fmt.Errorf("screenshot: invalid response")
	}
	png, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		return nil, fmt.Errorf("screenshot: base64 decode: %w", err)
	}
	return png, nil
}

// ApplyCookies pasang cookies ter-scope ke target URL sebelum navigasi
// (replay auth profile). Value cookie tidak pernah di-log. Jalur utama:
// storage.setCookies BiDi. Firefox (terbukti sampai FF 158) belum
// mengimplementasikan command itu — fallback dua-fasa: buka origin
// sekali (request anonim), pasang cookie via document.cookie — tetap
// hidup di cookie jar origin itu — lalu navigasi Manager berikutnya
// yang membawanya.
func (t *bidiTab) ApplyCookies(ctx context.Context, targetURL string, cookies [][2]string) error {
	u, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("parse cookie url: %w", err)
	}
	secure := u.Scheme == "https"
	list := make([]map[string]any, 0, len(cookies))
	for _, c := range cookies {
		list = append(list, map[string]any{
			"name":     c[0],
			"value":    c[1],
			"domain":   u.Hostname(),
			"path":     "/",
			"secure":   secure,
			"httpOnly": false,
		})
	}
	if _, err := t.d.call("storage.setCookies", map[string]any{"cookies": list}); err == nil {
		return nil
	}

	if _, navErr := t.call("browsingContext.navigate", map[string]any{
		"context": t.ctxID, "url": targetURL, "wait": "interactive",
	}); navErr != nil {
		return fmt.Errorf("set cookies: origin-first fallback failed: %w", navErr)
	}
	pairsJSON, _ := json.Marshal(cookies)
	raw, err := t.EvalJS(ctx,
		`(pairsJSON, secure) => {
		  const pairs = JSON.parse(pairsJSON);
		  for (const [n, v] of pairs) {
		    document.cookie = n + '=' + v + '; path=/' + (secure ? '; Secure' : '');
		  }
		  return pairs.length;
		}`, string(pairsJSON), secure)
	if err != nil {
		return fmt.Errorf("set cookies: document.cookie fallback: %w", err)
	}
	var n int
	if err := decodeJSON(raw, &n); err != nil || n != len(cookies) {
		return fmt.Errorf("set cookies: fallback did not set all cookies")
	}
	return nil
}

// URLTitle via satu eval — getTree BiDi tidak menyertakan title.
func (t *bidiTab) URLTitle(_ context.Context) (string, string, error) {
	raw, err := t.EvalJS(context.Background(), `() => ({url: location.href, title: document.title})`)
	if err != nil {
		return "about:blank", "", err
	}
	var info struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if err := decodeJSON(raw, &info); err != nil {
		return "about:blank", "", err
	}
	return info.URL, info.Title, nil
}

// WatchPrompts registrasi callback dialog ke driver — manager memanggil
// sekali setelah tab dibuat; teks dialog mengalir ke sesi via callback.
func (t *bidiTab) WatchPrompts(onPrompt func(msg string)) {
	t.promptMu.Lock()
	t.d.mu.Lock()
	t.d.prompts[t.ctxID] = onPrompt
	t.d.mu.Unlock()
	t.promptMu.Unlock()
}

func (t *bidiTab) Close(_ context.Context) error {
	_, err := t.d.call("browsingContext.close", map[string]any{})
	if err != nil {
		// Tab mungkin sudah mati (navigasi/crash) — bukan fatal.
		t.d.log.Debug("browser: close tab BiDi", "err", err)
	}
	t.d.mu.Lock()
	delete(t.d.prompts, t.ctxID)
	t.d.mu.Unlock()
	return nil
}

// ---- helper ---------------------------------------------------------------

func mkProfileDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create browser profile: %w", err)
	}
	return nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
