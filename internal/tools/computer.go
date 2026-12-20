package tools

// Tool kontrol komputer lokal (Linux + Windows, opt-in):
// computer_screenshot / computer_click / computer_move / computer_type /
// computer_key / computer_scroll / computer_windows.
//
// Gateway menolak seluruh tool computer_* kecuali setting
// `computer.enabled` = true. Semua aksi ber-RiskLevel high (ber-gate
// persetujuan di mode standard/cautious; full access melewati gate).
// Backend OS ada di computer_linux.go / computer_windows.go.

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/registry"
)

const (
	computerMaxCoord = 65535
	computerMaxText  = 8000
)

// computerBackend adalah adapter OS di balik tool computer_*.
type computerBackend interface {
	Screenshot(ctx context.Context) ([]byte, error)
	Move(ctx context.Context, x, y int) error
	Click(ctx context.Context, x, y int, button string, double bool) error
	Type(ctx context.Context, text string) error
	Key(ctx context.Context, combo string) error
	Scroll(ctx context.Context, dx, dy int) error
	Windows(ctx context.Context) ([]string, error)
}

func computerFromExtra(in registry.Input) (computerBackend, error) {
	if b, ok := in.Extra["computer_backend"].(computerBackend); ok && b != nil {
		return b, nil
	}
	return newComputerBackend()
}

func computerSummary(tool string, fields map[string]any, notes []string) registry.Output {
	if fields == nil {
		fields = map[string]any{}
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool: tool, Status: "ok", Fields: fields, Notes: notes,
	}}
}

// ComputerScreenshot menangkap layar utama ke PNG (bukti untuk user).
func ComputerScreenshot() *registry.Tool {
	return &registry.Tool{
		Name:      "computer_screenshot",
		Version:   "1.0.0",
		Category:  "computer",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNone,
		Description: "Capture the primary screen to a PNG file for the user (Attachments/computer/<conversation>/). " +
			"Requires computer control to be enabled in Settings → Shell & Security and user approval. " +
			"The PNG is not sent to the model.",
		Params: []registry.Param{},
		Run:    runComputerScreenshot,
	}
}

