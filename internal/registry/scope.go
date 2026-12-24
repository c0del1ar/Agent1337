package registry

// Kontrak scope_add (ADR 0004/0005 ekosistem bug bounty): agent membaca
// halaman program/engagement lewat browser, lalu mendaftarkan target
// yang dia temukan ke Program Scope proyek. Nilai ditulis HANYA lewat
// closure yang di-inject gateway (pola FindingSaveFunc/TodoSaveFunc) —
// tool tidak pernah impor programs/store. Tulisannya ber-gate
// (RiskHigh): user menyetujui DAFTAR target yang didaftarkan agent.

// ScopeEntryDraft satu target yang diajukan agent dari halaman program.
type ScopeEntryDraft struct {
	Kind     string `json:"kind"` // domain | wildcard_domain | url | cidr | mobile_app | other
	Value    string `json:"value"`
	Excluded bool   `json:"excluded,omitempty"`
}

// ScopeMeta identitas program opsional — field kosong berarti "biarkan
// nilai lama". Diisi agent kalau halaman program menyebutkannya.
type ScopeMeta struct {
	Platform  string `json:"platform,omitempty"`
	Handle    string `json:"handle,omitempty"`
	Name      string `json:"name,omitempty"`
	PolicyURL string `json:"policyUrl,omitempty"`
}

// ScopeSaveResult hasil pendaftaran.
type ScopeSaveResult struct {
	Added      int `json:"added"`
	Duplicates int `json:"duplicates"` // kind+value sudah ada di scope
	Total      int `json:"total"`      // total entri scope setelah penambahan
}

// ScopeSaveFunc di-inject gateway ke Input.Extra["scope_save"], terikat
// percakapan proyek. Implementasi: dedupe kind+value, validasi per entri,
// simpan config, audit scope.change.
type ScopeSaveFunc func(entries []ScopeEntryDraft, meta ScopeMeta) (ScopeSaveResult, error)
