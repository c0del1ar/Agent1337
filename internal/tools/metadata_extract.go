package tools

// metadata_extract — metadata dokumen OFFLINE dari sampel lampiran user:
// PDF (Info dict + XMP), OOXML (docx/xlsx/pptx: core/app props, deteksi
// makro), JPEG (EXIF: kamera, waktu, GPS), dan PNG (tEXt/zTXt/iTXt/eXIf).
// READ-ONLY: file hanya dibaca; tidak ada jaringan, tidak ada eksekusi.
//
// Fungsi inti extractMetadata(data, size) murni (tanpa I/O) supaya seluruh
// parser bisa di-fuzz sebagai satu target.

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"agent1337/internal/registry"
)

// metaExtractReadCap batas byte file yang dibaca (arsip OOXML butuh
// central directory di ekor — 16MB cukup untuk dokumen umum).
const metaExtractReadCap = 16 << 20

// metaMaxFields batas field yang dilaporkan ke model/report.
const metaMaxFields = 40

// MetadataExtract mengembalikan definisi tool `metadata_extract`.
func MetadataExtract() *registry.Tool {
	return &registry.Tool{
		Name:        "metadata_extract",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		MitreID:     "T1592",
		MitreName:   "Gather Victim Host Information",
		Description: "Offline document metadata from one attached sample: PDF Info dict + XMP, OOXML (docx/xlsx/pptx) core/app properties with macro detection, JPEG EXIF (camera, timestamps, GPS warning), PNG text/eXIf chunks. Read-only; no network. Pass the sample as \"att:<attachment_id>\".",
		Params: []registry.Param{
			{Name: "sample", Type: registry.ParamFile, Required: true,
				Description: "Document/file sample, \"att:<attachment_id>\""},
		},
		Run: runMetadataExtract,
	}
}

// metaField satu pasangan metadata (urutan slice = urutan tampil).
type metaField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type metaReport struct {
	File      string      `json:"file"`
	SizeBytes int64       `json:"sizeBytes"`
	Format    string      `json:"format"`
	Fields    []metaField `json:"fields,omitempty"`
	Warnings  []string    `json:"warnings,omitempty"`
	Notes     []string    `json:"notes,omitempty"`
}

func runMetadataExtract(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path, _ := in.Params["sample"].(string)
	if path == "" {
		return registry.Output{}, fmt.Errorf("sample kosong — isi param sample dengan att:<id>")
	}
	f, err := os.Open(path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("buka sampel: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return registry.Output{}, fmt.Errorf("stat sampel: %w", err)
	}
	name := filepath.Base(path)
	size := fi.Size()

	ev.Progress(0, 1)
	data, err := io.ReadAll(io.LimitReader(f, metaExtractReadCap))
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca sampel: %w", err)
	}
	ev.Progress(1, 1)

	notes := []string{"read-only: file hanya dibaca; tidak ada jaringan, tidak ada eksekusi"}
	if size > int64(len(data)) {
		notes = append(notes, fmt.Sprintf("file %d byte — hanya %d byte pertama dianalisis", size, len(data)))
	}

	rep := metaReport{File: name, SizeBytes: size, Format: "empty", Notes: notes}
	var counters struct{ fields, warnings, errors int64 }

	if len(data) == 0 {
		rep.Notes = append(rep.Notes, "file kosong (0 byte)")
		ev.Row(registry.Row{Target: name, State: "empty", Detail: "file kosong (0 byte)"})
	} else {
		fields, warnings, format, perr := extractMetadata(data, int64(size))
		rep.Format = format
		rep.Fields = fields
		rep.Warnings = warnings
		counters.fields = int64(len(fields))
		counters.warnings = int64(len(warnings))

		switch {
		case perr != nil:
			counters.errors = 1
			ev.Row(registry.Row{Target: name, State: "error",
				Detail: "parse " + format + ": " + sanitizeDetail(perr.Error())})
			rep.Notes = append(rep.Notes, "parse gagal: "+sanitizeDetail(perr.Error()))
		case len(fields) == 0 && len(warnings) == 0:
			ev.Row(registry.Row{Target: name, State: "empty",
				Detail: "format " + format + " — tidak ada metadata yang bisa diekstrak"})
			rep.Notes = append(rep.Notes, "format "+format+" dikenali, tetapi tidak ada metadata")
		default:
			for i, fld := range fields {
				if i >= metaMaxFields {
					rep.Notes = append(rep.Notes, fmt.Sprintf("%d field lain dipotong (batas %d)", len(fields)-metaMaxFields, metaMaxFields))
					break
				}
				ev.Row(registry.Row{Target: name, State: "metadata",
					Detail: sanitizeDetail(fld.Key + ": " + truncateFor(fld.Value, 200))})
			}
			for _, w := range warnings {
				ev.Row(registry.Row{Target: name, State: "warning", Detail: sanitizeDetail(w)})
			}
		}
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"fields", counters.fields},
		{"warnings", counters.warnings},
		{"errors", counters.errors},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	b, err := marshalMetaReport(rep)
	if err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}
	if err := os.WriteFile(filepath.Join(in.Workdir, "metadata.json"), append(b, '\n'), 0o644); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, fld := range rep.Fields {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, fld.Key+": "+truncateFor(fld.Value, 160))
	}
	for _, w := range rep.Warnings {
		if len(samples) >= 20 {
			break
		}
		samples = append(samples, "WARNING: "+truncateFor(w, 160))
	}
	if len(samples) == 0 {
		samples = append(samples, name+": "+rep.Format+", tidak ada metadata")
	}
	ev.Log("info", fmt.Sprintf("metadata: %s (%s) — %d field, %d warning", name, rep.Format, counters.fields, counters.warnings))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "metadata_extract",
			Counters: map[string]int64{
				"fields": counters.fields, "warnings": counters.warnings, "errors": counters.errors,
			},
			Samples: samples,
			Notes:   rep.Notes,
		},
		Artifacts: []registry.ArtifactRef{{Name: "metadata.json", Kind: "json"}},
	}, nil
}

