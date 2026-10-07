package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParseImport mengubah JSON config MCP dari tool lain menjadi kandidat
// ServerConfig — TIDAK menyimpan apa pun; frontend menampilkan hasilnya
// ke user dan menyimpan lewat jalur settings biasa.
//
// Bentuk yang diterima:
//   - Claude Desktop / .mcp.json: {"mcpServers": {"<key>": {...}}}
//     dengan entri stdio (command/args/env) maupun remote
//     (type: http|sse, url, headers).
//   - Ekspor milik aplikasi ini: {"servers": [ServerConfig, ...]} —
//     round-trip antar instalasi.
//   - Peta polos tanpa pembungkus: {"<key>": {...}, ...}.
//
// Semua kandidat dikembalikan DISABLED: user review dulu (nama bisa
// berubah karena sanitasi, transport bisa berbeda istilah tool lain),
// lalu Test + enable. Server yang tidak valid dilaporkan di skipped,
// bukan menggagalkan seluruh impor.
func ParseImport(raw string) (candidates []ServerConfig, skipped []string, err error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return nil, nil, fmt.Errorf("bukan JSON objek yang valid: %w", err)
	}

	if rawServers, ok := root["mcpServers"]; ok {
		return parseNamedServers(rawServers)
	}
	if rawServers, ok := root["servers"]; ok {
		return parseOwnExport(rawServers)
	}
	// Tanpa pembungkus: coba perlakukan root sebagai peta server.
	return parseNamedServers(json.RawMessage(raw))
}

// ParseImportResult adalah bentuk binding: hasil impor terkemas dalam
// satu struct untuk frontend.
func ParseImportResult(raw string) (ImportResult, error) {
	candidates, skipped, err := ParseImport(raw)
	if err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Candidates: candidates, Skipped: skipped}, nil
}

// ImportResult adalah hasil ParseImport untuk binding frontend.
type ImportResult struct {
	Candidates []ServerConfig `json:"candidates"`
	Skipped    []string       `json:"skipped,omitempty"`
}

// rawNamedServer mencerminkan bentuk entri dari tool lain — field
// asing (telemetry dsb.) diabaikan apa adanya.
type rawNamedServer struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func parseNamedServers(raw json.RawMessage) ([]ServerConfig, []string, error) {
	var named map[string]rawNamedServer
	if err := json.Unmarshal(raw, &named); err != nil {
		return nil, nil, fmt.Errorf("struktur tidak dikenal — harapkan objek mcpServers / servers / peta server: %w", err)
	}
	if len(named) == 0 {
		return nil, nil, fmt.Errorf("tidak ada server di dalam config")
	}

	used := map[string]bool{}
	var candidates []ServerConfig
	var skipped []string
	for key, rs := range named {
		name := uniqueImportName(sanitizeImportName(key), used)
		cfg := normalizeImported(name, rs)
		if err := cfg.Validate(); err != nil {
			skipped = append(skipped, fmt.Sprintf("%s: %v", key, err))
			continue
		}
		candidates = append(candidates, cfg)
	}
	return candidates, skipped, nil
}

func parseOwnExport(raw json.RawMessage) ([]ServerConfig, []string, error) {
	var servers []ServerConfig
	if err := json.Unmarshal(raw, &servers); err != nil {
		return nil, nil, fmt.Errorf("servers: %w", err)
	}
	used := map[string]bool{}
	var candidates []ServerConfig
	var skipped []string
	for i := range servers {
		servers[i].Enabled = false // user review dulu setelah impor
		if err := servers[i].Validate(); err != nil {
			skipped = append(skipped, fmt.Sprintf("%s: %v", servers[i].Name, err))
			continue
		}
		name := uniqueImportName(sanitizeImportName(servers[i].Name), used)
		servers[i].Name = name
		candidates = append(candidates, servers[i])
	}
	return candidates, skipped, nil
}

// normalizeImported menerjemahkan entri tool lain ke ServerConfig:
// istilah transport bervariasi antar tool ("http", "sse", "stdio",
// kadang hanya "url" tanpa type), dan stdio dari tool lain tidak boleh
// membawa headers (field remote milik kita).
func normalizeImported(name string, rs rawNamedServer) ServerConfig {
	transport := ""
	switch strings.ToLower(strings.TrimSpace(rs.Type)) {
	case "http", "http-streamable", "streamable_http", "streamable-http", "streamable":
		transport = TransportHTTP
	case "sse":
		transport = TransportSSE
	case "stdio":
		transport = TransportStdio
	}
	if transport == "" && strings.TrimSpace(rs.URL) != "" {
		transport = TransportHTTP // url tanpa type: remote, default streamable
	}
	cfg := ServerConfig{
		Name:      name,
		Transport: transport,
		Command:   strings.TrimSpace(rs.Command),
		Args:      rs.Args,
		Env:       rs.Env,
		URL:       strings.TrimSpace(rs.URL),
		Headers:   rs.Headers,
		Enabled:   false,
	}
	// Headers IKUT apa pun transportnya: stdio yang membawa headers
	// harus ditolak Validate (dengan alasan di skipped), bukan
	// kredensialnya dibuang diam-diam.
	return cfg
}

// sanitizeImportName menormalkan key config tool lain ke nama
// snake_case kita: huruf kecil/angka saja, sisanya underscore, tanpa
// _ berlebihan di tepi. Kosong jatuh ke "imported".
func sanitizeImportName(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(key)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" {
		name = "imported"
	}
	return name
}

// uniqueImportName memastikan nama unik di dalam satu batch impor:
// tabrakan dapat suffix angka (_2, _3, ...) — tabrakan dengan config
// yang sudah tersimpan ditangani frontend/di Save.
func uniqueImportName(base string, used map[string]bool) string {
	if !used[base] {
		used[base] = true
		return base
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s_%d", base, n)
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}
