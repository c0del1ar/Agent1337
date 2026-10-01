package tools

import "fmt"

// itoa kecil tanpa strconv untuk kebutuhan test/dev — di produksi
// gunakan strconv.Itoa.
func itoa(i int) string {
	return fmt.Sprintf("%d", i)
}

func fmtPorts(a, b int) string { return itoa(a) + "," + itoa(b) }