func marshalMetaReport(rep metaReport) ([]byte, error) {
	// Field sudah slice terurut → JSON deterministik; indent agar terbaca
	// di task drawer.
	return json.MarshalIndent(rep, "", "  ")
}

// extractMetadata mendeteksi format dan menjalankan parser yang sesuai.
// Murni (tanpa I/O) — dipakai run dan fuzz.
func extractMetadata(data []byte, size int64) (fields []metaField, warnings []string, format string, err error) {
	format, _, _, _ = sniffFormat(data, size)
	switch format {
	case "PDF":
		fields, warnings = pdfMetadataFields(data)
	case "JPEG":
		fields, warnings = jpegMetadataFields(data)
	case "PNG":
		fields, warnings = pngMetadataFields(data)
	case "ZIP":
		fields, warnings, format, err = ooxmlMetadataFields(data)
		if err != nil {
			return nil, nil, format, err
		}
		if format == "ZIP" && len(fields) == 0 && len(warnings) == 0 {
			warnings = append(warnings, "arsip ZIP generik — metadata dokumen tersedia untuk OOXML (docx/xlsx/pptx) dan ODF")
		}
	case "":
		format = "unknown"
		warnings = append(warnings, "format tidak dikenali — metadata hanya untuk PDF, OOXML/ODF, JPEG/EXIF, dan PNG")
	}
	return fields, warnings, format, nil
}

// ---------------------------------------------------------------- PDF

// pdfInfoKeys key Info dict yang selalu menarik; key lain tetap diambil
// (maks 24 total) supaya metadata kustom ikut terlihat.
var pdfInfoKeyLabels = map[string]string{
	"Title": "Title", "Author": "Author", "Subject": "Subject",
	"Keywords": "Keywords", "Creator": "Creator", "Producer": "Producer",
	"CreationDate": "CreationDate", "ModDate": "ModDate",
}

// pdfMetadataFields mengekstrak Info dict (via trailer /Info N 0 R) dan
// fallback XMP. Format rusak/terpotong tidak panic — hasil terbaik.
func pdfMetadataFields(data []byte) ([]metaField, []string) {
	s := string(data)
	var warnings []string

	// Trailer terakhir memuat /Encrypt bila PDF terenkripsi.
	if idx := strings.LastIndex(s, "trailer"); idx >= 0 {
		trailer := s[idx:]
		if len(trailer) > 4096 {
			trailer = trailer[:4096]
		}
		if strings.Contains(trailer, "/Encrypt") {
			warnings = append(warnings, "PDF terenkripsi (/Encrypt) — sebagian metadata mungkin tidak terbaca")
		}
	}

	var fields []metaField
	if dict := pdfFindInfoDict(s); dict != "" {
		fields = pdfParseDict(dict, 24)
	}
	if len(fields) == 0 {
		// XMP fallback (PDF modern sering memuat XMP packet).
		fields = append(fields, pdfXMPFields(s)...)
	}
	if len(fields) == 0 {
		warnings = append(warnings, "Info dict /Info tidak ditemukan — PDF mungkin memakai object stream atau tidak punya metadata")
	}
	return fields, warnings
}

