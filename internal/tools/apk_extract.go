package tools

// apk_extract — inventaris APK Android (M-B lanjutan, PLAN/10 §2.2:
// "Manifest, permissions, classes/methods, native libs"). READ-ONLY:
// APK adalah ZIP; tidak ada eksekusi, tidak ada instalasi.
//
// Yang dilaporkan: entri zip (dex count, native lib per ABI, assets),
// permissions dari AndroidManifest.xml (binary AXML — string pool
// di-parse sesuai spec), penunjuk ke dex_analyze untuk isi classes.dex.
// Dekode manifest penuh (AXML tree) tidak diimplementasi — diakui
// jujur di Notes.

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"

	"agent1337/internal/registry"
)

// APKMaxPermissions cap daftar permission di artifact/rows.
const APKMaxPermissions = 100

// APKExtract membuat tool `apk_extract`.
func APKExtract() *registry.Tool {
	return &registry.Tool{
		Name:        "apk_extract",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Inventory an Android APK (ZIP): dex files, native libraries per ABI, assets, and permissions parsed from the binary AndroidManifest.xml string pool. Read-only; the APK is never executed. Deep manifest tree and dex content are out of scope — point dex_analyze at classes.dex for the code. Pass it as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "APK file reference, \"att:<attachment_id>\""},
		},
		Run: runAPKExtract,
	}
}

type apkReport struct {
	Filename     string   `json:"filename"`
	EntriesTotal int      `json:"entriesTotal"`
	DexFiles     []string `json:"dexFiles"`
	ABIs         []string `json:"abis"`
	NativeLibs   []string `json:"nativeLibs"`
	AssetsCount  int      `json:"assetsCount"`
	Permissions  []string `json:"permissions"`
	Notes        []string `json:"notes,omitempty"`
}

func runAPKExtract(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	name := filepath.Base(path)
	ev.Log("info", "APK inventory: "+name)

	st, err := f.Stat()
	if err != nil {
		return registry.Output{}, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		return registry.Output{}, fmt.Errorf("bukan ZIP/APK yang valid: %w", err)
	}

	rep := apkReport{Filename: name}
	var manifestXML []byte
	for _, zf := range zr.File {
		rep.EntriesTotal++
		base := filepath.Base(zf.Name)
		switch {
		case strings.HasPrefix(base, "classes") && strings.HasSuffix(base, ".dex"):
			rep.DexFiles = append(rep.DexFiles, zf.Name)
		case strings.HasPrefix(zf.Name, "lib/") && strings.HasSuffix(zf.Name, ".so"):
			rep.NativeLibs = append(rep.NativeLibs, zf.Name)
			// ABI = komponen kedua path lib/<abi>/...
			if parts := strings.Split(zf.Name, "/"); len(parts) >= 2 {
				if !containsStr(rep.ABIs, parts[1]) {
					rep.ABIs = append(rep.ABIs, parts[1])
				}
			}
		case strings.HasPrefix(zf.Name, "assets/") && !zf.FileInfo().IsDir():
			rep.AssetsCount++
		case zf.Name == "AndroidManifest.xml":
			raw, rerr := readZipEntry(zr, zf)
			if rerr == nil {
				manifestXML = raw
			} else {
				ev.Log("warn", "AndroidManifest.xml tidak terbaca: "+rerr.Error())
			}
		}
	}
	sort.Strings(rep.DexFiles)
	sort.Strings(rep.ABIs)
	sort.Strings(rep.NativeLibs)

	// Permissions dari string pool AXML. Bila manifest tidak terbaca,
	// tetap laporkan inventaris lain dengan catatan jujur.
	manifestNote := ""
	if manifestXML != nil {
		strs := axmlStringPool(manifestXML)
		seen := map[string]bool{}
		for _, s := range strs {
			if strings.HasPrefix(s, "android.permission.") && !seen[s] {
				seen[s] = true
				rep.Permissions = append(rep.Permissions, strings.TrimPrefix(s, "android.permission."))
			}
		}
		sort.Strings(rep.Permissions)
		if len(rep.Permissions) > APKMaxPermissions {
			rep.Permissions = rep.Permissions[:APKMaxPermissions]
		}
		if len(strs) == 0 {
			manifestNote = "string pool AXML tidak ter-decode — permissions mungkin terlewat"
		}
	} else {
		manifestNote = "AndroidManifest.xml tidak ada/tidak terbaca — permissions dilewati"
	}

	rep.Notes = []string{
		"read-only: APK tidak dieksekusi dan tidak diinstal",
		"dekode tree manifest penuh tidak diimplementasi — hanya string pool",
		"isi kode: jalankan dex_analyze pada classes.dex",
	}
	if manifestNote != "" {
		rep.Notes = append(rep.Notes, manifestNote)
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "apk_extract.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	ev.Progress(1, 1)
	ev.Counter("dex_files", int64(len(rep.DexFiles)))
	ev.Counter("native_libs", int64(len(rep.NativeLibs)))
	ev.Counter("permissions", int64(len(rep.Permissions)))
	ev.Counter("entries_total", int64(rep.EntriesTotal))

	ev.Row(registry.Row{Target: name, State: "inventory",
		Detail: fmt.Sprintf("dex=%d abi=%v libs=%d assets=%d entries=%d", len(rep.DexFiles), rep.ABIs, len(rep.NativeLibs), rep.AssetsCount, rep.EntriesTotal)})
	for _, p := range rep.Permissions {
		ev.Row(registry.Row{Target: name, State: "permission", Detail: p})
	}
	if len(rep.DexFiles) > 0 {
		ev.Row(registry.Row{Target: name, State: "next_step",
			Detail: strings.Join(rep.DexFiles, ", ") + " → dex_analyze untuk classes/methods/native methods"})
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "apk_extract", Status: "ok",
			Counters: map[string]int64{
				"dex_files":     int64(len(rep.DexFiles)),
				"native_libs":   int64(len(rep.NativeLibs)),
				"permissions":   int64(len(rep.Permissions)),
				"entries_total": int64(rep.EntriesTotal),
			},
			Samples: []string{fmt.Sprintf("%s: %d dex, %d permission, ABI %v", name, len(rep.DexFiles), len(rep.Permissions), rep.ABIs)},
			Notes:   rep.Notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "apk_extract.json", Kind: "json"}},
	}, nil
}

