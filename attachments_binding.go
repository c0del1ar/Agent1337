package main

// attachments_binding.go — binding lampiran: dialog pilih file/folder,
// deteksi kind, dan registrasi live-reference (tanpa menyalin file).

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

// ============ attachments ============

// AttachmentInfo payload AttachmentPick.
type AttachmentInfo struct {
	ID               string `json:"id"`
	Filename         string `json:"filename"`
	Path             string `json:"path"`
	SizeBytes        int64  `json:"sizeBytes"`
	LineCount        int64  `json:"lineCount"`
	Kind             string `json:"kind,omitempty"` // targets | sample (M-A)
	Excerpt          string `json:"excerpt,omitempty"`
	ExcerptTruncated bool   `json:"excerptTruncated,omitempty"`
}

// maxImageAttachmentBytes membatasi ukuran lampiran gambar: gambar
// di-encode base64 DAN dikirim utuh ke provider setiap giliran —
// file 10 MB sudah berarti request ~13 MB sebelum ada teks apa pun.
const maxImageAttachmentBytes = 10 << 20

// imageMIMEByExt: ekstensi yang diterima untuk lampiran gambar (vision).
// Pemeriksaan identik dengan agent.imageDataURL — file yang lolos dialog
// pasti bisa di-encode jadi data URI.
var imageMIMEByExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true,
}

// AttachmentPick membuka file dialog, mendaftarkan file sebagai
// live-reference ke path aslinya (tidak menyalin — D3), dan merekamnya.
// kind: "auto" (deteksi dari isi file — tombol attach global) atau
// targets|sample|image secara eksplisit. Reference mode stages a file without
// preparing an excerpt or image payload. convID scopes the draft preview to
// the conversation that opened the picker. It is empty for a new chat draft.
func (a *App) AttachmentPick(kind, convID string) (*AttachmentInfo, error) {
	auto := kind == "auto"
	if kind != "targets" && kind != "sample" && kind != "image" && kind != "reference" && !auto {
		kind = "targets"
	}
	var filters []wailsruntime.FileFilter
	title := "Attach target file"
	switch kind {
	case "auto", "reference":
		title = "Attach file"
		if kind == "reference" {
			title = "Attach file as reference"
		}
		filters = []wailsruntime.FileFilter{
			{DisplayName: "All files", Pattern: "*"},
		}
	case "targets":
		filters = []wailsruntime.FileFilter{
			{DisplayName: "Target list (*.txt, *.csv, *.lst)", Pattern: "*.txt;*.csv;*.lst;*"},
		}
	case "image":
		// Vision (PLAN/13 §5 #4): screenshot/foto yang dikirim ke model
		// sebagai image part — bukan sekadar file untuk tool.
		title = "Attach image (vision)"
		filters = []wailsruntime.FileFilter{
			{DisplayName: "Images (*.png, *.jpg, *.webp, *.gif)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif"},
		}
	default:
		// Sampel (M-A): biner/dokumen apa pun — EXE, ELF, log, dump.
		title = "Attach sample file"
		filters = []wailsruntime.FileFilter{
			{DisplayName: "All files", Pattern: "*"},
		}
	}
	path, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title:   title,
		Filters: filters,
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancel
	}
	if auto {
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil || gateway.DeniedPath(a.ctx, a.db, path) != "" || gateway.DeniedPath(a.ctx, a.db, canonical) != "" {
			return nil, fmt.Errorf("the selected file is unavailable or protected")
		}
		kind, err = classifyAttachment(canonical)
		if err != nil {
			return nil, err
		}
	}
	return a.registerPickedAttachment(path, kind, convID)
}

func (a *App) registerPickedAttachment(path, kind, convID string) (*AttachmentInfo, error) {
	attachment, err := a.registerAttachment(path, kind)
	if err == nil && attachment.Kind != "folder" {
		a.draftPreviewOwners.Store(attachment.ID, convID)
	}
	return attachment, err
}

// AttachmentPickFolder membuka dialog folder dan mendaftarkannya sebagai
// attachment kind "folder" — root kerja agentic (CTF challenge, proyek
// kode): file di bawahnya dibaca/diedit tool harness lewat referensi
// "folder/rel-path", tanpa menyalin apa pun.
func (a *App) AttachmentPickFolder(convID string) (*AttachmentInfo, error) {
	path, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Attach working folder",
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancel
	}
	_ = convID // folder didaftarkan apa adanya; convID disimpan untuk simetri binding
	return a.registerAttachment(path, "folder")
}

