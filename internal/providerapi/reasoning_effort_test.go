package providerapi

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestModelReasoningEffortsUsesOnlyExplicitLevels(t *testing.T) {
	tests := []struct {
		name string
		data string
		want []string
	}{
		{"levels", `[{"id":"chosen","capabilities":{"reasoning_effort":{"supported":true,"levels":["high","low","high","other"]}}}]`, []string{"low", "high"}},
		{"unsupported", `[{"id":"chosen","capabilities":{"reasoning_effort":{"supported":false}}}]`, []string{}},
		{"support without levels", `[{"id":"chosen","capabilities":{"reasoning_effort":{"supported":true}}}]`, nil},
		{"another model", `[{"id":"other","capabilities":{"reasoning_effort":{"levels":["low"]}}}]`, nil},
		{"unexpected shape", `[{"id":"chosen","capabilities":{"reasoning_effort":["high"]}}]`, nil},
		{"conflicting entries", `[{"id":"chosen","capabilities":{"reasoning_effort":{"levels":["low"]}}},{"id":"chosen","capabilities":{"reasoning_effort":{"levels":["high"]}}}]`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var models []ModelInfo
			if err := json.Unmarshal([]byte(tt.data), &models); err != nil {
				t.Fatal(err)
			}
			if got := ModelReasoningEfforts(models, "chosen", ""); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("reasoning efforts %#v, want %#v", got, tt.want)
			}
			if native := ModelReasoningEfforts(models, "chosen", ProtocolAnthropic); native == nil || len(native) != 0 {
				t.Fatalf("native Messages should not offer Chat Completions effort levels: %#v", native)
			}
		})
	}
}
