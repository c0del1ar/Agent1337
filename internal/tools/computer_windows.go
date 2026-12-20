//go:build windows

package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// windowsComputerBackend menjalankan aksi lewat PowerShell + user32 /
// System.Windows.Forms. Nilai dari model selalu diteruskan lewat env
// (A1337_*) — tidak pernah ditanam ke teks skrip, jadi tidak ada
// permukaan injeksi command.
type windowsComputerBackend struct{}

func newComputerBackend() (computerBackend, error) { return windowsComputerBackend{}, nil }

func runPowerShell(ctx context.Context, script string, env map[string]string) ([]byte, error) {
	c := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	c.Env = append(os.Environ(), "A1337_PS=1")
	for k, v := range env {
		c.Env = append(c.Env, k+"="+v)
	}
	var out, errb bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg != "" {
			return nil, fmt.Errorf("powershell: %v: %s", err, msg)
		}
		return nil, fmt.Errorf("powershell: %w", err)
	}
	return out.Bytes(), nil
}

const psInputHeader = `Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public class A1337Input {
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int X, int Y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint dwFlags, uint dx, uint dy, int dwData, UIntPtr dwExtraInfo);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
}
"@
[A1337Input]::SetProcessDPIAware() | Out-Null
`

func (windowsComputerBackend) Screenshot(ctx context.Context) ([]byte, error) {
	script := `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
$ms = New-Object System.IO.MemoryStream
$bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
[Convert]::ToBase64String($ms.ToArray())
`
	out, err := runPowerShell(ctx, script, nil)
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(string(out))
	raw = strings.ReplaceAll(raw, "\r", "")
	raw = strings.ReplaceAll(raw, "\n", "")
	pngBytes, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("computer_screenshot windows: decode png: %w", err)
	}
	return pngBytes, nil
}

func (windowsComputerBackend) Move(ctx context.Context, x, y int) error {
	script := psInputHeader + `if (-not [A1337Input]::SetCursorPos([int]$env:A1337_X, [int]$env:A1337_Y)) { exit 1 }`
	_, err := runPowerShell(ctx, script, map[string]string{
		"A1337_X": strconv.Itoa(x), "A1337_Y": strconv.Itoa(y),
	})
	return err
}

func (windowsComputerBackend) Click(ctx context.Context, x, y int, button string, double bool) error {
	down, up := "0x0002", "0x0004"
	switch button {
	case "right":
		down, up = "0x0008", "0x0010"
	case "middle":
		down, up = "0x0020", "0x0040"
	}
	script := psInputHeader + fmt.Sprintf(`[A1337Input]::SetCursorPos([int]$env:A1337_X, [int]$env:A1337_Y) | Out-Null
$n = 1
if ($env:A1337_DOUBLE -eq "1") { $n = 2 }
for ($i = 0; $i -lt $n; $i++) {
  [A1337Input]::mouse_event(%s, 0, 0, 0, [UIntPtr]::Zero)
  [A1337Input]::mouse_event(%s, 0, 0, 0, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 80
}`, down, up)
	doubleFlag := "0"
	if double {
		doubleFlag = "1"
	}
	_, err := runPowerShell(ctx, script, map[string]string{
		"A1337_X": strconv.Itoa(x), "A1337_Y": strconv.Itoa(y), "A1337_DOUBLE": doubleFlag,
	})
	return err
}

func escapeSendKeysText(s string) string {
	repl := strings.NewReplacer(
		"+", "{+}", "^", "{^}", "%", "{%}", "~", "{~}",
		"(", "{(}", ")", "{)}", "{", "{{}", "}", "{}}",
		"[", "{[}", "]", "{]}",
		"\r\n", "{ENTER}", "\n", "{ENTER}", "\r", "{ENTER}",
	)
	return repl.Replace(s)
}

func (windowsComputerBackend) Type(ctx context.Context, text string) error {
	script := `Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.SendKeys]::SendWait($env:A1337_TEXT)`
	_, err := runPowerShell(ctx, script, map[string]string{
		"A1337_TEXT": escapeSendKeysText(text),
	})
	return err
}

func sendKeysChord(combo string) string {
	parts := strings.Split(combo, "+")
	mods := map[string]string{"ctrl": "^", "alt": "%", "shift": "+", "super": ""}
	keys := map[string]string{
		"Return": "{ENTER}", "Escape": "{ESC}", "BackSpace": "{BACKSPACE}",
		"Delete": "{DELETE}", "Tab": "{TAB}", "space": " ",
		"Up": "{UP}", "Down": "{DOWN}", "Left": "{LEFT}", "Right": "{RIGHT}",
		"Home": "{HOME}", "End": "{END}", "Prior": "{PGUP}", "Next": "{PGDN}",
	}
	var prefix string
	for _, m := range parts[:len(parts)-1] {
		prefix += mods[m]
	}
	key := parts[len(parts)-1]
	if k, ok := keys[key]; ok {
		return prefix + k
	}
	if strings.HasPrefix(key, "F") && len(key) > 1 {
		return prefix + "{" + key + "}"
	}
	if len(key) == 1 {
		if prefix == "" {
			return strings.ToLower(key)
		}
		return prefix + strings.ToLower(key)
	}
	return prefix + "{" + key + "}"
}

func (windowsComputerBackend) Key(ctx context.Context, combo string) error {
	script := `Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.SendKeys]::SendWait($env:A1337_KEYS)`
	_, err := runPowerShell(ctx, script, map[string]string{
		"A1337_KEYS": sendKeysChord(combo),
	})
	return err
}

func (windowsComputerBackend) Scroll(ctx context.Context, dx, dy int) error {
	script := psInputHeader + `$dy = [int]$env:A1337_DY
$dx = [int]$env:A1337_DX
if ($dy -ne 0) { [A1337Input]::mouse_event(0x0800, 0, 0, $dy * 120, [UIntPtr]::Zero) }
if ($dx -ne 0) { [A1337Input]::mouse_event(0x1000, 0, 0, $dx * 120, [UIntPtr]::Zero) }`
	_, err := runPowerShell(ctx, script, map[string]string{
		"A1337_DX": strconv.Itoa(dx), "A1337_DY": strconv.Itoa(dy),
	})
	return err
}

func (windowsComputerBackend) Windows(ctx context.Context) ([]string, error) {
	script := `Get-Process | Where-Object { $_.MainWindowTitle -ne "" } | ForEach-Object { $_.MainWindowTitle }`
	out, err := runPowerShell(ctx, script, nil)
	if err != nil {
		return nil, err
	}
	var titles []string
	for _, line := range strings.Split(string(out), "\n") {
		if t := strings.TrimSpace(strings.TrimSuffix(line, "\r")); t != "" {
			titles = append(titles, t)
		}
	}
	return titles, nil
}
