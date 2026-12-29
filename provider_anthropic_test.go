package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/llm"
	"agent1337/internal/providerapi"
)

func TestAnthropicConnectionThroughRuntime(t *testing.T) {
	t.Setenv("AGENT1337_API_BASE_URL", "")
	app := newWorkspaceTestApp(t)
	const key = "synthetic-messages-credential"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != key || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Error("incorrect protocol headers")
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			if r.URL.Query().Get("after_id") == "first" {
				fmt.Fprint(w, `{"data":[{"id":"second","max_input_tokens":16384}],"has_more":false}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"first"}],"has_more":true,"last_id":"first"}`)
			}
		case "POST /v1/messages":
			var body struct {
				Model     string
				Stream    bool
				MaxTokens int `json:"max_tokens"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "second" || !body.Stream || body.MaxTokens == 0 {
				t.Error("wrong runtime payload")
			}
			fmt.Fprint(w, `event: message_start
data: {"type":"message_start"}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}
data: {"type":"content_block_stop","index":0}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}
data: {"type":"message_stop"}
`)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	saved, err := app.CustomProvidersSave([]providerapi.CustomProvider{{Name: "Native", BaseURL: srv.URL + "/v1", Protocol: providerapi.ProtocolAnthropic, APIKey: key}})
	if err != nil || len(saved.List) != 1 || saved.List[0].Protocol != "anthropic" || strings.Contains(mustJSON(saved), key) {
		t.Fatal("save must preserve protocol and mask credential", err)
	}
	cp := saved.List[0]
	models, err := app.CustomProviderModels(cp.ID)
	if err != nil || strings.Join(models, ",") != "first,second" {
		t.Fatal(models, err)
	}
	activation, err := app.CustomProviderActivate(cp.ID, ProviderActivationOptions{})
	if err != nil || !activation.Verified {
		t.Fatal("native activation failed", err)
	}
	if res := app.ProviderTest(); !res.Ok {
		t.Fatal(res.Error)
	}
	if ids, err := app.ProviderModels(); err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	if info, err := app.ProviderSetModel("second"); err != nil || info.Protocol != "anthropic" || info.Model != "second" {
		t.Fatal("model change lost route", err)
	}
	cp.Protocol = ""
	if _, err = app.CustomProvidersSave([]providerapi.CustomProvider{cp}); err == nil {
		t.Fatal("protocol change reused connection identity")
	}
	clientFor := agent.ProviderFromSettingsWithCapabilities(app.db,
		func() (string, error) { t.Fatal("read managed key"); return "", nil }, "", app.chatModelCapabilities)
	client, err := clientFor(app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := client.InputBudget(); got != 16384 {
		t.Fatalf("native input-only budget = %d, want 16,384", got)
	}
	res, err := client.StreamChat(app.ctx, llm.Request{Messages: []llm.Message{{Role: "user", Content: "hello"}}}, func(llm.StreamEvent) error { return nil })
	if err != nil || res.Content != "hello" || res.FinishReason != "stop" {
		t.Fatal(res, err)
	}
}

func TestUnknownProtocolCannotRoute(t *testing.T) {
	t.Setenv("AGENT1337_API_BASE_URL", "")
	const raw = `[{"id":"id","name":"test","protocol":"unsupported","baseUrl":"https://example.test/v1","model":"one"}]`
	if _, err := providerapi.ParseCustomProviders(raw); err == nil {
		t.Fatal("saved unknown protocol")
	}
	if _, _, err := providerapi.EffectiveChatEndpoint(map[string]string{providerapi.SettingCustomProviders: raw, providerapi.SettingCustomActive: `"id"`}); err == nil {
		t.Fatal("unknown protocol routed")
	}
}
