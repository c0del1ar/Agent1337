package main

// artifacts_binding.go — binding inspeksi artifact: jendela hexdump,
// preview PNG artifact di dalam workspace, dan preview baris awal file
// attachment. Semua baca-only dan ter-bound.

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ============ preview ============

// HexRow satu baris hexdump viewer (M-A, PLAN/10 §3 item 4).
type HexRow struct {
	Offset int64  `json:"offset"`
	Hex    string `json:"hex"`
	ASCII  string `json:"ascii"`
}

// HexDump metadata + jendela hex file artifact.
type HexDump struct {
	Path     string   `json:"path"`
	Filename string   `json:"filename"`
	Size     int64    `json:"size"`
	SHA256   string   `json:"sha256"`
	Offset   int64    `json:"offset"`
	Eof      bool     `json:"eof"`
	Rows     []HexRow `json:"rows"`
}

// hexChunkMax membatasi berapa byte yang dikirim ke UI per permintaan.
const hexChunkMax = 4096

// ArtifactHex membaca jendela file artifact sebagai hexdump — viewer
// ringan untuk artifact biner (M-A). Path wajib di dalam workspace.
// Konten TIDAK dieksekusi/di-parse: read-only metadata + bytes.
func (a *App) ArtifactHex(path string, offset, length int) (*HexDump, error) {
	if offset < 0 {
		offset = 0
	}
	if length <= 0 || length > hexChunkMax {
		length = hexChunkMax
	}
	f, abs, st, err := openCanonicalWorkspaceFile(a.workspace, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// SHA-256 streaming atas file utuh: viewer yang menampilkan hash yang
	// salah lebih buruk daripada yang tidak menampilkan sama sekali.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}

	if offset > int(st.Size()) {
		offset = int(st.Size())
	}
	if _, err := f.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	buf = buf[:n]

	dump := &HexDump{
		Path:     abs,
		Filename: filepath.Base(abs),
		Size:     st.Size(),
		SHA256:   hex.EncodeToString(h.Sum(nil)),
		Offset:   int64(offset),
		Eof:      offset+n >= int(st.Size()),
		Rows:     []HexRow{},
	}
	for i := 0; i < len(buf); i += 16 {
		end := i + 16
		if end > len(buf) {
			end = len(buf)
		}
		row := buf[i:end]
		hexPart := make([]string, 0, 16)
		var ascii strings.Builder
		for _, b := range row {
			hexPart = append(hexPart, fmt.Sprintf("%02x", b))
			if b >= 0x20 && b < 0x7f {
				ascii.WriteByte(b)
			} else {
				ascii.WriteByte('.')
			}
		}
		dump.Rows = append(dump.Rows, HexRow{
			Offset: int64(offset + i),
			Hex:    strings.Join(hexPart, " "),
			ASCII:  ascii.String(),
		})
	}
	return dump, nil
}

// ArtifactPreview membaca file PNG artifact (path wajib di workspace)
// dan mengembalikannya sebagai data URL untuk <img> di UI.
func (a *App) ArtifactPreview(path string) (string, error) {
	if !strings.HasSuffix(strings.ToLower(filepath.Clean(path)), ".png") {
		return "", fmt.Errorf("bukan file PNG")
	}
	f, _, st, err := openCanonicalWorkspaceFile(a.workspace, path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if st.Size() > 5<<20 {
		return "", fmt.Errorf("file terlalu besar untuk preview (maks 5 MB)")
	}
	data, err := io.ReadAll(io.LimitReader(f, (5<<20)+1))
	if err != nil {
		return "", err
	}
	if len(data) > 5<<20 {
		return "", fmt.Errorf("file terlalu besar untuk preview (maks 5 MB)")
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}

// AttachmentPreview mengembalikan maks 200 baris pertama file attachment
// (PLAN/05 §4.3 flyout preview) sebagai array string.
func (a *App) AttachmentPreview(attachmentID string) ([]string, error) {
	att, err := a.db.GetAttachment(a.ctx, attachmentID)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(att.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := make([]string, 0, 200)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() && len(out) < 200 {
		line := sc.Text()
		if len(line) > 200 {
			line = line[:200]
		}
		out = append(out, line)
	}
	return out, sc.Err()
}
