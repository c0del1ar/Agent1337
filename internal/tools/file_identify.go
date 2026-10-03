package tools

// file_identify — identifikasi format file dari magic bytes + metadata
// aman (M-A vertical, persiapan domain RE di PLAN/10 §2.2).
//
// ATURAN domain RE (PLAN/10 §2.2): READ-ONLY — sampel TIDAK PERNAH
// dieksekusi. Tool ini hanya membaca byte, menghitung hash, dan membaca
// header. Tidak ada exec, tidak ada interpreter, tidak ada ekspansi arsip
// (zip bomb bukan risiko yang kita ambil).

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

// sampleMaxRead membatasi berapa byte yang dihitung untuk entropy supaya
// sampel raksasa tetap teranalisis (sampling, bukan baca penuh).
const sampleMaxRead = 64 << 20

// FileIdentify membuat tool `file_identify`.
func FileIdentify() *registry.Tool {
	return &registry.Tool{
		Name:        "file_identify",
		Version:     "1.0.0",
		Category:    "binary",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Identify a file sample without executing it: format by magic bytes, architecture from headers, sizes, SHA-256/SHA-1/MD5 hashes, and overall entropy (packed/encrypted hint). Read-only. Pass the sample as \"att:<attachment_id>\" from the user's message.",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Sample file reference, \"att:<attachment_id>\" from the user's message"},
		},
		Run: runFileIdentify,
	}
}

// fileIdentifyReport adalah isi artifact identify.json.
type fileIdentifyReport struct {
	Filename  string   `json:"filename"`
	SizeBytes int64    `json:"sizeBytes"`
	Format    string   `json:"format"`
	Details   []string `json:"details,omitempty"`
	Arch      string   `json:"arch,omitempty"`
	Endian    string   `json:"endian,omitempty"`
	Entropy   float64  `json:"entropy"`
	Packed    bool     `json:"packedHint"`
	PackedWhy string   `json:"packedHintWhy,omitempty"`
	SHA256    string   `json:"sha256"`
	SHA1      string   `json:"sha1"`
	MD5       string   `json:"md5"`
}

func runFileIdentify(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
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
	ev.Log("info", "menganalisis "+name+" (read-only, tidak dieksekusi)")

	// Hash streaming atas file utuh — tiga hash dalam satu pass.
	h256, h1, hmd5 := sha256.New(), sha1.New(), md5.New()
	size, err := io.Copy(io.MultiWriter(h256, h1, hmd5), f)
	if err != nil {
		return registry.Output{}, fmt.Errorf("hash sampel: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return registry.Output{}, err
	}

	rep := fileIdentifyReport{
		Filename:  name,
		SizeBytes: size,
		SHA256:    hex.EncodeToString(h256.Sum(nil)),
		SHA1:      hex.EncodeToString(h1.Sum(nil)),
		MD5:       hex.EncodeToString(hmd5.Sum(nil)),
	}

	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]

	rep.Format, rep.Details, rep.Arch, rep.Endian = sniffFormat(head, size)
	if rep.Format == "" {
		if isMostlyText(head) {
			rep.Format = "text/script"
		} else {
			rep.Format = "unknown"
		}
	}

	// Entropy total (sampling sampai 64 MB awal) dari awal file.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return registry.Output{}, err
	}
	ent, err := shannonEntropy(io.LimitReader(f, sampleMaxRead))
	if err != nil {
		return registry.Output{}, fmt.Errorf("entropy: %w", err)
	}
	rep.Entropy = math.Round(ent*1000) / 1000
	// Entropy mendekati 8 bit/byte = data terkompresi/terenkripsi acak.
	if rep.Entropy > 7.2 && size > 4096 {
		rep.Packed = true
		rep.PackedWhy = fmt.Sprintf("entropy %.3f mendekati maksimum — kandidat packed/encrypted", rep.Entropy)
	}

	ev.Progress(1, 1)
	ev.Counter("size_bytes", size)
	ev.Counter("entropy_milli", int64(rep.Entropy*1000))

	// Row per fakta utama — masuk task_results lewat emitter (SATU-satunya
	// jalur rows ke task_results; string biasa di variabel tidak pernah
	// sampai ke DB).
	ev.Row(registry.Row{Target: name, State: rep.Format, Detail: fmt.Sprintf("size=%d sha256=%s", size, shortHash(rep.SHA256))})
	ev.Row(registry.Row{Target: name, State: "entropy", Detail: fmt.Sprintf("%.3f/8.000", rep.Entropy)})
	if rep.Packed {
		ev.Row(registry.Row{Target: name, State: "packed_hint", Detail: rep.PackedWhy})
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "identify.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	notes := []string{
		"read-only: sampel tidak dieksekusi",
		"hash di atas adalah hash FILE (sama dengan sha256sum), bukan hash baris",
	}
	if rep.Packed {
		notes = append(notes, "entropy tinggi: lanjutkan dengan entropy_scan (M-B) untuk peta per-section")
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool:     "file_identify",
			Status:   "ok",
			Counters: map[string]int64{"size_bytes": size, "entropy_milli": int64(rep.Entropy * 1000)},
			Samples:  []string{fmt.Sprintf("%s: %s (%s)", name, rep.Format, rep.Arch)},
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{
			{Name: "identify.json", Kind: "json"},
		},
	}, nil
}

