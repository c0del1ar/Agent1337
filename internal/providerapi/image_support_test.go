package providerapi

import (
	"encoding/json"
	"testing"
)

func TestModelImageSupportUsesOnlyExplicitMetadata(t *testing.T) {
	tests := []struct {
		name string
		data string
		want ImageSupport
	}{
		{"modalities", `[{"id":"chosen","architecture":{"input_modalities":["text","image"]}}]`, ImageSupported},
		{"native capabilities", `[{"id":"chosen","capabilities":{"image_input":{"supported":false}}}]`, ImageUnsupported},
		{"text-only list", `[{"id":"chosen","architecture":{"input_modalities":["text"]}}]`, ImageUnsupported},
		{"no metadata", `[{"id":"chosen"}]`, ""},
		{"malformed optional fields", `[{"id":"chosen","capabilities":true,"architecture":17}]`, ""},
		{"different model", `[{"id":"other","architecture":{"input_modalities":["image"]}}]`, ""},
		{"conflicting metadata", `[{"id":"chosen","capabilities":{"image_input":{"supported":false}},"architecture":{"input_modalities":["image"]}}]`, ""},
		{"conflicting entries", `[{"id":"chosen","architecture":{"input_modalities":["text"]}},{"id":"chosen","architecture":{"input_modalities":["image"]}}]`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var records []ModelInfo
			if err := json.Unmarshal([]byte(tt.data), &records); err != nil {
				t.Fatal(err)
			}
			if got := ModelImageSupport(records, "chosen"); got != tt.want {
				t.Fatalf("image input support %q, want %q", got, tt.want)
			}
			if len(ModelIDs(records)) == 0 {
				t.Fatal("optional metadata hid the model ID")
			}
		})
	}
}
