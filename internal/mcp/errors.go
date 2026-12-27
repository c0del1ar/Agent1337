package mcp

// Taksonomi error MCP (PLAN/12 slice 4). Teks mentah JSON-RPC, stderr
// subprocess, dan error exec.Go tidak membantu model memutuskan langkah
// berikutnya — yang membantu adalah KATEGORI kegagalan + saran aksi.
//
// Setiap error tool MCP dibungkus MCPError dengan Kind; Error()
// menyimpan teks teknis (untuk log + audit), ModelMessage() teks bersih
// yang dikirim ke model. Gateway memakai ModelMessage() lewat interface
// gateway.MCPModelError — pola yang sama dengan MCPProvider: gateway
// mendeklarasikan interface, package ini yang mengimplementasikan.

import (
	"fmt"
	"strings"
)

// ErrorKind kategori kegagalan pemanggilan MCP.
type ErrorKind string

const (
	// ErrServerDown: proses gagal dijalankan, handshake/tools/list
	// gagal, atau sesi dinyatakan mati. Model tidak boleh retry —
	// perbaikannya ada di config server (Settings), bukan di argumen.
	ErrServerDown ErrorKind = "server_down"
	// ErrServerDisabled: server tidak dikonfigurasi atau dimatikan user.
	ErrServerDisabled ErrorKind = "server_disabled"
	// ErrTimeout: satu tools/call melampaui batas waktu per-call.
	// Proses dibunuh dan respawn otomatis di panggilan berikutnya.
	ErrTimeout ErrorKind = "timeout"
	// ErrNotAllowed: allowlist allowed_tools di config menolak tool ini.
	ErrNotAllowed ErrorKind = "tool_not_allowed"
	// ErrBadName: nama tool tidak mengikuti mcp_<server>__<tool>.
	ErrBadName ErrorKind = "bad_tool_name"
	// ErrCallFailed: server MENJAWAB panggilan tapi melaporkan kegagalan
	// (JSON-RPC error / result is_error). Pesan server biasanya
	// actionable untuk model — ikut disertakan.
	ErrCallFailed ErrorKind = "tool_failed"
)

// MCPError adalah error MCP yang menyimpan kategori kegagalannya.
type MCPError struct {
	Kind   ErrorKind
	Server string
	Tool   string // kosong untuk error tingkat server
	// Detail: teks teknis mentah (stderr tail, pesan JSON-RPC, error
	// exec). Masuk log + audit, TIDAK masuk konteks model.
	Detail string
	// Hint mengganti saran bawaan kind bila terisi.
	Hint string
}

func (e *MCPError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "mcp server %q [%s]", e.Server, e.Kind)
	if e.Tool != "" {
		fmt.Fprintf(&b, " tool %q", e.Tool)
	}
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	return b.String()
}

// ModelMessage mengembalikan teks untuk konteks model: satu kalimat
// apa yang gagal + satu kalimat apa yang harus dilakukan. Ini yang
// dilihat model — bukan Detail.
func (e *MCPError) ModelMessage() string {
	var b strings.Builder
	switch e.Kind {
	case ErrServerDown:
		fmt.Fprintf(&b, "MCP server %q is not running (failed to start, answer its handshake, or died).", e.Server)
		e.hintDefault(&b, "Check Settings → Connections (command, args, enabled) — do not retry until the user confirms it is fixed.")
	case ErrServerDisabled:
		fmt.Fprintf(&b, "MCP server %q is disabled or not configured.", e.Server)
		e.hintDefault(&b, "Tell the user; there is nothing to retry.")
	case ErrTimeout:
		fmt.Fprintf(&b, "MCP server %q timed out on this call and was stopped.", e.Server)
		e.hintDefault(&b, "It restarts automatically on the next call — retry with a smaller/simpler request once, or report to the user.")
	case ErrNotAllowed:
		fmt.Fprintf(&b, "MCP server %q does not allow tool %q (allowed_tools config).", e.Server, e.Tool)
		e.hintDefault(&b, "Pick another tool from this server, or ask the user to extend the allowlist.")
	case ErrBadName:
		fmt.Fprintf(&b, "Invalid MCP tool name %q (expected mcp_<server>__<tool>).", firstNonEmpty(e.Tool, e.Server))
		e.hintDefault(&b, "Use a tool exactly as listed in the manifest.")
	case ErrCallFailed:
		fmt.Fprintf(&b, "MCP tool %q on server %q reported a failure.", e.Tool, e.Server)
		if e.Detail != "" {
			d := e.Detail
			if len(d) > 400 {
				d = d[:400] + "…"
			}
			fmt.Fprintf(&b, " Server said: %s", d)
		}
		e.hintDefault(&b, "Fix the arguments and retry once, or report the failure to the user.")
	default:
		fmt.Fprintf(&b, "MCP call failed (server %q).", e.Server)
		e.hintDefault(&b, "Report to the user.")
	}
	return b.String()
}

// hintDefault menambahkan saran bawaan kecuali user config memberi Hint.
func (e *MCPError) hintDefault(b *strings.Builder, def string) {
	if e.Hint != "" {
		b.WriteString(" " + e.Hint)
		return
	}
	b.WriteString(" " + def)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