// pdfFindInfoDict mencari dict dari "/Info N 0 R" di trailer terakhir,
// lalu body objek "N 0 obj ... << ... >>" yang dirujuk.
func pdfFindInfoDict(s string) string {
	idx := strings.LastIndex(s, "/Info")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimLeft(s[idx+len("/Info"):], " \t\r\n")
	num := 0
	for i := 0; i < len(rest) && i < 12; i++ {
		c := rest[i]
		if c < '0' || c > '9' {
			break
		}
		num = num*10 + int(c-'0')
	}
	if num == 0 {
		return ""
	}
	marker := fmt.Sprintf("%d 0 obj", num)
	objIdx := strings.LastIndex(s, marker)
	if objIdx < 0 {
		return ""
	}
	body := s[objIdx+len(marker):]
	if len(body) > 64<<10 {
		body = body[:64<<10]
	}
	start := strings.Index(body, "<<")
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start+2:], ">>")
	if end < 0 {
		return ""
	}
	return body[start+2 : start+2+end]
}

// pdfParseDict membaca pasangan /Key value sederhana dari isi dict.
// Nilai: literal string (...), hex string <...>, name /X, atau angka.
func pdfParseDict(dict string, max int) []metaField {
	var out []metaField
	i := 0
	for i < len(dict) && len(out) < max {
		// cari '/'
		for i < len(dict) && dict[i] != '/' {
			i++
		}
		if i >= len(dict) {
			break
		}
		i++
		start := i
		for i < len(dict) && !isPDFDelim(dict[i]) {
			i++
		}
		key := dict[start:i]
		for i < len(dict) && (dict[i] == ' ' || dict[i] == '\t' || dict[i] == '\r' || dict[i] == '\n') {
			i++
		}
		if i >= len(dict) {
			break
		}
		var val string
		switch dict[i] {
		case '(':
			val, i = pdfLiteralString(dict, i)
		case '<':
			if i+1 < len(dict) && dict[i+1] == '<' {
				i += 2 // nested dict — tidak diurai
				continue
			}
			val, i = pdfHexString(dict, i)
		case '/':
			j := i + 1
			for j < len(dict) && !isPDFDelim(dict[j]) {
				j++
			}
			val = dict[i+1 : j]
			i = j
		case '[':
			// array: lewati berimbang (string literal di dalam array
			// bisa memuat ']' — ikuti kutipannya).
			depth := 0
			for i < len(dict) {
				switch dict[i] {
				case '[':
					depth++
					i++
				case ']':
					depth--
					i++
					if depth == 0 {
						goto next
					}
				case '(':
					_, i = pdfLiteralString(dict, i)
				case '<':
					if i+1 < len(dict) && dict[i+1] == '<' {
						i += 2
						continue
					}
					_, i = pdfHexString(dict, i)
				default:
					i++
				}
			}
		default:
			j := i
			for j < len(dict) && !isPDFDelim(dict[j]) {
				j++
			}
			val = dict[i:j]
			i = j
		}
	next:
		if key != "" && val != "" {
			if label, ok := pdfInfoKeyLabels[key]; ok {
				key = label
			}
			out = append(out, metaField{Key: "PDF:" + key, Value: truncateFor(val, 300)})
		}
	}
	return out
}

func isPDFDelim(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '/', '<', '>', '(', ')', '[', ']', '{', '}':
		return true
	}
	return false
}

