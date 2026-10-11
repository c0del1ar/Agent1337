package tools

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// itoa kecil tanpa strconv untuk kebutuhan test/dev — di produksi
// gunakan strconv.Itoa.
func itoa(i int) string {
	return fmt.Sprintf("%d", i)
}

func fmtPorts(a, b int) string { return itoa(a) + "," + itoa(b) }

// splitCommaList memecah param string berisi daftar (dipisah koma/baris
// baru), trim spasi, buang entri kosong. Murni supaya bisa di-fuzz.
func splitCommaList(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	}) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// htmlToText membersihkan fragmen HTML (bio/about/note platform sosial)
// menjadi teks polos: tokenizer x/net/html (entitas otomatis ter-unescape,
// preseden telegram_lookup), isi script/style dibuang, whitespace
// dirapatkan, dan hasil dipotong ke max karakter. Murni supaya bisa
// di-fuzz.
func htmlToText(s string, max int) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken:
			name, _ := z.TagName()
			if string(name) == "script" || string(name) == "style" {
				skip++
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if (string(name) == "script" || string(name) == "style") && skip > 0 {
				skip--
			}
		case html.TextToken:
			if skip == 0 {
				b.WriteString(string(z.Text()))
				b.WriteByte(' ')
			}
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len(out) > max {
		out = out[:max]
	}
	return out
}
