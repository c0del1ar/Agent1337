package tools

import (
	"fmt"
	"strings"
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
