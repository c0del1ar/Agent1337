package tools

import (
	"sync"
	"testing"

	"agent1337/internal/nativefirst"
	"agent1337/internal/registry"
)

// TestNativeFirstToolsExist menutup risiko tersembunyi di native-first:
// kalau nama tool di tabel §2b salah ketik, gateway akan mengarahkan
// model ke tool yang tidak pernah ada, dan model akan kehabisan jalan
// tanpa diagnostik yang jelas. Ini test yang menangkapnya.
func TestNativeFirstToolsExist(t *testing.T) {
	registerAllOnce.Do(RegisterAll)

	registered := make(map[string]bool)
	for _, tool := range registry.All() {
		registered[tool.Name] = true
	}
	// Daftar diambil dari rules themselves, bukan di-hardcode di sini:
	// kalau tabel §2b ditambah, test ini otomatis ikut menuntut tool-nya.
	for _, name := range nativefirst.TargetTools() {
		if !registered[name] {
			t.Errorf("nativefirst menyarankan %q, tapi tool itu tidak terdaftar di registry", name)
		}
	}
	if len(nativefirst.TargetTools()) == 0 {
		t.Fatal("tidak ada tool yang disyaratkan native-first")
	}
}

// RegisterAll mem-panic pada duplicate, jadi cukup sekali per proses test.
var registerAllOnce sync.Once

// TestShellRunNativeFirstHook memastikan hook NativeFirst pada manifest
// shell_run benar-benar terpasang dan meneruskan verdict dengan benar.
// Tanpa ini, gateway akan melihat NativeFirst == nil dan gate mati diam.
func TestShellRunNativeFirstHook(t *testing.T) {
	tool := ShellRun()
	if tool.NativeFirst == nil {
		t.Fatal("shell_run tidak memasang hook NativeFirst")
	}

	v := tool.NativeFirst(map[string]any{"command": "nmap -sV 10.0.0.1"})
	if !v.Match || v.Tool != "port_scan" || v.Binary != "nmap" {
		t.Errorf("nmap tidak diarahkan ke port_scan: %+v", v)
	}

	// Perintah majemuk harus tetap lolos.
	if v := tool.NativeFirst(map[string]any{"command": "curl -I https://x | grep nginx"}); v.Match {
		t.Errorf("pipeline seharusnya tidak di-match: %+v", v)
	}

	// Perintah yang tidak punya padanan native.
	if v := tool.NativeFirst(map[string]any{"command": "cat /etc/hosts"}); v.Match {
		t.Errorf("cat tidak punya padanan native tapi di-match: %+v", v)
	}

	// Param yang hilang harus aman, bukan panic.
	if v := tool.NativeFirst(map[string]any{}); v.Match {
		t.Errorf("command kosong tidak boleh match: %+v", v)
	}
	if v := tool.NativeFirst(map[string]any{"command": 123}); v.Match {
		t.Errorf("command non-string harus aman: %+v", v)
	}
}

// TestNativeFirstAndGateAreIndependent memastikan redirection native-first
// tidak menabrak gate risiko: keduanya keputusan terpisah. Perintah
// ffuf adalah "high" secara risiko tapi juga punya padanan native, dan
// 两者 harus bisa{~ coexist~} tanpa saling menimpa.
func TestNativeFirstAndGateAreIndependent(t *testing.T) {
	tool := ShellRun()
	params := map[string]any{"command": "ffuf -u https://x/FUZZ -w list.txt"}

	nf := tool.NativeFirst(params)
	gate := tool.Gate(params)
	if !nf.Match {
		t.Error("ffuf harus punya padanan native")
	}
	if gate.Level == "" {
		t.Error("gate harus tetap memberi level risiko")
	}
	// Gate high tidak boleh "menyembunyikan" redirection: keduanya
	// dikembalikan oleh hook terpisah.
	if gate.NeedsApproval() && nf.Tool == "" {
		t.Error("verdict high tidak boleh menghapus saran native")
	}
}

// TestNativeFirstMessageIsUserFacing memastikan pesan penolakan menyebut
// tool dan cara override, supaya user bisa memutuskan tanpa membuka log.
func TestNativeFirstMessageIsUserFacing(t *testing.T) {
	s, ok := nativefirst.Match("dirb https://x list.txt")
	if !ok {
		t.Fatal("dirb tidak dikenali")
	}
	msg := nativefirst.Message(s)
	for _, want := range []string{"dirb", "web_fuzz", "Settings"} {
		if !containsSubstring(msg, want) {
			t.Errorf("pesan tidak menyebut %q: %s", want, msg)
		}
	}
}

func containsSubstring(hay, needle string) bool {
	for i := 0; i+len(needle) <= len(hay); i++ {
		if hay[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
