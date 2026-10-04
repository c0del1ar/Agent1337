package gateway

// ModelCatalog — daftar model TERKURASI gateway (GATEWAY-PLAN §4, D4):
// id yang dilihat klien ≠ upstream_id yang dikirim ke upstream, plus
// harga per 1k token dalam satuan kredit. Entri PERTAMA = model default
// yang dipilih klien desktop saat aktivasi.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
)

// ModelDef satu baris konfigurasi model.
type ModelDef struct {
	ID              string  `json:"id"`
	UpstreamID      string  `json:"upstream_id"`
	CreditsPer1kIn  float64 `json:"credits_per_1k_in"`
	CreditsPer1kOut float64 `json:"credits_per_1k_out"`
	MaxTokens       int     `json:"max_tokens,omitempty"`
}

// ModelCatalog daftar model; immutable setelah load (dibaca konkuren).
type ModelCatalog struct {
	mu     sync.RWMutex
	models []ModelDef
}

// LoadModels membaca file konfigurasi model.
func LoadModels(path string) (*ModelCatalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("gateway: models file: %w", err)
	}
	var defs []ModelDef
	if err := json.Unmarshal(raw, &defs); err != nil {
		return nil, fmt.Errorf("gateway: models json: %w", err)
	}
	if len(defs) == 0 {
		return nil, errors.New("gateway: models file kosong — klien butuh ≥1 model")
	}
	seen := map[string]bool{}
	for _, d := range defs {
		if d.ID == "" || d.UpstreamID == "" {
			return nil, fmt.Errorf("gateway: model tanpa id/upstream_id: %+v", d)
		}
		if seen[d.ID] {
			return nil, fmt.Errorf("gateway: model id duplikat: %s", d.ID)
		}
		seen[d.ID] = true
	}
	return &ModelCatalog{models: defs}, nil
}

// List semua model (urutan file — entri pertama = default klien).
func (c *ModelCatalog) List() []ModelDef {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]ModelDef, len(c.models))
	copy(out, c.models)
	return out
}

// Lookup id yang dilihat klien → ModelDef; false bila model tidak
// ditawarkan gateway (→ 404/400 di chat, tergantung kebijakan: pakai
// 400 agar beda dari 401/402/429 yang sudah bermakna).
func (c *ModelCatalog) Lookup(id string) (ModelDef, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, m := range c.models {
		if m.ID == id {
			return m, true
		}
	}
	return ModelDef{}, false
}
