package audit

import (
	"strings"
)

// RedactedPlaceholder menggantikan nilai dari key sensitif di Detail.
const RedactedPlaceholder = "[redacted]"

// sensitiveKeyFragments adalah fragmen nama key yang nilainya tidak
// boleh muncul di audit trail (PLAN/07 §10: "no PII/secrets"). Pencocokan
// dilakukan pada nama key yang sudah dilowercase dan dihapus dari
// pemisah (api_key, apiKey, X-API-Key → "apikey"), lalu dicek mengandung
// salah satu fragmen ini.
var sensitiveKeyFragments = []string{
	"password", "passwd", "pwd",
	"secret",
	"apikey",
	"token", // mencakup access_token, session_token, csrf_token
	"authorization",
	"cookie",
	"credential",
	"privatekey",
}

// redactDetail mengembalikan salinan Detail dengan nilai key sensitif
// diganti RedactedPlaceholder. Kontrak "tanpa rahasia" pada Detail
// (audit.go) tidak lagi mengandalkan disiplin pemanggil: Record memanggil
// ini sebelum menulis, jadi kebocoran lewat nama key sensitif mustahil
// sampai ke file JSONL maupun tabel mirror. Key yang tidak terlihat
// sensitif diteruskan apa adanya — audit yang kaya justru tujuannya.
func redactDetail(d Detail) Detail {
	if d == nil {
		return nil
	}
	out := make(Detail, len(d))
	for k, v := range d {
		if isSensitiveKey(k) {
			out[k] = RedactedPlaceholder
			continue
		}
		out[k] = redactValue(v)
	}
	return out
}

func isSensitiveKey(key string) bool {
	norm := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r + 32
		case r >= 'a' && r <= 'z':
			return r
		case r >= '0' && r <= '9':
			return r
		default:
			return -1 // buang _ - . spasi, dll.
		}
	}, key)
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(norm, frag) {
			return true
		}
	}
	return false
}

// redactValue menelusuri nilai bersarang (map/slice) supaya
// {"conn": {"authorization": "..."}} ikut tersensor. Nilai scalar
// diteruskan tanpa inspeksi isi — penandaan dilakukan per key, bukan
// tebakan pola pada nilainya.
func redactValue(v any) any {
	switch val := v.(type) {
	case Detail:
		return redactDetail(val)
	case map[string]any:
		return redactDetail(Detail(val))
	case map[string]string:
		out := make(map[string]any, len(val))
		for k, s := range val {
			if isSensitiveKey(k) {
				out[k] = RedactedPlaceholder
			} else {
				out[k] = s
			}
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactValue(item)
		}
		return out
	default:
		return v
	}
}
