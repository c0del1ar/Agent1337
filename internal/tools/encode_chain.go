package tools

// encode_chain (ticket #65): rantai transformasi encoding untuk payload
// antar langkah verifikasi — URL, base64, hex, unicode — diterapkan
// berurutan kiri→kanan. Benign (tanpa kelas offensive): transformasi
// string murni, tidak menyentuh target apa pun.
//
// Determinis (aturan §6) dan berbatas: input maksimum 8 KB, rantai
// maksimum 8 op — encoding tidak boleh jadi bom memori/kuota.

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"

	"agent1337/internal/registry"
)

const (
	encodeInputMax = 8 << 10 // 8 KB
	encodeOpsMax   = 8
)

// EncodeChain mengembalikan definisi tool `encode_chain`.
func EncodeChain() *registry.Tool {
	return &registry.Tool{
		Name:        "encode_chain",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Apply an encoding chain to a string, left to right — ops: url (query-escape, space becomes +), base64 (std), hex (lowercase, UTF-8 bytes), unicode (EVERY rune escaped as \\uXXXX, ASCII included). Use it to transform payloads between verification steps (e.g. craft → hex → url). Result is capped at 8 KB — a longer chain is refused, never truncated. Pure local transform: no target is touched, no scope needed.",
		Params: []registry.Param{
			{Name: "input", Type: registry.ParamString, Required: true,
				Description: "String to transform (max 8 KB)"},
			{Name: "ops", Type: registry.ParamString, Required: true,
				Description: "Comma-separated ops, applied left to right, e.g. \"base64,url\" or \"hex,unicode\" (max 8 ops)"},
		},
		Run: runEncodeChain,
	}
}

// applyEncodeOp satu langkah encoding. Kembalian string tertransformasi.
func applyEncodeOp(op, s string) (string, error) {
	switch op {
	case "url":
		return url.QueryEscape(s), nil
	case "base64":
		return base64.StdEncoding.EncodeToString([]byte(s)), nil
	case "hex":
		return fmt.Sprintf("%x", s), nil
	case "unicode":
		var b strings.Builder
		for _, r := range s {
			b.WriteString(fmt.Sprintf("\\u%04x", r))
		}
		return b.String(), nil
	default:
		return "", fmt.Errorf("op %q tidak dikenal (url|base64|hex|unicode)", op)
	}
}

func runEncodeChain(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	input := strParam(in.Params, "input", "")
	if input == "" {
		return registry.Output{}, fmt.Errorf("input wajib diisi")
	}
	if len(input) > encodeInputMax {
		return registry.Output{}, fmt.Errorf("input %d byte melebihi batas %d", len(input), encodeInputMax)
	}
	opsRaw := strParam(in.Params, "ops", "")
	var ops []string
	for _, op := range strings.Split(opsRaw, ",") {
		if op = strings.ToLower(strings.TrimSpace(op)); op != "" {
			ops = append(ops, op)
		}
	}
	if len(ops) == 0 {
		return registry.Output{}, fmt.Errorf("ops wajib diisi (url|base64|hex|unicode, dipisah koma)")
	}
	if len(ops) > encodeOpsMax {
		return registry.Output{}, fmt.Errorf("rantai %d op melebihi batas %d", len(ops), encodeOpsMax)
	}

	current := input
	steps := make([]map[string]any, 0, len(ops))
	for i, op := range ops {
		next, err := applyEncodeOp(op, current)
		if err != nil {
			return registry.Output{}, err
		}
		current = next
		// Encoding boleh membesar (hex menggandakan byte) — hasil yang
		// melewati batas ditolak, BUKAN dipotong diam-diam: payload yang
		// terpotong bukan lagi payload yang sama.
		if len(current) > encodeInputMax {
			return registry.Output{}, fmt.Errorf("hasil rantai %d byte melebihi batas %d setelah op %d (%s) — kurangi input atau panjang rantai",
				len(current), encodeInputMax, i+1, op)
		}
		steps = append(steps, map[string]any{"op": op, "output": current})
	}

	// Counter via emitter: jalur ber-gate (bila kelak berubah) membaca
	// counter dari DB, bukan dari SummarySpec.
	ev.Counter("ops", int64(len(ops)))

	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "encode_chain",
		Status:   "ok",
		Counters: map[string]int64{"ops": int64(len(ops))},
		Fields: map[string]any{
			"result": current,
			"steps":  steps,
			"input":  input,
		},
	}}, nil
}

// truncateRunes memotong per rune supaya \u escape dan multi-byte tidak
// terpotong di tengah karakter.
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