// pdfLiteralString membaca literal string PDF dari '(' dengan escape dan
// kurung bersarang. Mengembalikan nilai + posisi setelah ')'.
func pdfLiteralString(s string, i int) (string, int) {
	if i >= len(s) || s[i] != '(' {
		return "", i
	}
	i++
	depth := 1
	var b strings.Builder
	for i < len(s) {
		c := s[i]
		switch c {
		case '\\':
			i++
			if i >= len(s) {
				break
			}
			switch e := s[i]; e {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case '(', ')', '\\':
				b.WriteByte(e)
			case '\r', '\n':
				// line continuation — buang
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7'; k++ {
						i++
						v = v*8 + int(s[i]-'0')
					}
					b.WriteByte(byte(v))
				} else {
					b.WriteByte(e)
				}
			}
			i++
		case '(':
			depth++
			b.WriteByte(c)
			i++
		case ')':
			depth--
			if depth == 0 {
				return pdfDecodeString(b.String()), i + 1
			}
			b.WriteByte(c)
			i++
		default:
			b.WriteByte(c)
			i++
		}
		if b.Len() > 4096 {
			return pdfDecodeString(b.String()), i
		}
	}
	return pdfDecodeString(b.String()), i
}

// pdfHexString membaca <hex> (whitespace diabaikan).
func pdfHexString(s string, i int) (string, int) {
	if i >= len(s) || s[i] != '<' {
		return "", i
	}
	i++
	var b strings.Builder
	for i < len(s) && s[i] != '>' {
		c := s[i]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			b.WriteByte(c)
		}
		i++
		if b.Len() > 8192 {
			break
		}
	}
	if i < len(s) {
		i++ // lewati '>'
	}
	hexStr := b.String()
	if len(hexStr)%2 == 1 {
		hexStr += "0"
	}
	raw := make([]byte, 0, len(hexStr)/2)
	for k := 0; k+1 < len(hexStr); k += 2 {
		hi, ok1 := hexVal(hexStr[k])
		lo, ok2 := hexVal(hexStr[k+1])
		if !ok1 || !ok2 {
			break
		}
		raw = append(raw, hi<<4|lo)
	}
	return pdfDecodeBytes(raw), i
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// pdfDecodeString menangani BOM UTF-16BE pada string PDF.
func pdfDecodeString(s string) string { return pdfDecodeBytes([]byte(s)) }

func pdfDecodeBytes(raw []byte) string {
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		u := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			u = append(u, uint16(raw[i])<<8|uint16(raw[i+1]))
		}
		return string(utf16.Decode(u))
	}
	return strings.ToValidUTF8(string(raw), "")
}

// pdfXMPFields fallback sederhana: tag XMP umum via pencarian teks.
func pdfXMPFields(s string) []metaField {
	tags := []struct{ tag, label string }{
		{"xmp:CreatorTool", "XMP:CreatorTool"},
		{"xmp:CreateDate", "XMP:CreateDate"},
		{"xmp:ModifyDate", "XMP:ModifyDate"},
		{"pdf:Producer", "XMP:Producer"},
		{"dc:title", "XMP:Title"},
		{"dc:creator", "XMP:Creator"},
	}
	var out []metaField
	for _, t := range tags {
		open := "<" + t.tag + ">"
		idx := strings.Index(s, open)
		if idx < 0 {
			continue
		}
		rest := s[idx+len(open):]
		end := strings.Index(rest, "<")
		if end < 0 || end == 0 {
			continue
		}
		val := strings.TrimSpace(rest[:end])
		if val == "" || len(val) > 300 {
			continue
		}
		out = append(out, metaField{Key: t.label, Value: val})
	}
	return out
}

// ---------------------------------------------------------------- JPEG/EXIF

// jpegMetadataFields berjalan atas segmen JPEG dan mengurai APP1 Exif.
func jpegMetadataFields(data []byte) ([]metaField, []string) {
	i := 2 // lewati SOI (FF D8)
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			break
		}
		marker := data[i+1]
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			i += 2
			continue
		}
		if marker == 0xD9 { // EOI
			break
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		if segLen < 2 || i+2+segLen > len(data) {
			break
		}
		if marker == 0xE1 {
			seg := data[i+4 : i+2+segLen]
			if bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				f, w := parseExifTIFF(seg[6:])
				if len(f) == 0 && len(w) == 0 {
					w = append(w, "segmen EXIF ada tetapi tidak bisa diurai (TIFF header/offset rusak)")
				}
				return f, w
			}
		}
		i += 2 + segLen
	}
	return nil, []string{"tidak ada segmen EXIF (APP1) — JPEG tanpa metadata"}
}

type ifdEntry struct {
	tag  uint16
	typ  uint16
	data []byte // payload terdekode (inline atau dari offset)
}

