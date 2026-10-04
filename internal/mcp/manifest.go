package mcp

import (
	"encoding/json"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// Prefix penanda tool MCP. Tool native tidak pernah diawali string ini,
// jadi penandanya tidak pernah menebak.
const Prefix = "mcp_"

// Separator namespace: dua garis bawah. Nama tool MCP boleh mengandung
// satu garis bawah (snake_case server kita), jadi satu garis bawah tidak
// cukup untuk memisahkan server dari tool.
const sep = "__"

// ToolName membangun nama manifest dari server + tool MCP:
// mcp_<server>__<tool>. Deterministik dan bisa dibalik.
func ToolName(server, tool string) string {
	return Prefix + server + sep + tool
}

// SplitToolName membalik ToolName. ok=false kalau nama tidak berpola
// mcp_<server>__<tool>: prefix salah, separator tidak ada, atau salah satu
// sisanya kosong.
func SplitToolName(name string) (server, tool string, ok bool) {
	if !strings.HasPrefix(name, Prefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, Prefix)
	i := strings.Index(rest, sep)
	if i <= 0 || i+len(sep) >= len(rest) {
		return "", "", false
	}
	return rest[:i], rest[i+len(sep):], true
}

// IsToolName melapor apakah sebuah nama tool berasal dari MCP. Dipakai
// gateway untuk memutuskan jalur eksekusi tanpa mencari daftar dulu.
//
// Delegasi ke SplitToolName, bukan cek prefix terpisah: nama seperti
// "mcp_acme__" lolos cek prefix tapi tidak punya nama tool di belakang
// separator, dan meneruskannya ke jalur MCP hanya menghasilkan pesan
// error yang membingungkan.
func IsToolName(name string) bool {
	_, _, ok := SplitToolName(name)
	return ok
}

// schemaParam adalah potongan JSON Schema yang kita baca. Bongkar
// dilakukan manual (bukan lewat struct bertipe penuh) supaya perubahan
// kecil di server tidak gagal total: field yang tak dikenal diabaikan.
type schemaParam struct {
	Type        any    `json:"type"`
	Description string `json:"description"`
	Enum        []any  `json:"enum"`
	Default     any    `json:"default"`
}

type schemaObject struct {
	Type       string                 `json:"type"`
	Properties map[string]schemaParam `json:"properties"`
	Required   []string               `json:"required"`
}

// mapType memetakan tipe JSON Schema ke ParamType kita.
//
// Pemetaan lossy secara DESIGN (PLAN/12 §3): schema yang lebih
// kompleks dari tipe primitif (object, array, oneOf, union) menjadi
// string yang membawa JSON — jujur dan sederhana, bukan pseudo-typing
// yang mengklaim validasi lebih dari yang sebenarnya. Isi param akan
// divalidasi sebagai JSON sebelum dikirim.
func mapType(t any) registry.ParamType {
	s, _ := t.(string)
	switch s {
	case "boolean":
		return registry.ParamBool
	case "integer", "number":
		return registry.ParamInt
	default:
		// string, array, object, kosong, dan apa pun yang tidak dikenal.
		return registry.ParamString
	}
}

// mapSchema mengubah inputSchema server menjadi daftar Param.
func mapSchema(raw any) []registry.Param {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var obj schemaObject
	if err := json.Unmarshal(data, &obj); err != nil || len(obj.Properties) == 0 {
		return nil
	}
	required := map[string]bool{}
	for _, r := range obj.Required {
		required[r] = true
	}

	// Urutan stabil: nama param terurut. Model melihat daftar param di
	// prompt, dan urutan map Go acak akan membuat prompt berubah-ubah
	// antar-sesi tanpa alasan.
	names := make([]string, 0, len(obj.Properties))
	for n := range obj.Properties {
		names = append(names, n)
	}
	sort.Strings(names)

	out := make([]registry.Param, 0, len(names))
	for _, n := range names {
		prm := obj.Properties[n]
		param := registry.Param{
			Name:        n,
			Type:        mapType(prm.Type),
			Required:    required[n],
			Description: prm.Description,
		}
		if param.Description == "" {
			param.Description = "(no description provided by the MCP server)"
		}
		if len(prm.Enum) > 0 {
			vals := make([]string, 0, len(prm.Enum))
			for _, e := range prm.Enum {
				vals = append(vals, scalarString(e))
			}
			param.Enum = vals
			param.Type = registry.ParamEnum
		}
		out = append(out, param)
	}
	return out
}

func scalarString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		b, _ := json.Marshal(x)
		return string(b)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}
