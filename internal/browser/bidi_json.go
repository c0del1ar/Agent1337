package browser

// Decoder nilai ter-serialisasi WebDriver BiDi → JSON biasa. BiDi tidak
// mengembalikan JSON polos: setiap nilai dibungkus {type, value} dan
// entry object berupa pasangan [key, nilaiTerSerialisasi]. Decoder ini
// satu pintu supaya lapisan atas (snapshot, ensureRefAlive, dst.) makan
// json.RawMessage yang sama dari kedua driver.

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// decodeBidiValue raw JSON BiDi → JSON polos.
func decodeBidiValue(raw json.RawMessage) (json.RawMessage, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("parse nilai BiDi: %w", err)
	}
	conv, err := bidiToGo(v)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(conv)
	if err != nil {
		return nil, fmt.Errorf("serialisasi nilai BiDi: %w", err)
	}
	return out, nil
}

// bidiKnownTypes tipe nilai ter-serialisasi BiDi — map DENGAN "type"
// ini dibungkus nilai; map tanpa itu = object JSON polos (hasil command
// biasa seperti {url, context}) yang hanya dilewati rekursif.
var bidiKnownTypes = map[string]bool{
	"object": true, "map": true, "array": true, "set": true,
	"string": true, "number": true, "boolean": true,
	"null": true, "undefined": true, "bigint": true,
	"regexp": true, "date": true, "error": true, "exception": true,
	"node": true, "window": true, "symbol": true,
	"weakmap": true, "weakset": true, "handle": true,
}

// bidiToGo konversi rekursif nilai ter-serialisasi ke nilai Go yang bisa
// di-marshal encoding/json. Tipe tak dikenal (node handle dsb.) jatuh ke
// null — snapshot kita hanya mengembalikan JSON-able object.
func bidiToGo(v any) (any, error) {
	switch t := v.(type) {
	case nil, string, bool, json.Number:
		return t, nil
	case []any:
		out := make([]any, 0, len(t))
		for _, it := range t {
			c, err := bidiToGo(it)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	case map[string]any:
		typ, _ := t["type"].(string)
		if !bidiKnownTypes[typ] {
			// Map polos (hasil command / object JSON biasa) — rekursif.
			out := map[string]any{}
			for k, vv := range t {
				c, err := bidiToGo(vv)
				if err != nil {
					return nil, err
				}
				out[k] = c
			}
			return out, nil
		}
		switch typ {
		case "object", "map":
			// value = list pasangan [key, nilaiTerSerialisasi].
			pairs, _ := t["value"].([]any)
			out := map[string]any{}
			for _, p := range pairs {
				pair, ok := p.([]any)
				if !ok || len(pair) != 2 {
					continue
				}
				key, ok := pair[0].(string)
				if !ok {
					continue
				}
				val, err := bidiToGo(pair[1])
				if err != nil {
					return nil, err
				}
				out[key] = val
			}
			return out, nil
		case "array", "set":
			items, _ := t["value"].([]any)
			out := make([]any, 0, len(items))
			for _, it := range items {
				c, err := bidiToGo(it)
				if err != nil {
					return nil, err
				}
				out = append(out, c)
			}
			return out, nil
		case "string", "number", "boolean":
			return t["value"], nil
		case "null", "undefined":
			return nil, nil
		default:
			// date/regexp/node/handle: tidak dipakai snapshot — null.
			return nil, nil
		}
	default:
		return nil, fmt.Errorf("nilai BiDi tidak dikenal: %T", v)
	}
}