func tiffTypeSize(typ uint16) int {
	switch typ {
	case 1, 2, 6, 7:
		return 1
	case 3, 8:
		return 2
	case 4, 9, 11:
		return 4
	case 5, 10, 12:
		return 8
	}
	return 0
}

// ifdEntries membaca satu IFD (tag/tipe/count + payload) dengan batas
// ketat; offset/ukuran di luar buffer → entri dilewati, bukan panic.
func ifdEntries(bo binary.ByteOrder, t []byte, off int) []ifdEntry {
	if off < 0 || off+2 > len(t) {
		return nil
	}
	n := int(bo.Uint16(t[off : off+2]))
	if n <= 0 || n > 512 {
		return nil
	}
	if off+2+n*12+4 > len(t) {
		return nil
	}
	out := make([]ifdEntry, 0, n)
	for k := 0; k < n; k++ {
		e := t[off+2+k*12 : off+2+k*12+12]
		tag := bo.Uint16(e[0:2])
		typ := bo.Uint16(e[2:4])
		count := int(bo.Uint32(e[4:8]))
		unit := tiffTypeSize(typ)
		if unit == 0 || count <= 0 || count > 1<<20 {
			continue
		}
		size := unit * count
		var payload []byte
		if size <= 4 {
			payload = e[8 : 8+size]
		} else {
			po := int(bo.Uint32(e[8:12]))
			if po < 0 || po+size > len(t) {
				continue
			}
			payload = t[po : po+size]
		}
		out = append(out, ifdEntry{tag: tag, typ: typ, data: payload})
	}
	return out
}

func exifASCII(e ifdEntry) string {
	if e.typ != 2 {
		return ""
	}
	s := strings.TrimRight(string(e.data), "\x00")
	return strings.TrimSpace(strings.ToValidUTF8(s, ""))
}

func exifRationals(bo binary.ByteOrder, e ifdEntry) []float64 {
	if e.typ != 5 && e.typ != 10 {
		return nil
	}
	var out []float64
	for i := 0; i+8 <= len(e.data); i += 8 {
		num := float64(bo.Uint32(e.data[i : i+4]))
		den := float64(bo.Uint32(e.data[i+4 : i+8]))
		if den == 0 {
			continue
		}
		out = append(out, num/den)
	}
	return out
}