func runComputerScreenshot(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	raw, err := b.Screenshot(ctx)
	if err != nil {
		return registry.Output{}, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return registry.Output{}, fmt.Errorf("computer_screenshot: capture bukan PNG valid: %w", err)
	}
	ws, _ := in.Extra["workspace_path"].(string)
	if strings.TrimSpace(ws) == "" {
		return registry.Output{}, fmt.Errorf("computer_screenshot: workspace unknown — capture cancelled")
	}
	dir := filepath.Join(ws, "Attachments", "computer", in.ConvID)
	if in.ConvID == "" {
		dir = filepath.Join(ws, "Attachments", "computer")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return registry.Output{}, fmt.Errorf("computer_screenshot: folder: %w", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("computer_%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return registry.Output{}, fmt.Errorf("computer_screenshot: write: %w", err)
	}
	return computerSummary("computer_screenshot", map[string]any{
		"path": path, "width": cfg.Width, "height": cfg.Height, "bytes": len(raw),
	}, []string{"PNG saved as user-facing evidence — not model input."}), nil
}

// ComputerClick klik koordinat layar.
func ComputerClick() *registry.Tool {
	return &registry.Tool{
		Name:      "computer_click",
		Version:   "1.0.0",
		Category:  "computer",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNone,
		Description: "Click the mouse at screen coordinates (x, y). Requires computer control enabled + user approval. " +
			"Use computer_screenshot first to locate what you are clicking.",
		Params: []registry.Param{
			{Name: "x", Type: registry.ParamInt, Required: true,
				Description: "Screen X coordinate in pixels (0..65535)"},
			{Name: "y", Type: registry.ParamInt, Required: true,
				Description: "Screen Y coordinate in pixels (0..65535)"},
			{Name: "button", Type: registry.ParamEnum, Required: false, Default: "left",
				Enum: []string{"left", "right", "middle"}, Description: "Mouse button"},
			{Name: "double", Type: registry.ParamBool, Required: false, Default: false,
				Description: "Double-click when true"},
		},
		Run: runComputerClick,
	}
}

func runComputerClick(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	x := int(intParam(in.Params, "x", -1))
	y := int(intParam(in.Params, "y", -1))
	if err := validateComputerCoord(x, y); err != nil {
		return registry.Output{}, err
	}
	button := strings.ToLower(strParam(in.Params, "button", "left"))
	if button != "left" && button != "right" && button != "middle" {
		return registry.Output{}, fmt.Errorf("computer_click: button %q tidak dikenal (left|right|middle)", button)
	}
	double := boolParam(in.Params, "double", false)
	if err := b.Click(ctx, x, y, button, double); err != nil {
		return registry.Output{}, err
	}
	return computerSummary("computer_click", map[string]any{
		"x": x, "y": y, "button": button, "double": double,
	}, []string{"Click sent. Take a new screenshot to verify the result."}), nil
}

// ComputerMove memindahkan pointer mouse ke koordinat.
func ComputerMove() *registry.Tool {
	return &registry.Tool{
		Name:        "computer_move",
		Version:     "1.0.0",
		Category:    "computer",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputNone,
		Description: "Move the mouse pointer to screen coordinates (x, y). Requires computer control enabled + user approval.",
		Params: []registry.Param{
			{Name: "x", Type: registry.ParamInt, Required: true, Description: "Screen X coordinate in pixels (0..65535)"},
			{Name: "y", Type: registry.ParamInt, Required: true, Description: "Screen Y coordinate in pixels (0..65535)"},
		},
		Run: runComputerMove,
	}
}

func runComputerMove(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	x := int(intParam(in.Params, "x", -1))
	y := int(intParam(in.Params, "y", -1))
	if err := validateComputerCoord(x, y); err != nil {
		return registry.Output{}, err
	}
	if err := b.Move(ctx, x, y); err != nil {
		return registry.Output{}, err
	}
	return computerSummary("computer_move", map[string]any{"x": x, "y": y}, nil), nil
}

// ComputerType mengetik teks Unicode ke jendela yang sedang fokus.
func ComputerType() *registry.Tool {
	return &registry.Tool{
		Name:      "computer_type",
		Version:   "1.0.0",
		Category:  "computer",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNone,
		Description: "Type text into the currently focused window. Requires computer control enabled + user approval. " +
			"Text is bounded to 8000 bytes.",
		Params: []registry.Param{
			{Name: "text", Type: registry.ParamString, Required: true, Description: "Text to type"},
		},
		Run: runComputerType,
	}
}

func runComputerType(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	text := strParam(in.Params, "text", "")
	if text == "" {
		return registry.Output{}, fmt.Errorf("computer_type: text wajib diisi")
	}
	if len(text) > computerMaxText {
		return registry.Output{}, fmt.Errorf("computer_type: text %d byte melebihi batas %d", len(text), computerMaxText)
	}
	if strings.ContainsRune(text, 0) {
		return registry.Output{}, fmt.Errorf("computer_type: text memuat byte NUL")
	}
	if err := b.Type(ctx, text); err != nil {
		return registry.Output{}, err
	}
	return computerSummary("computer_type", map[string]any{
		"typed_chars": len([]rune(text)),
	}, []string{"Text typed into the focused window — verify with a screenshot."}), nil
}

// ComputerKey menekan kombinasi tombol (mis. "ctrl+c", "enter", "alt+tab").
func ComputerKey() *registry.Tool {
	return &registry.Tool{
		Name:      "computer_key",
		Version:   "1.0.0",
		Category:  "computer",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNone,
		Description: "Press a key chord on the keyboard, e.g. \"ctrl+c\", \"alt+tab\", \"enter\", \"f11\". " +
			"Modifiers: ctrl, alt, shift, super. Requires computer control enabled + user approval.",
		Params: []registry.Param{
			{Name: "combo", Type: registry.ParamString, Required: true,
				Description: "Key chord such as ctrl+c, shift+tab, alt+f4, enter"},
		},
		Run: runComputerKey,
	}
}

func runComputerKey(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	raw := strParam(in.Params, "combo", "")
	norm, err := normalizeKeyCombo(raw)
	if err != nil {
		return registry.Output{}, err
	}
	if err := b.Key(ctx, norm); err != nil {
		return registry.Output{}, err
	}
	return computerSummary("computer_key", map[string]any{"combo": norm}, nil), nil
}

// ComputerScroll menggulir dengan roda mouse di posisi pointer saat ini.
func ComputerScroll() *registry.Tool {
	return &registry.Tool{
		Name:      "computer_scroll",
		Version:   "1.0.0",
		Category:  "computer",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskHigh,
		InputKind: registry.InputNone,
		Description: "Scroll the mouse wheel at the current pointer position. Positive dy scrolls down, negative up; " +
			"dx scrolls horizontally. Requires computer control enabled + user approval.",
		Params: []registry.Param{
			{Name: "dy", Type: registry.ParamInt, Required: false, Default: 0, Min: int64Ptr(-100), Max: int64Ptr(100),
				Description: "Vertical wheel notches (-100..100); positive = down"},
			{Name: "dx", Type: registry.ParamInt, Required: false, Default: 0, Min: int64Ptr(-100), Max: int64Ptr(100),
				Description: "Horizontal wheel notches (-100..100); positive = right"},
		},
		Run: runComputerScroll,
	}
}

func runComputerScroll(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	dx := int(intParam(in.Params, "dx", 0))
	dy := int(intParam(in.Params, "dy", 0))
	if dx == 0 && dy == 0 {
		return registry.Output{}, fmt.Errorf("computer_scroll: dx atau dy harus bukan 0")
	}
	if dx < -100 || dx > 100 || dy < -100 || dy > 100 {
		return registry.Output{}, fmt.Errorf("computer_scroll: dx/dy di luar batas -100..100")
	}
	if err := b.Scroll(ctx, dx, dy); err != nil {
		return registry.Output{}, err
	}
	return computerSummary("computer_scroll", map[string]any{"dx": dx, "dy": dy}, nil), nil
}

// ComputerWindows mendaftar jendela dengan judul (target fokus/inspeksi).
func ComputerWindows() *registry.Tool {
	return &registry.Tool{
		Name:        "computer_windows",
		Version:     "1.0.0",
		Category:    "computer",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputNone,
		Description: "List visible top-level windows with titles. Requires computer control enabled + user approval.",
		Params:      []registry.Param{},
		Run:         runComputerWindows,
	}
}

func runComputerWindows(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	b, err := computerFromExtra(in)
	if err != nil {
		return registry.Output{}, err
	}
	titles, err := b.Windows(ctx)
	if err != nil {
		return registry.Output{}, err
	}
	if len(titles) > 100 {
		titles = titles[:100]
	}
	return computerSummary("computer_windows", map[string]any{
		"window_count": len(titles),
		"windows":      titles,
	}, nil), nil
}

func validateComputerCoord(x, y int) error {
	if x < 0 || y < 0 || x > computerMaxCoord || y > computerMaxCoord {
		return fmt.Errorf("computer: koordinat (%d,%d) di luar batas 0..%d", x, y, computerMaxCoord)
	}
	return nil
}

func int64Ptr(v int64) *int64 { return &v }

// normalizeKeyCombo memvalidasi dan menormalkan chord ke token gaya
// xdotool (modifier lowercase + nama tombol). Hanya tombol yang dikenal
// yang lolos — model tidak bisa menyelundupkan aksara bebas ke adapter.
func normalizeKeyCombo(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", fmt.Errorf("computer_key: combo wajib diisi")
	}
	parts := strings.Split(s, "+")
	if len(parts) > 5 {
		return "", fmt.Errorf("computer_key: combo terlalu panjang")
	}
	mods := map[string]string{
		"ctrl": "ctrl", "control": "ctrl",
		"alt": "alt", "option": "alt",
		"shift": "shift",
		"super": "super", "meta": "super", "win": "super", "cmd": "super",
	}
	keys := map[string]string{
		"enter": "Return", "return": "Return",
		"esc": "Escape", "escape": "Escape",
		"backspace": "BackSpace", "delete": "Delete", "del": "Delete",
		"tab": "Tab", "space": "space",
		"up": "Up", "down": "Down", "left": "Left", "right": "Right",
		"home": "Home", "end": "End",
		"pageup": "Prior", "pagedown": "Next",
	}
	for i := 1; i <= 24; i++ {
		keys[fmt.Sprintf("f%d", i)] = fmt.Sprintf("F%d", i)
	}
	for c := 'a'; c <= 'z'; c++ {
		keys[string(c)] = string(c)
	}
	for c := '0'; c <= '9'; c++ {
		keys[string(c)] = string(c)
	}
	var out []string
	var key string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return "", fmt.Errorf("computer_key: combo %q tidak valid", raw)
		}
		if k, ok := keys[p]; ok {
			if key != "" {
				return "", fmt.Errorf("computer_key: combo hanya boleh satu tombol utama")
			}
			key = k
			continue
		}
		if m, ok := mods[p]; ok {
			if key != "" {
				return "", fmt.Errorf("computer_key: modifier harus sebelum tombol utama")
			}
			out = append(out, m)
			continue
		}
		return "", fmt.Errorf("computer_key: token %q tidak dikenal", p)
	}
	if key == "" {
		return "", fmt.Errorf("computer_key: combo %q butuh satu tombol utama (mis. ctrl+c)", raw)
	}
	out = append(out, key)
	return strings.Join(out, "+"), nil
}
