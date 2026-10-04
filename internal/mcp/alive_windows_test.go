//go:build windows

package mcp

// processAlive tidak bisa Tanya proses Windows tanpa membuka handle ke
// setiap proses; di Windows subprocess MCP sudah diikat Job Object dengan
// KILL_ON_JOB_CLOSE, jadi-ui kill dijamin oleh sistem operasi.
func processAlive(int) bool {
	return false
}