// parseExifTIFF mengurai blok TIFF (Exif APP1 / PNG eXIf): IFD0, Exif
// sub-IFD, dan GPS sub-IFD.
func parseExifTIFF(t []byte) ([]metaField, []string) {
	if len(t) < 8 {
		return nil, nil
	}
	var bo binary.ByteOrder
	switch {
	case t[0] == 0x49 && t[1] == 0x49:
		bo = binary.LittleEndian
	case t[0] == 0x4D && t[1] == 0x4D:
		bo = binary.BigEndian
	default:
		return nil, nil
	}
	if bo.Uint16(t[2:4]) != 42 {
		return nil, nil
	}

	var fields []metaField
	var warnings []string
	byTag := map[uint16]ifdEntry{}
	for _, e := range ifdEntries(bo, t, int(bo.Uint32(t[4:8]))) {
		byTag[e.tag] = e
	}

	ifd0Tags := []struct {
		tag  uint16
		name string
	}{
		{0x010F, "Make"}, {0x0110, "Model"}, {0x0131, "Software"},
		{0x0132, "DateTime"}, {0x013B, "Artist"}, {0x010E, "Description"},
	}
	for _, tg := range ifd0Tags {
		if e, ok := byTag[tg.tag]; ok {
			if s := exifASCII(e); s != "" {
				fields = append(fields, metaField{Key: "EXIF:" + tg.name, Value: truncateFor(s, 200)})
			}
		}
	}

	// Exif sub-IFD (0x8769).
	if e, ok := byTag[0x8769]; ok && len(e.data) >= 4 {
		sub := map[uint16]ifdEntry{}
		for _, se := range ifdEntries(bo, t, int(bo.Uint32(e.data))) {
			sub[se.tag] = se
		}
		subTags := []struct {
			tag  uint16
			name string
		}{
			{0x9003, "DateTimeOriginal"}, {0x9004, "DateTimeDigitized"}, {0xA434, "LensModel"},
		}
		for _, tg := range subTags {
			if se, ok := sub[tg.tag]; ok {
				if s := exifASCII(se); s != "" {
					fields = append(fields, metaField{Key: "EXIF:" + tg.name, Value: truncateFor(s, 200)})
				}
			}
		}
		if se, ok := sub[0x829A]; ok { // ExposureTime
			if r := exifRationals(bo, se); len(r) > 0 && r[0] > 0 {
				fields = append(fields, metaField{Key: "EXIF:ExposureTime", Value: fmt.Sprintf("1/%.0f s", 1/r[0])})
			}
		}
		if se, ok := sub[0x8827]; ok && se.typ == 3 && len(se.data) >= 2 { // ISO
			fields = append(fields, metaField{Key: "EXIF:ISO", Value: itoa(int(bo.Uint16(se.data)))})
		}
		if se, ok := sub[0x920A]; ok { // FocalLength
			if r := exifRationals(bo, se); len(r) > 0 && r[0] > 0 {
				fields = append(fields, metaField{Key: "EXIF:FocalLength", Value: fmt.Sprintf("%.0f mm", r[0])})
			}
		}
	}

	// GPS sub-IFD (0x8825).
	if e, ok := byTag[0x8825]; ok && len(e.data) >= 4 {
		gps := map[uint16]ifdEntry{}
		for _, ge := range ifdEntries(bo, t, int(bo.Uint32(e.data))) {
			gps[ge.tag] = ge
		}
		lat, latRef := gpsCoord(bo, gps, 1, 2)
		lon, lonRef := gpsCoord(bo, gps, 3, 4)
		if lat != nil && lon != nil {
			la, lo := *lat, *lon
			if latRef == "S" {
				la = -la
			}
			if lonRef == "W" {
				lo = -lo
			}
			fields = append(fields,
				metaField{Key: "GPS:Latitude", Value: fmt.Sprintf("%.6f", la)},
				metaField{Key: "GPS:Longitude", Value: fmt.Sprintf("%.6f", lo)})
			warnings = append(warnings, fmt.Sprintf("EXIF memuat koordinat GPS: %.6f, %.6f — lokasi pengambilan foto", la, lo))
		}
		if ge, ok := gps[6]; ok { // GPSAltitude
			if r := exifRationals(bo, ge); len(r) > 0 {
				fields = append(fields, metaField{Key: "GPS:Altitude", Value: fmt.Sprintf("%.0f m", r[0])})
			}
		}
	}
	return fields, warnings
}

// gpsCoord membaca pasangan ref+koordinat dari GPS IFD.
func gpsCoord(bo binary.ByteOrder, gps map[uint16]ifdEntry, refTag, coordTag uint16) (*float64, string) {
	re, ok1 := gps[refTag]
	ce, ok2 := gps[coordTag]
	if !ok1 || !ok2 {
		return nil, ""
	}
	ref := strings.ToUpper(exifASCII(re))
	r := exifRationals(bo, ce)
	if len(r) < 3 {
		return nil, ""
	}
	v := r[0] + r[1]/60 + r[2]/3600
	return &v, ref
}

// ---------------------------------------------------------------- PNG

// pngMetadataFields membaca chunk teks PNG + eXIf.
func pngMetadataFields(data []byte) ([]metaField, []string) {
	if len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		return nil, nil
	}
	var fields []metaField
	var warnings []string
	seen := map[string]bool{}
	add := func(key, val string) {
		if key == "" || val == "" || seen[key] {
			return
		}
		seen[key] = true
		fields = append(fields, metaField{Key: "PNG:" + truncateFor(key, 60), Value: truncateFor(val, 300)})
	}
	i := 8
	for i+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[i : i+4]))
		typ := string(data[i+4 : i+8])
		if length < 0 || i+12+length > len(data) {
			break
		}
		payload := data[i+8 : i+8+length]
		switch typ {
		case "tEXt":
			if k, v, ok := bytes.Cut(payload, []byte{0}); ok {
				add(string(k), string(v))
			}
		case "zTXt":
			if k, rest, ok := bytes.Cut(payload, []byte{0}); ok && len(rest) >= 1 {
				if txt, err := zlibDecompressCap(rest[1:], 256<<10); err == nil {
					add(string(k), string(txt))
				}
			}
		case "iTXt":
			if k, rest, ok := bytes.Cut(payload, []byte{0}); ok && len(rest) >= 2 {
				compFlag := rest[0]
				rest = rest[2:]
				if _, r2, ok2 := bytes.Cut(rest, []byte{0}); ok2 { // language tag
					if _, txt, ok3 := bytes.Cut(r2, []byte{0}); ok3 { // translated keyword
						val := txt
						if compFlag == 1 {
							if d, err := zlibDecompressCap(txt, 256<<10); err == nil {
								val = d
							} else {
								break
							}
						}
						add(string(k), string(val))
					}
				}
			}
		case "eXIf":
			ef, ew := parseExifTIFF(payload)
			fields = append(fields, ef...)
			warnings = append(warnings, ew...)
		case "IEND":
			i = len(data)
			continue
		}
		i += 12 + length
	}
	if len(fields) == 0 && len(warnings) == 0 {
		warnings = append(warnings, "tidak ada chunk teks (tEXt/zTXt/iTXt) atau eXIf — PNG tanpa metadata")
	}
	return fields, warnings
}

