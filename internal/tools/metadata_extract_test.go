package tools

// Test metadata_extract: fixture buatan per format (PDF, JPEG/EXIF,
// PNG, OOXML) — offline penuh, deterministik, tanpa file asli dari luar.

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// buildPDFFixture PDF minimal dengan Info dict + string literal escape,
// hex string, dan trailer /Info.
func buildPDFFixture() []byte {
	return []byte("%PDF-1.4\n" +
		"1 0 obj\n" +
		"<< /Title (Quarterly Report) /Author (Alice \\(Analyst\\)) " +
		"/Creator (LibreOffice) /Producer (LO 7.6) " +
		"/CreationDate (D:20240102030405Z) /Keywords (alpha, beta) " +
		"/Custom <48656C6C6F> >>\n" +
		"endobj\n" +
		"trailer\n<< /Size 2 /Root 1 0 R /Info 1 0 R >>\n" +
		"%%EOF\n")
}

// buildPDFXMPFixture PDF tanpa Info yang bisa diurai, hanya XMP.
func buildPDFXMPFixture() []byte {
	return []byte("%PDF-1.4\n" +
		"1 0 obj\n<< /Metadata 2 0 R >>\nendobj\n" +
		"<x:xmpmeta xmlns:x=\"adobe:ns:meta/\">\n" +
		"<rdf:RDF><rdf:Description>\n" +
		"<xmp:CreatorTool>Canva</xmp:CreatorTool>\n" +
		"<xmp:CreateDate>2024-05-06T07:08:09Z</xmp:CreateDate>\n" +
		"</rdf:Description></rdf:RDF></x:xmpmeta>\n" +
		"trailer\n<< /Size 2 /Info 99 0 R >>\n%%EOF\n")
}

// buildExifTIFF TIFF little-endian: IFD0 (Make/Model), Exif sub-IFD
// (DateTimeOriginal), GPS IFD (lat 37.5, lon 12.25).
func buildExifTIFF() []byte {
	t := make([]byte, 208)
	le := binary.LittleEndian
	copy(t[0:2], "II")
	le.PutUint16(t[2:4], 42)
	le.PutUint32(t[4:8], 8)

	entry := func(off int, tag, typ uint16, count, value uint32) {
		le.PutUint16(t[off:off+2], tag)
		le.PutUint16(t[off+2:off+4], typ)
		le.PutUint32(t[off+4:off+8], count)
		le.PutUint32(t[off+8:off+12], value)
	}
	// IFD0 @8: Make→62, Model inline "X100", ExifPtr→68, GPSPtr→106.
	le.PutUint16(t[8:10], 4)
	entry(10, 0x010F, 2, 6, 62)
	entry(22, 0x0110, 2, 4, 0)
	copy(t[30:34], "X100")
	entry(34, 0x8769, 4, 1, 68)
	entry(46, 0x8825, 4, 1, 106)
	le.PutUint32(t[58:62], 0)
	copy(t[62:68], "Canon\x00")

	// Exif IFD @68: DateTimeOriginal → 86.
	le.PutUint16(t[68:70], 1)
	entry(70, 0x9003, 2, 20, 86)
	le.PutUint32(t[82:86], 0)
	copy(t[86:106], "2024:01:02 03:04:05\x00")

	// GPS IFD @106: refs inline, koordinat di 160/184.
	le.PutUint16(t[106:108], 4)
	entry(108, 1, 2, 2, 0)
	copy(t[116:118], "N\x00")
	entry(120, 2, 5, 3, 160)
	entry(132, 3, 2, 2, 0)
	copy(t[140:142], "E\x00")
	entry(144, 4, 5, 3, 184)
	le.PutUint32(t[156:160], 0)
	rat := func(off int, num, den uint32) {
		le.PutUint32(t[off:off+4], num)
		le.PutUint32(t[off+4:off+8], den)
	}
	rat(160, 37, 1)
	rat(168, 30, 1)
	rat(176, 0, 1)
	rat(184, 12, 1)
	rat(192, 15, 1)
	rat(200, 0, 1)
	return t
}