// sniffFormat mendeteksi format dari magic bytes + header khas.
func sniffFormat(head []byte, size int64) (format string, details []string, arch, endian string) {
	switch {
	case len(head) >= 4 && head[0] == 0x7f && string(head[1:4]) == "ELF":
		format = "ELF"
		if len(head) >= 20 {
			class := map[byte]string{1: "32-bit", 2: "64-bit"}[head[4]]
			data := map[byte]string{1: "little", 2: "big"}[head[5]]
			endian = data
			arch = class
			if machine, ok := elfMachine(head, data == "little"); ok {
				arch += " " + machine
			}
			details = append(details, "ELF class="+class+" data="+data)
		}
		// ZIP di dalam ELF/APK jarang relevan di sini; cukup ELF.
	case len(head) >= 2 && head[0] == 'M' && head[1] == 'Z':
		format = "PE/DOS"
		arch = parsePEMachine(head)
		details = append(details, "DOS header MZ")
		if arch != "" {
			details = append(details, "machine="+arch)
		}
		// ZIP yang dibungkus self-extracting: cek.
		if isZipTail(head) {
			details = append(details, "berisi data ZIP (self-extracting?)")
		}
	case len(head) >= 4 && ((head[0] == 0xfe && head[1] == 0xed && head[2] == 0xfa && head[3] == 0xce) ||
		(head[0] == 0xce && head[1] == 0xfa && head[2] == 0xed && head[3] == 0xfe) ||
		(head[0] == 0xfe && head[1] == 0xed && head[2] == 0xfa && head[3] == 0xcf) ||
		(head[0] == 0xcf && head[1] == 0xfa && head[2] == 0xed && head[3] == 0xfe)):
		format = "Mach-O"
		if head[0] == 0xfe && head[1] == 0xed {
			endian = "big"
		} else {
			endian = "little"
		}
		if head[3] == 0xcf {
			arch = "64-bit"
		} else {
			arch = "32-bit"
		}
	case len(head) >= 4 && string(head[0:4]) == "\xca\xfe\xba\xbe":
		format = "Java class"
	case len(head) >= 4 && string(head[0:4]) == "PK\x03\x04":
		format = "ZIP"
		details = append(details, "mungkin APK/JAR jika berisi AndroidManifest.xml/META-INF")
	case len(head) >= 4 && string(head[0:4]) == "%PDF":
		format = "PDF"
	case len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		format = "GZIP"
	case len(head) >= 3 && string(head[0:3]) == "BZh":
		format = "BZIP2"
		// Panjang slice harus sama dengan panjang literal, kalau tidak
	// perbandingan tidak pernah true dan format ini mati diam-diam.
	case len(head) >= 5 && string(head[0:5]) == "\xfd7zXZ":
		format = "XZ"
	case len(head) >= 6 && string(head[0:6]) == "Rar!\x1a\x07":
		format = "RAR"
	case len(head) >= 8 && string(head[0:8]) == "\x89PNG\r\n\x1a\n":
		format = "PNG"
	case len(head) >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff:
		format = "JPEG"
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		format = "WEBP"
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		format = "MP4/MOV (ISO BMFF)"
		if len(head) >= 12 {
			details = append(details, "brand="+string(head[8:12]))
		}
	case len(head) >= 4 && string(head[0:4]) == "OggS":
		format = "OGG"
	case len(head) >= 4 && string(head[0:4]) == "RIFF":
		format = "RIFF (WAV/AVI)"
	case len(head) >= 6 && string(head[0:6]) == "SQLite":
		format = "SQLite"
	case len(head) >= 5 && string(head[0:5]) == "<?xml":
		format = "XML"
	case len(head) >= 2 && head[0] == '#' && head[1] == '!':
		format = "script"
		if i := indexByteLimit(head, '\n', 128); i > 2 {
			details = append(details, "shebang: "+strings.TrimSpace(string(head[2:i])))
		}
	// Guard >= 4 wajib: case ini membaca head[2] dan head[3], sehingga
	// len>=2 membuat input "%P" (2 byte) panic index out of range.
	case len(head) >= 4 && head[0] == 0x25 && head[1] == 0x50 && head[2] == 0x53 && head[3] == 0x2d:
		format = "PostScript"
	case len(head) >= 4 && (string(head[0:4]) == "\x00asm" || string(head[0:4]) == "dex\n"):
		if head[0] == 0x00 {
			format = "WebAssembly"
		} else {
			format = "DEX (Android dalvik)"
		}
	case len(head) >= 2 && head[0] == 0x4d && head[1] == 0x5a:
		format = "PE/DOS"
	}
	return format, details, arch, endian
}

