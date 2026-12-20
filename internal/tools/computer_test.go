package tools

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

type fakeComputerBackend struct {
	calls   []string
	pngData []byte
	titles  []string
}

func (f *fakeComputerBackend) Screenshot(context.Context) ([]byte, error) {
	f.calls = append(f.calls, "screenshot")
	return f.pngData, nil
}
func (f *fakeComputerBackend) Move(_ context.Context, x, y int) error {
	f.calls = append(f.calls, "move:"+strconv.Itoa(x)+","+strconv.Itoa(y))
	return nil
}
func (f *fakeComputerBackend) Click(_ context.Context, x, y int, button string, double bool) error {
	d := "single"
	if double {
		d = "double"
	}
	f.calls = append(f.calls, "click:"+strconv.Itoa(x)+","+strconv.Itoa(y)+":"+button+":"+d)
	return nil
}
func (f *fakeComputerBackend) Type(_ context.Context, text string) error {
	f.calls = append(f.calls, "type:"+text)
	return nil
}
func (f *fakeComputerBackend) Key(_ context.Context, combo string) error {
	f.calls = append(f.calls, "key:"+combo)
	return nil
}
func (f *fakeComputerBackend) Scroll(_ context.Context, dx, dy int) error {
	f.calls = append(f.calls, "scroll:"+strconv.Itoa(dx)+","+strconv.Itoa(dy))
	return nil
}
func (f *fakeComputerBackend) Windows(context.Context) ([]string, error) {
	f.calls = append(f.calls, "windows")
	return f.titles, nil
}

func computerInput(extra map[string]any) registry.Input {
	if extra == nil {
		extra = map[string]any{}
	}
	return registry.Input{Extra: extra}
}

func TestComputerToolsParamValidationAndDispatch(t *testing.T) {
	ctx := context.Background()
	fake := &fakeComputerBackend{titles: []string{"Terminal", "Browser"}}
	in := computerInput(map[string]any{"computer_backend": fake})

	if _, err := ComputerMove().Run(ctx, registry.Input{Params: map[string]any{"x": float64(10), "y": float64(20)}, Extra: in.Extra}, nil); err != nil {
		t.Fatalf("move: %v", err)
	}
	if fake.calls[0] != "move:10,20" {
		t.Errorf("calls = %v", fake.calls)
	}
	if _, err := ComputerMove().Run(ctx, registry.Input{Params: map[string]any{"x": float64(-1), "y": float64(2)}, Extra: in.Extra}, nil); err == nil {
		t.Error("koordinat negatif harus ditolak")
	}
	if _, err := ComputerClick().Run(ctx, registry.Input{Params: map[string]any{
		"x": float64(5), "y": float64(6), "button": "right", "double": true,
	}, Extra: in.Extra}, nil); err != nil {
		t.Fatalf("click: %v", err)
	}
	if got := fake.calls[len(fake.calls)-1]; got != "click:5,6:right:double" {
		t.Errorf("click call = %q", got)
	}
	if _, err := ComputerClick().Run(ctx, registry.Input{Params: map[string]any{
		"x": float64(5), "y": float64(6), "button": "weird",
	}, Extra: in.Extra}, nil); err == nil {
		t.Error("button asing harus ditolak")
	}
	if _, err := ComputerType().Run(ctx, registry.Input{Params: map[string]any{"text": "hello"}, Extra: in.Extra}, nil); err != nil {
		t.Fatalf("type: %v", err)
	}
	if _, err := ComputerType().Run(ctx, registry.Input{Params: map[string]any{"text": strings.Repeat("a", computerMaxText+1)}, Extra: in.Extra}, nil); err == nil {
		t.Error("text terlalu panjang harus ditolak")
	}
	if _, err := ComputerKey().Run(ctx, registry.Input{Params: map[string]any{"combo": "Ctrl+Shift+Return"}, Extra: in.Extra}, nil); err != nil {
		t.Fatalf("key: %v", err)
	}
	if got := fake.calls[len(fake.calls)-1]; got != "key:ctrl+shift+Return" {
		t.Errorf("key call = %q", got)
	}
	for _, bad := range []string{"", "ctrl+", "ctrl+a+b", "ctrl+bogus", "a+b"} {
		if _, err := ComputerKey().Run(ctx, registry.Input{Params: map[string]any{"combo": bad}, Extra: in.Extra}, nil); err == nil {
			t.Errorf("combo %q harus ditolak", bad)
		}
	}
	if _, err := ComputerScroll().Run(ctx, registry.Input{Params: map[string]any{"dy": float64(3), "dx": float64(-2)}, Extra: in.Extra}, nil); err != nil {
		t.Fatalf("scroll: %v", err)
	}
	if got := fake.calls[len(fake.calls)-1]; got != "scroll:-2,3" {
		t.Errorf("scroll call = %q", got)
	}
	if _, err := ComputerScroll().Run(ctx, registry.Input{Params: map[string]any{}, Extra: in.Extra}, nil); err == nil {
		t.Error("scroll nol harus ditolak")
	}
	out, err := ComputerWindows().Run(ctx, registry.Input{Extra: in.Extra}, nil)
	if err != nil || out.Summary.Fields["window_count"] != 2 {
		t.Fatalf("windows: %+v %v", out.Summary.Fields, err)
	}
}

func TestComputerScreenshotSavesPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	img.Set(0, 0, color.RGBA{1, 2, 3, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	fake := &fakeComputerBackend{pngData: buf.Bytes()}
	ws := t.TempDir()
	in := registry.Input{
		ConvID: "c_priv",
		Extra:  map[string]any{"computer_backend": fake, "workspace_path": ws},
	}
	out, err := ComputerScreenshot().Run(context.Background(), in, nil)
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	path, _ := out.Summary.Fields["path"].(string)
	if !strings.Contains(path, filepath.Join("Attachments", "computer", "c_priv")) {
		t.Errorf("path = %q", path)
	}
	if out.Summary.Fields["width"] != 32 || out.Summary.Fields["height"] != 18 {
		t.Errorf("dimensi = %v x %v", out.Summary.Fields["width"], out.Summary.Fields["height"])
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("file screenshot tidak ada: %v", err)
	}
}