// buildJPEGWithExif JPEG minimal: SOI + APP1(Exif) + EOI.
func buildJPEGWithExif() []byte {
	payload := append([]byte("Exif\x00\x00"), buildExifTIFF()...)
	segLen := 2 + len(payload)
	var b []byte
	b = append(b, 0xFF, 0xD8)
	b = append(b, 0xFF, 0xE1, byte(segLen>>8), byte(segLen))
	b = append(b, payload...)
	b = append(b, 0xFF, 0xD9)
	return b
}

// buildJPEGWithoutExif JPEG dengan segmen APP0 JFIF lalu EOI.
func buildJPEGWithoutExif() []byte {
	payload := []byte("JFIF\x00\x01\x02\x00\x00\x01\x00\x01\x00\x00")
	segLen := 2 + len(payload)
	var b []byte
	b = append(b, 0xFF, 0xD8)
	b = append(b, 0xFF, 0xE0, byte(segLen>>8), byte(segLen))
	b = append(b, payload...)
	b = append(b, 0xFF, 0xD9)
	return b
}

func pngChunk(typ string, payload []byte) []byte {
	var b []byte
	b = append(b, byte(len(payload)>>24), byte(len(payload)>>16), byte(len(payload)>>8), byte(len(payload)))
	b = append(b, typ...)
	b = append(b, payload...)
	b = append(b, 0, 0, 0, 0) // CRC dummy — parser tidak memeriksa
	return b
}

// buildPNGFixture PNG dengan tEXt + zTXt + iTXt + eXIf.
func buildPNGFixture() []byte {
	var b []byte
	b = append(b, "\x89PNG\r\n\x1a\n"...)
	b = append(b, pngChunk("IHDR", make([]byte, 13))...)
	b = append(b, pngChunk("tEXt", []byte("Software\x00GIMP 2.10"))...)

	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write([]byte("compressed note"))
	zw.Close()
	b = append(b, pngChunk("zTXt", append([]byte("Comment\x00\x00"), zbuf.Bytes()...))...)

	b = append(b, pngChunk("iTXt", []byte("Description\x00\x00\x00en\x00Desc\x00A test image"))...)
	b = append(b, pngChunk("eXIf", buildExifTIFF())...)
	b = append(b, pngChunk("IEND", nil)...)
	return b
}