// parsePEMachine membaca field machine PE dari DOS header (offset e_lfanew).
func parsePEMachine(head []byte) string {
	if len(head) < 0x40 {
		return ""
	}
	off := int(binary.LittleEndian.Uint32(head[0x3c:0x40]))
	if off+6 > len(head) || off+6 > 512 {
		return ""
	}
	if string(head[off:off+4]) != "PE\x00\x00" {
		return ""
	}
	m := binary.LittleEndian.Uint16(head[off+4 : off+6])
	names := map[uint16]string{
		0x014c: "x86", 0x8664: "x86-64", 0x01c0: "ARM", 0xaa64: "ARM64",
		0x01c4: "ARMNT", 0x0200: "IA-64",
	}
	if name, ok := names[m]; ok {
		return name
	}
	return fmt.Sprintf("machine=0x%04x", m)
}

// elfMachine membaca e_machine dari ELF header.
func elfMachine(head []byte, little bool) (string, bool) {
	if len(head) < 20 {
		return "", false
	}
	var m uint16
	if little {
		m = binary.LittleEndian.Uint16(head[18:20])
	} else {
		m = binary.BigEndian.Uint16(head[18:20])
	}
	names := map[uint16]string{
		3: "x86", 62: "x86-64", 40: "ARM", 183: "AArch64",
		8: "MIPS", 20: "PowerPC", 21: "PPC64", 243: "RISC-V",
	}
	if name, ok := names[m]; ok {
		return name, true
	}
	return fmt.Sprintf("machine=0x%02x", m), true
}

// isZipTail mencari signature End-of-Central-Directory di head.
func isZipTail(head []byte) bool {
	return len(head) >= 4 && strings.Contains(string(head), "PK\x05\x06")
}

func indexByteLimit(b []byte, c byte, limit int) int {
	if limit > len(b) {
		limit = len(b)
	}
	for i := 0; i < limit; i++ {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// isMostlyText menebak file teks: mayoritas byte printable/whitespace.
func isMostlyText(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	printable := 0
	for _, b := range head {
		if b == '\n' || b == '\r' || b == '\t' || (b >= 0x20 && b < 0x7f) {
			printable++
		}
	}
	return printable*100/len(head) > 85
}

// shannonEntropy menghitung entropy byte (0-8 bit/byte) secara streaming.
func shannonEntropy(r io.Reader) (float64, error) {
	var counts [256]int64
	buf := make([]byte, 64*1024)
	var total int64
	for {
		n, err := r.Read(buf)
		for _, b := range buf[:n] {
			counts[b]++
		}
		total += int64(n)
		if err == io.EOF || n == 0 {
			break
		}
		if err != nil {
			return 0, err
		}
	}
	if total == 0 {
		return 0, nil
	}
	var ent float64
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / float64(total)
		ent -= p * math.Log2(p)
	}
	return ent, nil
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
