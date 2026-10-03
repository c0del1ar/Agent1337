package gateway

import (
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// TestValidateParamsUnknownParamIsDeterministic mengunci bahwa pesan error
// untuk param tak dikenal menunjuk param yang sama setiap kali. `args` map,
// jadi `for k := range args` mengacak param mana yang pertama ketemu —
// dengan lebih dari satu param asing, error yang sama menunjuk field
// berbeda tiap run. Untuk gateway (komponen yang menolak panggilan model),
// pesan yang tidak reproducible berarti hasil audit juga tidak reproducible.
func TestValidateParamsUnknownParamIsDeterministic(t *testing.T) {
	tool := &registry.Tool{
		Name: "demo_tool",
		Params: []registry.Param{
			{Name: "target", Type: registry.ParamString, Required: true},
			{Name: "mode", Type: registry.ParamString, Default: "fast"},
		},
	}
	// Tiga param asing: tanpa pengurutan, error menunjuk "zulu", "alpha",
	// atau "mike" secara acak. Yang benar selalu yang terkecil: "alpha".
	args := map[string]any{
		"target": "https://example.test",
		"zulu":   1,
		"alpha":  2,
		"mike":   3,
	}

	want := ""
	for run := 0; run < 25; run++ {
		_, err := ValidateParams(tool, args)
		if err == nil {
			t.Fatalf("run %d: ValidateParams tidak menolak param asing", run)
		}
		msg := err.Error()
		if !strings.Contains(msg, `parameter "alpha"`) {
			t.Fatalf("run %d: error = %q, ingin menyebut param \"alpha\" (terkecil secara leksikografis)", run, msg)
		}
		if run == 0 {
			want = msg
			continue
		}
		if msg != want {
			t.Fatalf("run %d: error = %q, ingin %q", run, msg, want)
		}
	}

	// Params yang dikenal tetap diterima, dan default terisi.
	clean, err := ValidateParams(tool, map[string]any{"target": "https://example.test"})
	if err != nil {
		t.Fatalf("params valid ditolak: %v", err)
	}
	if clean["mode"] != "fast" {
		t.Errorf("default mode = %v, ingin \"fast\"", clean["mode"])
	}
	if clean["target"] != "https://example.test" {
		t.Errorf("target = %v, ingin https://example.test", clean["target"])
	}

	// Param wajib yang hilang tetap ditolak dengan pesan yang benar.
	if _, err := ValidateParams(tool, map[string]any{"mode": "slow"}); err == nil {
		t.Error("param wajib hilang tidak ditolak")
	}
}
