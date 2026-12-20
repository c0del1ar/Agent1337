//go:build linux

package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// linuxComputerBackend memakai helper sistem yang terpasang:
// xdotool (X11 pointer/keyboard), wtype (Wayland keyboard), grim atau
// ImageMagick import / scrot (screenshot), ydotool (Wayland pointer bila
// xdotool tidak tersedia). Error menyebut helper yang perlu dipasang.
type linuxComputerBackend struct{}

func newComputerBackend() (computerBackend, error) { return linuxComputerBackend{}, nil }

func lookTool(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func runCapture(ctx context.Context, path string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, path, args...)
	var out, errb bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg != "" {
			return nil, fmt.Errorf("%s: %v: %s", path, err, msg)
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out.Bytes(), nil
}

func (linuxComputerBackend) Screenshot(ctx context.Context) ([]byte, error) {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if grim := lookTool("grim"); grim != "" {
			return runCapture(ctx, grim, "-t", "png", "-")
		}
	}
	if imp := lookTool("import"); imp != "" {
		return runCapture(ctx, imp, "-window", "root", "png:-")
	}
	if scrot := lookTool("scrot"); scrot != "" {
		f, err := os.CreateTemp("", "a1337-scrot-*.png")
		if err != nil {
			return nil, err
		}
		name := f.Name()
		f.Close()
		defer os.Remove(name)
		if _, err := runCapture(ctx, scrot, "-o", name); err != nil {
			return nil, err
		}
		return os.ReadFile(name)
	}
	if grim := lookTool("grim"); grim != "" {
		return runCapture(ctx, grim, "-t", "png", "-")
	}
	return nil, fmt.Errorf("computer: no screenshot helper found — install grim (Wayland), ImageMagick `import`, or scrot (X11)")
}

func xdotoolPath() (string, error) {
	p := lookTool("xdotool")
	if p == "" {
		return "", fmt.Errorf("computer: xdotool not found — install xdotool for X11/Wayland-XWayland pointer/keyboard control")
	}
	return p, nil
}

func (linuxComputerBackend) Move(ctx context.Context, x, y int) error {
	if err := xdotoolOrYdotool(ctx, []string{"mousemove", strconv.Itoa(x), strconv.Itoa(y)}, []string{"mousemove", "--absolute", strconv.Itoa(x), strconv.Itoa(y)}); err != nil {
		return err
	}
	return nil
}

func xdotoolOrYdotool(ctx context.Context, xdoArgs, ydoArgs []string) error {
	if xdo := lookTool("xdotool"); xdo != "" {
		_, err := runCapture(ctx, xdo, xdoArgs...)
		return err
	}
	if ydo := lookTool("ydotool"); ydo != "" {
		_, err := runCapture(ctx, ydo, ydoArgs...)
		return err
	}
	return fmt.Errorf("computer: xdotool (X11) or ydotool (Wayland) is required for pointer control")
}

func mouseButtonCode(button string) string {
	switch button {
	case "right":
		return "3"
	case "middle":
		return "2"
	default:
		return "1"
	}
}

func (linuxComputerBackend) Click(ctx context.Context, x, y int, button string, double bool) error {
	if xdo := lookTool("xdotool"); xdo != "" {
		args := []string{"mousemove", strconv.Itoa(x), strconv.Itoa(y), "click"}
		if double {
			args = append(args, "--repeat", "2", "--delay", "100")
		}
		args = append(args, mouseButtonCode(button))
		if _, err := runCapture(ctx, xdo, args...); err != nil {
			return err
		}
		return nil
	}
	if ydo := lookTool("ydotool"); ydo != "" {
		if _, err := runCapture(ctx, ydo, "mousemove", "--absolute", strconv.Itoa(x), strconv.Itoa(y)); err != nil {
			return err
		}
		code := map[string]string{"left": "0xC0", "right": "0xC1", "middle": "0xC2"}[button]
		if code == "" {
			code = "0xC0"
		}
		clicks := 1
		if double {
			clicks = 2
		}
		for i := 0; i < clicks; i++ {
			if _, err := runCapture(ctx, ydo, "click", code); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("computer: xdotool (X11) or ydotool (Wayland) is required for click")
}

func (linuxComputerBackend) Type(ctx context.Context, text string) error {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if wt := lookTool("wtype"); wt != "" {
			_, err := runCapture(ctx, wt, "--", text)
			return err
		}
	}
	xdo, err := xdotoolPath()
	if err != nil {
		return err
	}
	_, err = runCapture(ctx, xdo, "type", "--delay", "12", "--", text)
	return err
}

func (linuxComputerBackend) Key(ctx context.Context, combo string) error {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if wt := lookTool("wtype"); wt != "" {
			parts := strings.Split(combo, "+")
			args := []string{}
			for _, m := range parts[:len(parts)-1] {
				args = append(args, "-M", m)
			}
			args = append(args, "-k", normalizeWtypeKey(parts[len(parts)-1]))
			_, err := runCapture(ctx, wt, args...)
			return err
		}
	}
	xdo, err := xdotoolPath()
	if err != nil {
		return err
	}
	_, err = runCapture(ctx, xdo, "key", "--clearmodifiers", combo)
	return err
}

func normalizeWtypeKey(k string) string {
	switch k {
	case "Return":
		return "Return"
	case "Escape":
		return "Escape"
	case "BackSpace":
		return "BackSpace"
	case "Prior":
		return "Page_Up"
	case "Next":
		return "Page_Down"
	}
	return k
}

func (linuxComputerBackend) Scroll(ctx context.Context, dx, dy int) error {
	xdo, err := xdotoolPath()
	if err != nil {
		return fmt.Errorf("computer: scroll needs xdotool (X11): %w", err)
	}
	click := func(button string, n int) error {
		for i := 0; i < n; i++ {
			if _, err := runCapture(ctx, xdo, "click", button); err != nil {
				return err
			}
		}
		return nil
	}
	if dy > 0 {
		if err := click("5", dy); err != nil {
			return err
		}
	} else if dy < 0 {
		if err := click("4", -dy); err != nil {
			return err
		}
	}
	if dx > 0 {
		if err := click("7", dx); err != nil {
			return err
		}
	} else if dx < 0 {
		if err := click("6", -dx); err != nil {
			return err
		}
	}
	return nil
}

func (linuxComputerBackend) Windows(ctx context.Context) ([]string, error) {
	if wm := lookTool("wmctrl"); wm != "" {
		out, err := runCapture(ctx, wm, "-l")
		if err != nil {
			return nil, err
		}
		var titles []string
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 4 {
				titles = append(titles, strings.Join(fields[3:], " "))
			}
		}
		return titles, nil
	}
	xdo, err := xdotoolPath()
	if err != nil {
		return nil, fmt.Errorf("computer: window list needs wmctrl or xdotool")
	}
	out, err := runCapture(ctx, xdo, "search", "--onlyvisible", "--name", ".*", "getwindowname", "%@")
	if err != nil {
		return []string{}, nil // no matching window is not an error
	}
	var titles []string
	for _, line := range strings.Split(string(out), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			titles = append(titles, t)
		}
	}
	return titles, nil
}
