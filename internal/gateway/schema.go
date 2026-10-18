package gateway

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"agent1337/internal/registry"
)

// ValidateParams memvalidasi args terhadap manifest tool (sumber tunggal
// kebenaran): required, tipe, enum, min/max, dan ekspansi hostlist.
// Mengembalikan params bersih berisi default untuk nilai yang hilang.
func ValidateParams(tool *registry.Tool, args map[string]any) (map[string]any, error) {
	clean := make(map[string]any, len(tool.Params))
	known := make(map[string]bool, len(tool.Params))
	for _, p := range tool.Params {
		known[p.Name] = true
	}

	// Tolak param tak dikenal — model tidak boleh menyelipkan field.
	// Nama param yang disebut di error diurutkan dulu: kalau ada lebih dari
	// satu, pesan yang sama akan menunjuk param yang berbeda tiap run.
	unknown := make([]string, 0, len(args))
	for k := range args {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("parameter %q tidak dikenal untuk tool %s", unknown[0], tool.Name)
	}

	for _, p := range tool.Params {
		raw, present := args[p.Name]
		if !present || isEmpty(raw) {
			if p.Required {
				return nil, fmt.Errorf("parameter wajib %q hilang", p.Name)
			}
			if p.Default != nil {
				clean[p.Name] = p.Default
			}
			continue
		}

		switch p.Type {
		case registry.ParamString, registry.ParamEnum:
			s, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("parameter %q harus string", p.Name)
			}
			s = strings.TrimSpace(s)
			if p.Type == registry.ParamEnum {
				if !enumOk(p.Enum, s) {
					return nil, fmt.Errorf("parameter %q harus salah satu dari: %s", p.Name, strings.Join(p.Enum, "|"))
				}
			}
			clean[p.Name] = s

		case registry.ParamInt:
			n, err := toInt(raw)
			if err != nil {
				return nil, fmt.Errorf("parameter %q harus angka bulat", p.Name)
			}
			if p.Min != nil && n < *p.Min {
				return nil, fmt.Errorf("parameter %q di bawah batas minimum %d", p.Name, *p.Min)
			}
			if p.Max != nil && n > *p.Max {
				return nil, fmt.Errorf("parameter %q di atas batas maksimum %d", p.Name, *p.Max)
			}
			clean[p.Name] = n

		case registry.ParamBool:
			b, ok := raw.(bool)
			if !ok {
				if s, isStr := raw.(string); isStr {
					switch strings.ToLower(s) {
					case "true", "1", "yes":
						b = true
					case "false", "0", "no":
						b = false
					default:
						return nil, fmt.Errorf("parameter %q harus boolean", p.Name)
					}
				} else {
					return nil, fmt.Errorf("parameter %q harus boolean", p.Name)
				}
			}
			clean[p.Name] = b

		case registry.ParamHostlist:
			// Ekspansi final (att:<id> file target, task:<id> chaining)
			// dilakukan gateway di finalizeTargets — di sini cukup
			// validasi bentuknya.
			s, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("parameter %q harus string hostlist", p.Name)
			}
			clean[p.Name] = strings.TrimSpace(s)

		case registry.ParamURL:
			// Validasi bentuk URL; host diperiksa scope di gateway
			// (finalizeTargets) — celah SSRF ditutup di sana.
			s, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("parameter %q harus string URL", p.Name)
			}
			clean[p.Name] = strings.TrimSpace(s)

		case registry.ParamFile:
			// Sampel file (M-A): nama file lampiran atau "att:<id>" —
			// resolusi ke path + pemeriksaan file dilakukan finalizeTargets.
			// Model tidak pernah bisa mengisi path langsung.
			s, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("parameter %q harus nama file lampiran atau att:<id>", p.Name)
			}
			clean[p.Name] = strings.TrimSpace(s)

		case registry.ParamJSON:
			// Nilai terstruktur: diteruskan apa adanya (bentuknya milik
			// tool). String yang berisi JSON — provider kadang mengirim
			// argumen array sebagai string — di-decode dulu supaya tool
			// tidak perlu menebak. Objek/array/scalar lain lolos.
			if s, isStr := raw.(string); isStr {
				trimmed := strings.TrimSpace(s)
				if trimmed == "" {
					if p.Required {
						return nil, fmt.Errorf("parameter wajib %q hilang", p.Name)
					}
					continue
				}
				var v any
				if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
					return nil, fmt.Errorf("parameter %q harus JSON yang valid: %v", p.Name, err)
				}
				clean[p.Name] = v
				continue
			}
			clean[p.Name] = raw

		default:
			return nil, fmt.Errorf("param type %q belum didukung", p.Type)
		}
	}
	return clean, nil
}

func enumOk(allowed []string, v string) bool {
	for _, a := range allowed {
		if a == v {
			return true
		}
	}
	return false
}

func isEmpty(v any) bool {
	switch val := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(val) == ""
	default:
		return false
	}
}

// toInt menerima int/int64/float64/json.Number/string angka — args bisa
// datang dari JSON decode (float64) atau pemanggil Go.
func toInt(raw any) (int64, error) {
	switch v := raw.(type) {
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case int64:
		return v, nil
	case float64:
		if v != float64(int64(v)) {
			return 0, fmt.Errorf("bukan bilangan bulat")
		}
		return int64(v), nil
	case json.Number:
		return strconv.ParseInt(v.String(), 10, 64)
	case string:
		return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	}
	return 0, fmt.Errorf("bukan angka")
}
