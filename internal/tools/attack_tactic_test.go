package tools

import (
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// TestRegisteredToolsMapToTactic menutup celah yang paling mungkin
// terjadi di masa depan: tool baru dengan MitreID yang tidak ada di
// tabel taktik registry akan hilang dari matriks ATT&CK tanpa error,
// dan coverage-nya diam-diam bolong.
func TestRegisteredToolsMapToTactic(t *testing.T) {
	registerAllOnce.Do(RegisterAll)

	missing := []string{}
	mapped := 0
	for _, tool := range registry.All() {
		if tool.MitreID == "" {
			continue
		}
		mapped++
		if registry.TacticFor(tool.MitreID) == "" {
			missing = append(missing, tool.Name+" ("+tool.MitreID+")")
		}
	}
	if len(missing) > 0 {
		t.Fatalf("tool ber-MitreID tapi taktiknya tidak dikenal: %s", strings.Join(missing, ", "))
	}
	// Guard terhadap test yang lolos karena tidak ada yang diperiksa.
	if mapped == 0 {
		t.Fatal("tidak ada tool ber-MitreID; test ini tidak memeriksa apa pun")
	}
}