// buildDocxFixture OOXML minimal dengan core/app properties, plus
// vbaProject.bin bila macro=true.
func buildDocxFixture(t *testing.T, macro bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	add("[Content_Types].xml", `<?xml version="1.0"?><Types/>`)
	add("word/document.xml", `<?xml version="1.0"?><w:document xmlns:w="x"><w:body/></w:document>`)
	add("docProps/core.xml", `<?xml version="1.0"?>`+
		`<cp:coreProperties xmlns:cp="cp" xmlns:dc="dc">`+
		`<dc:creator>Alice</dc:creator><cp:lastModifiedBy>Bob</cp:lastModifiedBy>`+
		`</cp:coreProperties>`)
	add("docProps/app.xml", `<?xml version="1.0"?>`+
		`<Properties><Application>Microsoft Office Word</Application></Properties>`)
	if macro {
		add("word/vbaProject.bin", "MZfake macro blob")
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// ---- pure unit (tanpa file I/O) ----

func TestExtractMetadataPDF(t *testing.T) {
	fields, warnings, format, err := extractMetadata(buildPDFFixture(), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if format != "PDF" {
		t.Fatalf("format = %q", format)
	}
	got := map[string]string{}
	for _, f := range fields {
		got[f.Key] = f.Value
	}
	want := map[string]string{
		"PDF:Title":        "Quarterly Report",
		"PDF:Author":       "Alice (Analyst)",
		"PDF:Creator":      "LibreOffice",
		"PDF:Producer":     "LO 7.6",
		"PDF:CreationDate": "D:20240102030405Z",
		"PDF:Keywords":     "alpha, beta",
		"PDF:Custom":       "Hello",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, ingin %q (fields: %+v)", k, got[k], v, fields)
		}
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestExtractMetadataPDFEncryptedWarning(t *testing.T) {
	pdf := append([]byte("%PDF-1.4\n1 0 obj\n<< /Title (Secret) >>\nendobj\n"), []byte("trailer\n<< /Size 2 /Info 1 0 R /Encrypt 5 0 R >>\n%%EOF\n")...)
	_, warnings, _, err := extractMetadata(pdf, 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "terenkripsi") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warning enkripsi tidak muncul: %v", warnings)
	}
}

func TestExtractMetadataPDFXMPFallback(t *testing.T) {
	fields, _, _, err := extractMetadata(buildPDFXMPFixture(), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	got := map[string]string{}
	for _, f := range fields {
		got[f.Key] = f.Value
	}
	if got["XMP:CreatorTool"] != "Canva" {
		t.Fatalf("XMP fallback gagal: %+v", fields)
	}
}

func TestExtractMetadataJPEGExif(t *testing.T) {
	fields, warnings, format, err := extractMetadata(buildJPEGWithExif(), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if format != "JPEG" {
		t.Fatalf("format = %q", format)
	}
	got := map[string]string{}
	for _, f := range fields {
		got[f.Key] = f.Value
	}
	if got["EXIF:Make"] != "Canon" || got["EXIF:Model"] != "X100" {
		t.Errorf("IFD0 tidak lengkap: %+v", fields)
	}
	if got["EXIF:DateTimeOriginal"] != "2024:01:02 03:04:05" {
		t.Errorf("sub-IFD tidak terbaca: %+v", fields)
	}
	if got["GPS:Latitude"] != "37.500000" || got["GPS:Longitude"] != "12.250000" {
		t.Errorf("GPS tidak terbaca: %+v", fields)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "GPS") {
		t.Errorf("warning GPS tidak muncul: %v", warnings)
	}
}

func TestExtractMetadataJPEGWithoutExif(t *testing.T) {
	fields, warnings, _, err := extractMetadata(buildJPEGWithoutExif(), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if len(fields) != 0 {
		t.Fatalf("fields = %+v, ingin kosong", fields)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "EXIF") {
		t.Fatalf("warning EXIF tidak muncul: %v", warnings)
	}
}

func TestExtractMetadataPNG(t *testing.T) {
	fields, warnings, format, err := extractMetadata(buildPNGFixture(), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if format != "PNG" {
		t.Fatalf("format = %q", format)
	}
	got := map[string]string{}
	for _, f := range fields {
		got[f.Key] = f.Value
	}
	if got["PNG:Software"] != "GIMP 2.10" {
		t.Errorf("tEXt: %+v", fields)
	}
	if got["PNG:Comment"] != "compressed note" {
		t.Errorf("zTXt: %+v", fields)
	}
	if got["PNG:Description"] != "A test image" {
		t.Errorf("iTXt: %+v", fields)
	}
	if got["EXIF:Make"] != "Canon" || got["GPS:Latitude"] != "37.500000" {
		t.Errorf("eXIf: %+v", fields)
	}
	if len(warnings) != 1 {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestExtractMetadataDocx(t *testing.T) {
	fields, warnings, format, err := extractMetadata(buildDocxFixture(t, false), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if format != "DOCX" {
		t.Fatalf("format = %q", format)
	}
	got := map[string]string{}
	for _, f := range fields {
		got[f.Key] = f.Value
	}
	if got["docProps/creator"] != "Alice" || got["docProps/lastModifiedBy"] != "Bob" {
		t.Errorf("core.xml: %+v", fields)
	}
	if got["app/Application"] != "Microsoft Office Word" {
		t.Errorf("app.xml: %+v", fields)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestExtractMetadataDocxMacro(t *testing.T) {
	_, warnings, _, err := extractMetadata(buildDocxFixture(t, true), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "makro") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warning makro tidak muncul: %v", warnings)
	}
}

func TestExtractMetadataUnknownAndGenericZip(t *testing.T) {
	fields, warnings, format, err := extractMetadata([]byte("hello world, bukan dokumen"), 0)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if format != "unknown" || len(fields) != 0 || len(warnings) == 0 {
		t.Fatalf("unknown: %q %v %v", format, fields, warnings)
	}

	// Zip generik (bukan dokumen): format tetap ZIP + warning jujur.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("notes.txt")
	_, _ = w.Write([]byte("plain"))
	_ = zw.Close()
	_, warnings, format, err = extractMetadata(buf.Bytes(), 0)
	if err != nil {
		t.Fatalf("extract zip: %v", err)
	}
	if format != "ZIP" || len(warnings) == 0 {
		t.Fatalf("zip generik: %q %v", format, warnings)
	}
}

// ---- end-to-end via Run (file I/O, rows, artifact) ----

func TestMetadataExtractRunPDF(t *testing.T) {
	path := writeSample(t, "report.pdf", buildPDFFixture())
	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := MetadataExtract().Run(context.Background(), registry.Input{
		TaskID: "t_meta", Workdir: workdir,
		Params: map[string]any{"sample": path},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["fields"] < 5 {
		t.Fatalf("fields = %d: %+v", out.Summary.Counters["fields"], em.rows)
	}
	if out.Summary.Counters["errors"] != 0 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}
	for _, r := range em.rows {
		if r.Target != "report.pdf" {
			t.Errorf("target = %q, ingin nama file", r.Target)
		}
		if r.State != "metadata" {
			t.Errorf("state = %q", r.State)
		}
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Quarterly Report") {
		t.Errorf("metadata.json = %s", raw)
	}
	// Notes harus memuat pernyataan read-only/offline.
	joined := strings.Join(out.Summary.Notes, " ")
	if !strings.Contains(joined, "read-only") {
		t.Errorf("notes = %v", out.Summary.Notes)
	}
}

func TestMetadataExtractRunJPEGWarnings(t *testing.T) {
	path := writeSample(t, "photo.jpg", buildJPEGWithExif())
	em := &collectEmitter{}
	out, err := MetadataExtract().Run(context.Background(), registry.Input{
		TaskID: "t_meta2", Workdir: t.TempDir(),
		Params: map[string]any{"sample": path},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["warnings"] != 1 {
		t.Fatalf("warnings = %d: %+v", out.Summary.Counters["warnings"], em.rows)
	}
	var warningRow bool
	for _, r := range em.rows {
		if r.State == "warning" && strings.Contains(r.Detail, "GPS") {
			warningRow = true
		}
	}
	if !warningRow {
		t.Fatalf("row warning GPS tidak ada: %+v", em.rows)
	}
}

func TestMetadataExtractRunEmptyAndUnknown(t *testing.T) {
	// File kosong → row empty, tanpa counter errors.
	empty := writeSample(t, "empty.bin", nil)
	em := &collectEmitter{}
	out, err := MetadataExtract().Run(context.Background(), registry.Input{
		TaskID: "t_meta3", Workdir: t.TempDir(),
		Params: map[string]any{"sample": empty},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(em.rows) != 1 || em.rows[0].State != "empty" {
		t.Fatalf("rows = %+v", em.rows)
	}
	if out.Summary.Counters["errors"] != 0 {
		t.Fatalf("errors = %d", out.Summary.Counters["errors"])
	}

	// Format tak dikenal → row warning (bukan error).
	unknown := writeSample(t, "blob.dat", []byte("\x00\x01\x02\x03unknown payload"))
	em2 := &collectEmitter{}
	if _, err := MetadataExtract().Run(context.Background(), registry.Input{
		TaskID: "t_meta4", Workdir: t.TempDir(),
		Params: map[string]any{"sample": unknown},
	}, em2); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(em2.rows) != 1 || em2.rows[0].State != "warning" {
		t.Fatalf("rows = %+v, ingin warning format tak dikenal", em2.rows)
	}
}

func TestMetadataExtractDeterminism(t *testing.T) {
	path := writeSample(t, "doc.docx", buildDocxFixture(t, true))
	run := func() string {
		em := &collectEmitter{}
		_, err := MetadataExtract().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"sample": path},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var b strings.Builder
		for _, r := range em.rows {
			b.WriteString(r.Target + "|" + r.State + "|" + r.Detail + "\n")
		}
		return b.String()
	}
	if a, b := run(), run(); a != b {
		t.Fatalf("dua run berbeda:\n%s\nvs\n%s", a, b)
	}
}

func TestMetadataExtractManifest(t *testing.T) {
	tool := MetadataExtract()
	if tool.Category != "analysis" || tool.InputKind != registry.InputFile {
		t.Fatalf("manifest: %+v", tool)
	}
	if tool.RiskLevel != registry.RiskInfo {
		t.Fatalf("risk = %q, ingin info (read-only)", tool.RiskLevel)
	}
	if tool.MitreID != "T1592" {
		t.Fatalf("mitre = %q", tool.MitreID)
	}
	if len(tool.Params) != 1 || tool.Params[0].Type != registry.ParamFile || !tool.Params[0].Required {
		t.Fatalf("params = %+v", tool.Params)
	}
}
