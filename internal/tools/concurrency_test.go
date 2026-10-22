package tools

import (
	"runtime"
	"testing"

	"agent1337/internal/registry"
)

// TestDefaultConcurrencyIsCapped: default `concurrency` harus berhenti di
// plafon desktop, bukan mengikuti jumlah core tanpa batas. Mesin 16 core
// dengan multiplier 4 dulu menghasilkan 64 koneksi serentak — cukup untuk
// membuat UI tersendat saat scan dimulai.
func TestDefaultConcurrencyIsCapped(t *testing.T) {
	for _, mult := range []int{2, 4} {
		got := defaultConcurrency(mult)
		if got < 1 {
			t.Errorf("defaultConcurrency(%d) = %d, ingin >= 1", mult, got)
		}
		if got > defaultConcurrencyCap {
			t.Errorf("defaultConcurrency(%d) = %d, melebihi plafon %d", mult, got, defaultConcurrencyCap)
		}
		want := int64(runtime.NumCPU() * mult)
		if want > defaultConcurrencyCap {
			want = defaultConcurrencyCap
		}
		if got != want {
			t.Errorf("defaultConcurrency(%d) = %d, ingin %d", mult, got, want)
		}
	}
}

// TestConcurrencyDefaultsMatchRuntimeFallback: nilai Default di manifest dan
// fallback intParam saat tool dijalankan langsung harus sama, supaya tool
// yang dipanggil tanpa lewat gateway tidak berjalan lebih agresif.
func TestConcurrencyDefaultsMatchRuntimeFallback(t *testing.T) {
	cases := []struct {
		name     string
		tool     *registry.Tool
		fallback int64
	}{
		{"port_scan", PortScan(), defaultConcurrency(2)},
		{"discover_hosts", DiscoverHosts(), defaultConcurrency(2)},
		{"dns_enum", DNSEnum(), defaultConcurrency(4)},
		{"http_probe", HTTPProbe(), defaultConcurrency(2)},
		{"service_banner", ServiceBanner(), defaultConcurrency(2)},
		{"tls_inspect", TLSInspect(), defaultConcurrency(2)},
		{"tls_fingerprint", TLSFingerprint(), defaultConcurrency(2)},
	}
	for _, c := range cases {
		var def any
		for _, p := range c.tool.Params {
			if p.Name == "concurrency" {
				def = p.Default
			}
		}
		if def == nil {
			t.Errorf("%s: tidak punya parameter concurrency", c.name)
			continue
		}
		if def != c.fallback {
			t.Errorf("%s: Default = %v, fallback runtime = %d (harus sama)", c.name, def, c.fallback)
		}
		if def.(int64) > defaultConcurrencyCap {
			t.Errorf("%s: Default = %v melebihi plafon %d", c.name, def, defaultConcurrencyCap)
		}
	}
}
