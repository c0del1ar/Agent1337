package agent

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/registry"
	"agent1337/internal/tools"
)

// TestToolDefinitionsValidJSONSchema memverifikasi setiap tool manifest
// (seluruh tool bawaan + agent ops + edge-case tanpa param) menghasilkan
// JSON Schema yang valid bagi API LLM ketat (OpenAI/Anthropic/router):
// tidak boleh ada slice nil yang ter-marshal sebagai `null` (mis.
// `"required": null` atau `"enum": null`), setiap array wajib punya
// `items`, dan setiap `required` merujuk ke property yang ada.
func allToolsForSchemaTest() []*registry.Tool {
	fns := tools.RegisterFns()
	all := make([]*registry.Tool, 0, len(fns)+len(AgentOpTools()))
	for _, fn := range fns {
		all = append(all, fn())
	}
	return append(all, AgentOpTools()...)
}

func TestToolDefinitionsValidJSONSchema(t *testing.T) {
	all := allToolsForSchemaTest()
	// Tambahkan edge-case: tool dengan ParamEnum tanpa enum & ParamJSON kosong.
	all = append(all, &registry.Tool{
		Name:        "edge_empty_params",
		Version:     "1.0.0",
		Description: "edge case",
	}, &registry.Tool{
		Name:        "edge_enum_and_json",
		Version:     "1.0.0",
		Description: "edge case",
		Params: []registry.Param{
			{Name: "kind", Type: registry.ParamEnum, Description: "empty enum"},
			{Name: "payload", Type: registry.ParamJSON, Description: "free json"},
		},
	})

	defs := ToolDefinitions(all)
	if len(defs) != len(all) {
		t.Fatalf("ToolDefinitions returned %d defs, want %d", len(defs), len(all))
	}

	for _, def := range defs {
		raw, err := json.Marshal(def.Function.Parameters)
		if err != nil {
			t.Fatalf("%s: json.Marshal(Parameters): %v", def.Function.Name, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: json.Unmarshal(Parameters): %v", def.Function.Name, err)
		}
		validateSchemaObject(t, def.Function.Name, "$", doc)
	}
}

func validateSchemaObject(t *testing.T, toolName, path string, obj map[string]any) {
	t.Helper()
	if obj == nil {
		t.Fatalf("%s (%s): schema object is null", toolName, path)
	}
	for k, v := range obj {
		if v == nil {
			t.Errorf("%s (%s.%s): JSON value is null (likely nil slice/map in Go)", toolName, path, k)
		}
	}

	typ, _ := obj["type"].(string)
	if typ == "" {
		t.Errorf("%s (%s): missing non-empty \"type\"", toolName, path)
		return
	}

	switch typ {
	case "object":
		props, _ := obj["properties"].(map[string]any)
		if _, hasProps := obj["properties"]; hasProps && props == nil {
			t.Errorf("%s (%s): \"properties\" must be an object, got %T", toolName, path, obj["properties"])
		}
		if reqRaw, hasReq := obj["required"]; hasReq {
			reqSlice, ok := reqRaw.([]any)
			if !ok {
				t.Errorf("%s (%s): \"required\" must be an array, got %T (%v)", toolName, path, reqRaw, reqRaw)
			} else {
				for _, r := range reqSlice {
					name, ok := r.(string)
					if !ok || name == "" {
						t.Errorf("%s (%s): \"required\" entry must be non-empty string, got %#v", toolName, path, r)
						continue
					}
					if _, exists := props[name]; !exists {
						t.Errorf("%s (%s): \"required\" references unknown property %q", toolName, path, name)
					}
				}
			}
		}
		for propName, propVal := range props {
			propMap, ok := propVal.(map[string]any)
			if !ok {
				t.Errorf("%s (%s.properties.%s): property schema must be object, got %T", toolName, path, propName, propVal)
				continue
			}
			validateSchemaObject(t, toolName, path+".properties."+propName, propMap)
		}
	case "array":
		items, ok := obj["items"].(map[string]any)
		if !ok || items == nil {
			t.Errorf("%s (%s): array schema missing \"items\" object", toolName, path)
			return
		}
		validateSchemaObject(t, toolName, path+".items", items)
	case "string":
		if enumRaw, hasEnum := obj["enum"]; hasEnum {
			enumSlice, ok := enumRaw.([]any)
			if !ok || len(enumSlice) == 0 {
				t.Errorf("%s (%s): \"enum\" must be a non-empty array, got %T (%v)", toolName, path, enumRaw, enumRaw)
			}
		}
	case "integer", "number", "boolean":
	default:
		t.Errorf("%s (%s): unexpected JSON Schema type %q", toolName, path, typ)
	}
}

// TestToolDefinitionsLiveLLM menguji seluruh manifest tool terhadap endpoint
// OpenAI-compatible nyata (opt-in: AGENT1337_TEST_LLM_URL, AGENT1337_TEST_LLM_KEY,
// AGENT1337_TEST_LLM_MODEL) untuk memastikan provider menerima seluruh schema.
func TestToolDefinitionsLiveLLM(t *testing.T) {
	baseURL := os.Getenv("AGENT1337_TEST_LLM_URL")
	apiKey := os.Getenv("AGENT1337_TEST_LLM_KEY")
	model := os.Getenv("AGENT1337_TEST_LLM_MODEL")
	if baseURL == "" || apiKey == "" || model == "" {
		t.Skip("opt-in: set AGENT1337_TEST_LLM_URL, AGENT1337_TEST_LLM_KEY, AGENT1337_TEST_LLM_MODEL")
	}

	all := allToolsForSchemaTest()
	defs := ToolDefinitions(all)

	client := llm.New(llm.Config{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   model,
		Timeout: 45 * time.Second,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	res, err := client.StreamChat(ctx, llm.Request{
		Model: model,
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "Reply with only OK."},
		},
		Tools: defs,
	}, func(llm.StreamEvent) error { return nil })
	if err != nil {
		t.Fatalf("StreamChat(%s) rejected tool definitions: %v", model, err)
	}
	t.Logf("model=%s accepted %d tool definitions (finish=%s content=%q)", model, len(defs), res.FinishReason, res.Content)
}
