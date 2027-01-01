package providerapi

import (
	"encoding/json"
	"testing"
)

func TestContextLimitsForModel(t *testing.T) {
	for _, test := range []struct {
		name string
		data string
		want ModelContextLimits
	}{
		{
			name: "narrowest window on selected route",
			data: `[{"id":"target","context_length":32768,"top_provider":{"context_length":8192}},
				{"id":"other","context_length":1024},{"id":"target","context_length":16384}]`,
			want: ModelContextLimits{WindowTokens: 8192},
		},
		{
			name: "input-only field is separate",
			data: `[{"id":"target","context_length":32768,"max_input_tokens":12000}]`,
			want: ModelContextLimits{WindowTokens: 32768, InputTokens: 12000},
		},
		{
			name: "missing or invalid optional fields",
			data: `[{"id":"target","context_length":"4096","max_input_tokens":-8,"top_provider":true},
				{"id":"target","context_length":false,"max_input_tokens":1.5},
				{"id":"target","context_length":0,"max_input_tokens":null},
				{"id":"target"}]`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var models []ModelInfo
			if err := json.Unmarshal([]byte(test.data), &models); err != nil {
				t.Fatal(err)
			}
			if got := ContextLimitsForModel(models, "target"); got != test.want {
				t.Fatalf("context limits = %+v, want %+v", got, test.want)
			}
			if len(ModelIDs(models)) == 0 {
				t.Fatal("optional context metadata hid the model ID")
			}
		})
	}
}
