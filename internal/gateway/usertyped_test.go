package gateway

// Path yang diketik user: jalur kedua menuju file di luar himpunan
// lampiran. Otorisasinya adalah teks pesan user sendiri — bukan tebakan
// model, bukan nama file lampiran, bukan path dari output tool.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// typedConv membuat percakapan dengan satu pesan user berisi teks.
func typedConv(t *testing.T, g *Gateway, text string) string {
	t.Helper()
	ctx := context.Background()
	conv, err := g.db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := g.db.InsertMessage(ctx, store.Message{
		ID: "m_" + conv.ID, ConversationID: conv.ID, Role: "user", Content: text,
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	return conv.ID
}

func TestTypedPathCandidates(t *testing.T) {
	dir := t.TempDir()
	withSpace := filepath.Join(dir, "Telegram Desktop")
	if err := os.MkdirAll(withSpace, 0o755); err != nil {
		t.Fatal(err)
	}
	vuln := filepath.Join(withSpace, "vuln.txt")
	if err := os.WriteFile(vuln, []byte("a.example\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		msg  string
		want string
	}{
		{"plain", "baca " + vuln, vuln},
		{"quoted", `baca "` + vuln + `" dong`, vuln},
		{"single quoted", "baca '" + vuln + "'", vuln},
		{"trailing punctuation", "ada di " + vuln + ".", vuln},
		{"trailing question", "apa isi " + vuln + "?", vuln},
		{"before comma", "file " + vuln + ", tolong analisa", vuln},
		{"with space in path", "cek " + vuln + " ya", vuln},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := typedPathCandidates(tc.msg)
			if len(got) != 1 || got[0] != vuln {
				t.Errorf("kandidat = %v, ingin [%s]", got, vuln)
			}
		})
	}

	// Path yang tidak ada di disk tidak pernah menjadi kandidat.
	if got := typedPathCandidates("baca " + filepath.Join(dir, "ghost.txt")); len(got) != 0 {
		t.Errorf("path hantu jadi kandidat: %v", got)
	}
	// URL dan "and/or" bukan path.
	if got := typedPathCandidates("lihat http://x/y and/or z"); len(got) != 0 {
		t.Errorf("teks non-path jadi kandidat: %v", got)
	}
}

func TestTypedPathTokenBoundary(t *testing.T) {
	if !containsPathToken("baca /a/bc dong", "/a/bc") {
		t.Error("path utuh tidak terdeteksi")
	}
	if containsPathToken("baca /a/bcd dong", "/a/bc") {
		t.Error("prefix dari path lain dianggap cocok")
	}
	if containsPathToken("baca /a/bc.txt", "/a/bc") {
		t.Error("ekstensi lain dianggap cocok")
	}
}

func TestTypedDirectoryWithTrailingSlashIsAuthorized(t *testing.T) {
	registerFSHarnessTools()
	g, _ := newBareGateway(t)
	ctx := context.Background()

	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// User menulis foldernya dengan pemisah di ujung.
	convID := typedConv(t, g, "cek folder "+dir+string(filepath.Separator))
	res := g.Execute(ctx, "read_file", map[string]any{"file": file}, convID, nil)
	if res.Status != "ok" {
		t.Fatalf("folder berakhiran pemisah: status = %s (%s)", res.Status, res.Error)
	}
}

func TestTypedRefMustLookAbsolute(t *testing.T) {
	// Nama file polos dan att:<id> tidak boleh ditafsirkan sebagai path
	// relatif terhadap cwd proses.
	for _, raw := range []string{"vuln.txt", "att:a_x", "sub/dir.txt", ""} {
		if looksAbsoluteRef(raw) {
			t.Errorf("%q dianggap path absolut", raw)
		}
	}
	for _, raw := range []string{"/tmp/x", "~/x", "'/tmp/x'"} {
		if !looksAbsoluteRef(raw) {
			t.Errorf("%q tidak dianggap path absolut", raw)
		}
	}
}

func TestReadFileFromUserTypedPathWithSpaces(t *testing.T) {
	registerFSHarnessTools()
	g, _ := newBareGateway(t)
	ctx := context.Background()

	// Kasus nyata: "Telegram Desktop" mengandung spasi.
	dir := filepath.Join(t.TempDir(), "Telegram Desktop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "vuln.txt")
	if err := os.WriteFile(file, []byte("https://a.example\nhttps://b.example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	convID := typedConv(t, g,
		"hey, can u find a 10 laravels site vulnerability in these list from '"+file+"'?")

	res := g.Execute(ctx, "read_file", map[string]any{"file": file}, convID, nil)
	if res.Status != "ok" {
		t.Fatalf("read path berspasi: status = %s (%s)", res.Status, res.Error)
	}
	if len(res.Summary.Notes) == 0 || !strings.Contains(res.Summary.Notes[0], "https://a.example") {
		t.Errorf("isi file tidak terbaca: %v", res.Summary.Notes)
	}
}

func TestReadFileFromUserTypedPath(t *testing.T) {
	registerFSHarnessTools()
	g, _ := newBareGateway(t)
	ctx := context.Background()

	dir := t.TempDir()
	file := filepath.Join(dir, "vuln.txt")
	if err := os.WriteFile(file, []byte("10.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	convID := typedConv(t, g, "baca "+file+" dan cari laravel")

	// Tanpa lampiran apa pun: path yang user ketik sendiri sah.
	res := g.Execute(ctx, "read_file", map[string]any{"file": file}, convID, nil)
	if res.Status != "ok" {
		t.Fatalf("read path yang diketik user: status = %s (%s)", res.Status, res.Error)
	}

	// Path yang TIDAK diketik user tetap ditolak walau ada di disk.
	other := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = g.Execute(ctx, "read_file", map[string]any{"file": other}, convID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak disebut user") {
		t.Errorf("path tak disebut: status = %s (%s), ingin ditolak", res.Status, res.Error)
	}

	// Percakapan lain tidak mewarisi otorisasi ini.
	otherConv := typedConv(t, g, "halo")
	res = g.Execute(ctx, "read_file", map[string]any{"file": file}, otherConv, nil)
	if res.Status != "rejected" {
		t.Errorf("percakapan lain: status = %s, ingin ditolak", res.Status)
	}

	// Tanpa convID (pemanggilan tanpa percakapan) juga ditolak.
	res = g.Execute(ctx, "read_file", map[string]any{"file": file}, "", nil)
	if res.Status != "rejected" {
		t.Errorf("tanpa convID: status = %s, ingin ditolak", res.Status)
	}
}

func TestTypedDirectoryAuthorizesChildren(t *testing.T) {
	registerFSHarnessTools()
	g, _ := newBareGateway(t)
	ctx := context.Background()

	dir := t.TempDir()
	sub := filepath.Join(dir, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.c")
	if err := os.WriteFile(file, []byte("int main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	convID := typedConv(t, g, "tolong analisa folder "+dir)

	res := g.Execute(ctx, "read_file", map[string]any{"file": file}, convID, nil)
	if res.Status != "ok" {
		t.Fatalf("file di bawah folder yang diketik: status = %s (%s)", res.Status, res.Error)
	}

	// Folder INDUK dari path yang diketik tidak ikut sah.
	parentFile := filepath.Join(filepath.Dir(dir), "sibling.txt")
	if err := os.WriteFile(parentFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = g.Execute(ctx, "read_file", map[string]any{"file": parentFile}, convID, nil)
	if res.Status != "rejected" {
		t.Errorf("path induk: status = %s, ingin ditolak", res.Status)
	}
}

func TestTypedPathHomeIsNotBlanketAuthorization(t *testing.T) {
	registerFSHarnessTools()
	g, _ := newBareGateway(t)
	ctx := context.Background()

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("tanpa home directory")
	}
	// Home adalah lampiran kind folder di beberapa alur; sebagai path
	// yang diketik, "~" tidak boleh membuka isinya.
	convID := typedConv(t, g, "cek ~ dan juga /etc")
	if _, ok := typedDirectoryContaining(g.userMessages(ctx, convID), filepath.Join(home, "anything")); ok {
		t.Error("home dianggap folder otorisasi")
	}
}

func TestUserTypedPathRespectsDenyList(t *testing.T) {
	registerFSHarnessTools()
	g, db := newBareGateway(t)
	ctx := context.Background()

	dir := t.TempDir()
	file := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(file, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, SettingPathDeny, settingJSON(t, dir)); err != nil {
		t.Fatal(err)
	}
	convID := typedConv(t, g, "baca "+file)

	res := g.Execute(ctx, "read_file", map[string]any{"file": file}, convID, nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "dilarang kebijakan deny list") {
		t.Errorf("deny list: status = %s (%s), ingin ditolak", res.Status, res.Error)
	}
}

func TestWriteFileToUserTypedNewPath(t *testing.T) {
	registerFSHarnessTools()
	g, db := newBareGateway(t)
	ctx := context.Background()
	if err := db.SetSetting(ctx, "agent.mode", `"full"`); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "report.md")
	convID := typedConv(t, g, "tulis hasilnya ke "+target)

	res := g.Execute(ctx, "write_file", map[string]any{
		"file": target, "content": "# hasil\n",
	}, convID, nil)
	if res.Status != "ok" {
		t.Fatalf("write ke path yang diketik user: status = %s (%s)", res.Status, res.Error)
	}
	got, err := os.ReadFile(target)
	// ParamString di-trim gateway, jadi newline ekor tidak ikut tersimpan.
	if err != nil || string(got) != "# hasil" {
		t.Errorf("isi file = %q, %v", got, err)
	}

	// Path yang tidak diketik user tetap ditolak.
	res = g.Execute(ctx, "write_file", map[string]any{
		"file": filepath.Join(dir, "other.md"), "content": "x",
	}, convID, nil)
	if res.Status != "rejected" {
		t.Errorf("write path asing: status = %s, ingin ditolak", res.Status)
	}
}

func TestHostlistExpandsUserTypedPath(t *testing.T) {
	g, _ := newBareGateway(t)
	ctx := context.Background()

	dir := t.TempDir()
	file := filepath.Join(dir, "hosts.txt")
	if err := os.WriteFile(file, []byte("10.0.0.1\n10.0.0.2 # catatan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	convID := typedConv(t, g, "scan isi "+file)

	hosts := registryHostlist(t, g, ctx, convID, file)
	if len(hosts) != 2 || hosts[0] != "10.0.0.1" || hosts[1] != "10.0.0.2" {
		t.Errorf("hostlist = %v, ingin [10.0.0.1 10.0.0.2]", hosts)
	}
}

// registryHostlist menjalankan finalizeTargets untuk param hostlist
// "targets" memakai tool tiruan, lalu mengembalikan hasil parse.
func registryHostlist(t *testing.T, g *Gateway, ctx context.Context, convID, value string) []string {
	t.Helper()
	tool := &registry.Tool{
		Name: "typed_hosts", Kind: registry.KindUtility, MaxTargets: 8,
		Params: []registry.Param{{Name: "targets", Type: registry.ParamHostlist}},
	}
	clean := map[string]any{"targets": value}
	if err := g.finalizeTargets(ctx, convID, tool, clean, nil); err != nil {
		t.Fatalf("finalizeTargets: %v", err)
	}
	out, _ := clean["targets"].([]string)
	return out
}
