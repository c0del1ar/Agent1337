package browser

// driver_cdp.go — keluarga chromium (Chrome/Chromium/Brave/Edge/Vivaldi/
// Opera) via go-rod/CDP. Kode launch + tab dipindah utuh dari lapisan
// lama; perilaku tidak berubah — hanya disusun di balik kontrak driver
// supaya keluarga firefox (driver_bidi.go) bisa hidup di sampingnya.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// cdpDriver browser keluarga chromium.
type cdpDriver struct {
	bin        string
	headless   bool
	profileDir string
	log        *slog.Logger
	browser    *rod.Browser
}

// newCDPDriver luncurkan Chromium dengan profil persisten (lock dir:
// SATU instance per profil dir — manager di atas menjamin itu).
func newCDPDriver(bin string, headless bool, profileDir string, log *slog.Logger) (*cdpDriver, error) {
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return nil, fmt.Errorf("membuat profil browser: %w", err)
	}
	launch := launcher.New().
		Bin(bin).
		Headless(headless).
		UserDataDir(profileDir).
		NoSandbox(false)
	if os.Getenv("AGENT1337_CHROMIUM_NO_SANDBOX") == "1" {
		log.Warn("browser: menjalankan Chromium dengan --no-sandbox (kurang aman; dari env AGENT1337_CHROMIUM_NO_SANDBOX)")
		launch = launch.NoSandbox(true)
	}
	controlURL, err := launch.Launch()
	if err != nil {
		return nil, fmt.Errorf("gagal menjalankan Chromium: %w", err)
	}
	b := rod.New().ControlURL(controlURL)
	if err := b.Connect(); err != nil {
		return nil, fmt.Errorf("koneksi ke Chromium: %w", err)
	}
	log.Info("browser: chromium diluncurkan", "binary", bin, "headless", headless, "profile", profileDir)
	return &cdpDriver{bin: bin, headless: headless, profileDir: profileDir, log: log, browser: b}, nil
}

func (d *cdpDriver) NewTab(context.Context) (tabHandle, error) {
	page, err := d.browser.Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, fmt.Errorf("membuka tab: %w", err)
	}
	return &cdpTab{page: page}, nil
}

// ClearCookies hapus cookie+storage satu origin (logout platform).
func (d *cdpDriver) ClearCookies(_ context.Context, domain string) error {
	req := proto.StorageClearDataForOrigin{
		Origin:       "https://" + domain,
		StorageTypes: "cookies,local_storage,session_storage,indexeddb",
	}
	if err := req.Call(d.browser); err != nil {
		return fmt.Errorf("hapus cookie %s: %w", domain, err)
	}
	return nil
}

func (d *cdpDriver) Close(reason string) {
	_ = d.browser.Close()
	d.log.Info("browser: chromium ditutup", "reason", reason)
}

func (d *cdpDriver) Family() Family { return FamilyChromium }
func (d *cdpDriver) Binary() string { return d.bin }

// cdpTab satu tab/target CDP.
type cdpTab struct {
	page *rod.Page
}

func (t *cdpTab) Navigate(ctx context.Context, rawURL string, timeout time.Duration) (string, error) {
	p := t.page.Timeout(timeout)
	if err := p.Navigate(rawURL); err != nil {
		return "", fmt.Errorf("navigasi %s: %w", rawURL, err)
	}
	// load event lalu settle — keduanya best-effort di bawah timeout tab;
	// snapshot berikutnya adalah sumber kebenaran konten.
	_ = p.WaitLoad()
	_ = p.Timeout(settleTimeout).WaitStable(settleSample, settleSim)
	info, err := p.Info()
	if err != nil {
		return rawURL, nil // tab hidup tapi info gagal — URL yang diminta saja
	}
	return info.URL, nil
}

// EvalJS rod.Eval butuh bentuk arrow-function; hasil gson → JSON raw.
func (t *cdpTab) EvalJS(_ context.Context, js string, args ...any) (json.RawMessage, error) {
	res, err := t.page.Timeout(actionTimeout).Eval(js, args...)
	if err != nil {
		return nil, fmt.Errorf("eval js: %w", err)
	}
	raw, err := json.Marshal(res.Value)
	if err != nil {
		return nil, fmt.Errorf("serialisasi hasil eval: %w", err)
	}
	return raw, nil
}

func (t *cdpTab) Click(_ context.Context, ref string) error {
	p := t.page.Timeout(actionTimeout)
	el, err := p.Element(refSelector(ref))
	if err != nil {
		return err
	}
	if err := el.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return fmt.Errorf("klik: %w", err)
	}
	_ = p.Timeout(settleTimeout).WaitStable(settleSample, settleSim)
	return nil
}

func (t *cdpTab) Type(_ context.Context, ref, text string, pressEnter bool) error {
	p := t.page.Timeout(actionTimeout)
	el, err := p.Element(refSelector(ref))
	if err != nil {
		return err
	}
	if err := el.Focus(); err != nil {
		return err
	}
	if err := el.Input(text); err != nil {
		return fmt.Errorf("isi teks: %w", err)
	}
	if pressEnter {
		if err := t.page.Keyboard.Press(input.Enter); err != nil {
			return fmt.Errorf("enter: %w", err)
		}
		_ = p.Timeout(settleTimeout).WaitStable(settleSample, settleSim)
	}
	return nil
}

func (t *cdpTab) Screenshot(_ context.Context) ([]byte, error) {
	return t.page.Timeout(actionTimeout).Screenshot(false, nil)
}

// ApplyCookies pasang cookies ter-scope ke target URL sebelum navigasi
// (replay auth profile). Cookie value tidak pernah di-log di sini.
func (t *cdpTab) ApplyCookies(_ context.Context, targetURL string, cookies [][2]string) error {
	u, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("parse url cookie: %w", err)
	}
	secure := u.Scheme == "https"
	for _, c := range cookies {
		req := proto.NetworkSetCookie{
			Name:   c[0],
			Value:  c[1],
			Domain: u.Hostname(),
			Path:   "/",
			Secure: secure,
		}
		if _, err := req.Call(t.page); err != nil {
			return fmt.Errorf("set cookie %s: %w", c[0], err)
		}
	}
	return nil
}

func (t *cdpTab) URLTitle(_ context.Context) (string, string, error) {
	info, err := t.page.Info()
	if err != nil || info == nil {
		return "about:blank", "", err
	}
	return info.URL, info.Title, nil
}

// WatchPrompts langganan event dialog CDP: catat + dismiss otomatis.
// Satu goroutine per tab; bersih saat tab ditutup (ctx page cancel
// menutup stream event).
func (t *cdpTab) WatchPrompts(onPrompt func(msg string)) {
	wait := t.page.EachEvent(func(e *proto.PageJavascriptDialogOpening) bool {
		if onPrompt != nil {
			onPrompt(e.Message)
		}
		go func() { _ = (proto.PageHandleJavaScriptDialog{Accept: false}).Call(t.page) }()
		return false // langganan hidup selama tab hidup
	})
	go func() { wait() }() // dispatch event; selesai saat tab ditutup
}

func (t *cdpTab) Close(context.Context) error {
	return t.page.Close()
}