// classifyAttachment menentukan kind lampiran dari file yang user pilih —
// inti tombol attach global: folder → folder, gambar → vision, teks →
// daftar target, sisanya → sampel biner. Keputusan ini hanya memilih CARA
// lampiran disajikan ke model (image part / konteks teks / referensi tool
// file); semua kind tetap bisa dirujuk file tool lewat nama filenya.
func classifyAttachment(path string) (string, error) {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return "folder", nil
	}
	if imageMIMEByExt[strings.ToLower(filepath.Ext(path))] {
		return "image", nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 64*1024)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", err
	}
	if looksLikeText(head[:n]) {
		return "targets", nil
	}
	return "sample", nil
}

// looksLikeText: valid UTF-8 tanpa NUL byte — cukup untuk membedakan
// daftar target / dump teks dari biner (UTF-16, EXE, arsip semua punya
// NUL atau tidak valid UTF-8).
func looksLikeText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c == 0 {
			return false
		}
	}
	return true
}

// importAttachment MENDAFTARKAN file/folder sebagai attachment TANPA
// menyalin (alur kerja agentic — file tetap di path aslinya dan dibaca
// langsung dari sana): hitung metadata + SHA-256 snapshot saat attach
// (drift antara snapshot dan isi live terdeteksi lewat sample_meta),
// lalu rekam ke DB. Folder (kind "folder") tidak di-hash.
//
// Batas keamanan model TIDAK berubah dari hilangnya salinan: model hanya
// bisa menyebut attachment lewat nama/att:<id> (himpunan tertutup yang
// di-resolve gateway) — path asli tidak pernah masuk konteks model.
func (a *App) registerAttachment(src, kind string) (*AttachmentInfo, error) {
	referenceOnly := kind == "reference"
	if referenceOnly {
		kind = "sample"
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		return nil, err
	}
	src, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	if gateway.DeniedPath(a.ctx, a.db, abs) != "" || gateway.DeniedPath(a.ctx, a.db, src) != "" {
		return nil, fmt.Errorf("this path is protected in Security & Privacy")
	}
	st, err := os.Stat(src)
	if err != nil {
		return nil, err
	}

	var size int64
	var lines int64
	shaHex := ""
	switch {
	case st.IsDir():
		if kind != "folder" {
			return nil, fmt.Errorf("%s adalah folder — lampirkan sebagai folder", filepath.Base(src))
		}
		size = 0
	case kind == "folder":
		return nil, fmt.Errorf("%s adalah file — lampirkan sebagai file", filepath.Base(src))
	default:
		f, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		size, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return nil, err
		}
		shaHex = hex.EncodeToString(h.Sum(nil))

		if kind == "targets" {
			f, err := os.Open(src)
			if err != nil {
				return nil, err
			}
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				line := bytes.TrimSpace(sc.Bytes())
				if len(line) > 0 && line[0] != '#' {
					lines++
				}
			}
			if err := sc.Err(); err != nil {
				f.Close()
				return nil, err
			}
			f.Close()
		}
		if kind == "image" {
			if size > maxImageAttachmentBytes {
				return nil, fmt.Errorf("the image exceeds the %d MiB sharing limit. Choose Attach file as reference to attach it", maxImageAttachmentBytes>>20)
			}
			if !imageMIMEByExt[strings.ToLower(filepath.Ext(src))] {
				return nil, fmt.Errorf("format gambar tidak didukung (png/jpeg/webp/gif)")
			}
		}
	}

	id := "a_" + ulid.Make().String()
	att := store.Attachment{
		ID: id, Filename: filepath.Base(src), Path: src,
		SHA256: shaHex, SizeBytes: size,
		LineCount: lines, Kind: kind, CreatedAt: time.Now().Unix(),
	}
	if err := a.db.InsertAttachment(a.ctx, att); err != nil {
		return nil, err
	}
	info := &AttachmentInfo{ID: att.ID, Filename: att.Filename, Path: att.Path, SizeBytes: att.SizeBytes, LineCount: att.LineCount, Kind: att.Kind}
	if !referenceOnly && !st.IsDir() && kind != "image" && supportsChatTextFilename(src) {
		excerpt, truncated, err := a.readChatText(src, maxChatExcerpt)
		if err == nil {
			info.Excerpt, info.ExcerptTruncated = excerpt, truncated
		}
	}
	return info, nil
}