func readZipEntry(zr *zip.Reader, zf *zip.File) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 8<<20))
}

// Konstanta AXML string pool (ResStringPool spec).
const (
	poolHeaderSize = 28 // ResStringPool_header tanpa styles offset array? — header + offsets mulai di sini
	poolFlagUTF8   = 1 << 8
)

// axmlStringPool meng-parse chunk string pool binary AXML (spec:
// ResStringPool header — type 0x0001). Mendukung pool UTF-8 dan UTF-16.
// Return string utuh (termasuk non-permission) — caller yang menyaring.
func axmlStringPool(data []byte) []string {
	// ResChunk header: type(2) headerSize(2) size(4). Chunk pertama
	// biasanya 0x0003 (RES_XML_TYPE), diikuti string pool 0x0001.
	const (
		resXMLPoolType     = 0x0001
		resChunkHeaderSize = 8
		poolHeaderSize     = 28
		poolFlagUTF8       = 1 << 8
	)
	if len(data) < resChunkHeaderSize+poolHeaderSize {
		return nil
	}
	// Cari string pool: mulai offset 0, telusuri chunk hingga type 0x0001.
	off := 0
	for off+resChunkHeaderSize <= len(data) {
		chunkType := binary.LittleEndian.Uint16(data[off:])
		headerSize := binary.LittleEndian.Uint16(data[off+2:])
		chunkSize := int(binary.LittleEndian.Uint32(data[off+4:]))
		if chunkSize <= 0 || off+chunkSize > len(data) {
			return nil
		}
		if chunkType == resXMLPoolType {
			return parseStringPool(data[off:off+chunkSize], int(headerSize))
		}
		off += chunkSize
	}
	return nil
}

func parseStringPool(chunk []byte, headerSize int) []string {
	if len(chunk) < poolHeaderSize {
		return nil
	}
	stringCount := int(binary.LittleEndian.Uint32(chunk[8:]))
	flags := binary.LittleEndian.Uint32(chunk[16:])
	stringsStart := int(binary.LittleEndian.Uint32(chunk[20:]))
	isUTF8 := flags&poolFlagUTF8 != 0
	if stringCount <= 0 || stringCount > 100_000 || stringsStart > len(chunk) {
		return nil
	}

	// Offset array: uint32 per string, mulai setelah header chunk
	// (headerSize dari chunk; fallback 28 = ResStringPool_header standar).
	offsetsAt := headerSize
	if offsetsAt < poolHeaderSize || offsetsAt >= stringsStart {
		offsetsAt = poolHeaderSize
	}
	strData := chunk[stringsStart:]
	out := make([]string, 0, stringCount)
	for i := 0; i < stringCount; i++ {
		pos := offsetsAt + i*4
		if pos+4 > len(chunk) {
			break
		}
		so := int(binary.LittleEndian.Uint32(chunk[pos:]))
		if so >= len(strData) {
			continue
		}
		s := decodePoolString(strData[so:], isUTF8)
		out = append(out, s)
	}
	return out
}

// decodePoolString membaca satu entri: UTF-8 punya 2 length varint
// (char count, byte count); UTF-16 punya 1-2 varint (char count) lalu
// data UTF-16LE dengan terminator NUL 2-byte.
func decodePoolString(b []byte, isUTF8 bool) string {
	if isUTF8 {
		_, n1 := u16lenVarint(b)
		if n1 == 0 {
			return ""
		}
		byteLen, n2 := u16lenVarint(b[n1:])
		if n2 == 0 || n1+n2+byteLen > len(b) {
			return ""
		}
		return string(b[n1+n2 : n1+n2+byteLen])
	}
	charLen, n := u16lenVarint(b)
	if n == 0 || n+charLen*2 > len(b) {
		return ""
	}
	raw := b[n : n+charLen*2]
	u16s := make([]uint16, charLen)
	for i := range u16s {
		u16s[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return string(utf16.Decode(u16s))
}

// u16lenVarint baca varint 16-bit gaya AXML: 1 byte (<0x80) atau 2 byte
// (high bit tiap byte = continuation, 15-bit hasil). Mengembalikan
// nilai + jumlah byte terpakai.
func u16lenVarint(b []byte) (int, int) {
	if len(b) == 0 {
		return 0, 0
	}
	if b[0]&0x80 == 0 {
		return int(b[0]), 1
	}
	if len(b) < 2 {
		return 0, 0
	}
	return int(b[0]&0x7f)<<8 | int(b[1]), 2
}