// zlibDecompressCap membuka zlib dengan batas output (anti decompression
// bomb).
func zlibDecompressCap(data []byte, capBytes int64) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, capBytes))
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------- OOXML

// ooxmlMetadataFields membuka zip dan membaca docProps/core.xml +
// docProps/app.xml; format dilabeli DOCX/XLSX/PPTX/ODF atau tetap ZIP.
func ooxmlMetadataFields(data []byte) ([]metaField, []string, string, error) {
	format := "ZIP"
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, format, fmt.Errorf("buka zip: %w", err)
	}

	var warnings []string
	kind := ""
	macro := false
	hasODF := false
	coreXML, appXML, metaODF := "", "", ""
	for _, f := range zr.File {
		name := f.Name
		switch {
		case strings.HasPrefix(name, "word/"):
			kind = "DOCX"
		case strings.HasPrefix(name, "xl/"):
			kind = "XLSX"
		case strings.HasPrefix(name, "ppt/"):
			kind = "PPTX"
		case name == "mimetype", strings.HasPrefix(name, "META-INF/"):
			hasODF = true
		}
		if strings.HasSuffix(name, "vbaProject.bin") {
			macro = true
		}
		if name == "docProps/core.xml" || name == "docProps/app.xml" || name == "meta.xml" {
			if f.UncompressedSize64 > 1<<20 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, 1<<20))
			rc.Close()
			if err != nil {
				continue
			}
			switch name {
			case "docProps/core.xml":
				coreXML = string(b)
			case "docProps/app.xml":
				appXML = string(b)
			case "meta.xml":
				metaODF = string(b)
			}
		}
	}
	switch {
	case kind != "":
		format = kind
	case hasODF:
		format = "ODF"
	}
	if format == "ZIP" {
		if macro {
			return nil, []string{"arsip ZIP memuat vbaProject.bin (makro VBA) — perlakukan sebagai konten aktif"}, format, nil
		}
		return nil, nil, format, nil // arsip generik: bukan dokumen
	}

	var fields []metaField
	fields = append(fields, xmlLeafFields(coreXML, "docProps/", 20)...)
	fields = append(fields, xmlLeafFields(appXML, "app/", 10)...)
	fields = append(fields, xmlLeafFields(metaODF, "meta/", 20)...)
	if macro {
		warnings = append(warnings, "dokumen memuat makro (vbaProject.bin) — perlakukan sebagai konten aktif, jangan aktifkan makro")
	}
	if len(fields) == 0 && !macro {
		warnings = append(warnings, "tidak ada properti dokumen (docProps/meta.xml) — dokumen mungkin dibuat tanpa metadata")
	}
	return fields, warnings, format, nil
}

// xmlLeafFields mengambil nilai elemen daun XML (key = nama lokal) dalam
// urutan dokumen; nilai kosong/duplikat pertama dipertahankan.
func xmlLeafFields(xmlData, prefix string, max int) []metaField {
	if xmlData == "" {
		return nil
	}
	dec := xml.NewDecoder(strings.NewReader(xmlData))
	var stack []string
	var out []metaField
	seen := map[string]bool{}
	for len(out) < max {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			txt := strings.TrimSpace(string(t))
			if txt == "" {
				continue
			}
			key := stack[len(stack)-1]
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, metaField{Key: prefix + key, Value: truncateFor(txt, 200)})
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return out
}
