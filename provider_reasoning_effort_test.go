package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/llm"
)

func TestThinkingEffortFollowsDiscoveredModelAcrossRequests(t *testing.T) {
	t.Setenv("AGENT1337_API_BASE_URL", "")
	app := newWorkspaceTestApp(t)
	requests := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"reasoning","capabilities":{"reasoning_effort":{"levels":["low","high"]}}},{"id":"basic"}]}`)
		case "/v1/chat/completions":
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid test request", http.StatusBadRequest)
				return
			}
			requests <- req
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Ready.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rawCatalogSettings(t, app, fmt.Sprintf(`[{"id":"fixture","name":"Test","baseUrl":"%s/v1","model":"reasoning"}]`, srv.URL), "fixture")
	if _, err := app.SettingsSave(map[string]string{"provider.reasoning_effort": marshalSetting("high")}); err != nil {
		t.Fatal(err)
	}
	clientFor := agent.ProviderFromSettingsWithCapabilities(app.db, nil, "", app.chatModelCapabilities)
	send := func(model, want string) {
		t.Helper()
		client, err := clientFor(app.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.StreamChatOnce(app.ctx, llm.Request{
			Model: model, Messages: []llm.Message{{Role: llm.RoleUser, Content: "Summarize the workshop notes."}},
		}, nil); err != nil {
			t.Fatal(err)
		}
		body := <-requests
		got, present := body["reasoning_effort"]
		if (want == "" && present) || (want != "" && got != want) {
			t.Fatalf("reasoning_effort = %v (present %t), want %q", got, present, want)
		}
	}

	send("", "")
	if _, err := app.ProviderModels(); err != nil {
		t.Fatal(err)
	}
	info, err := app.ProviderGet()
	if err != nil || !slices.Equal(info.ReasoningEfforts, []string{"low", "high"}) {
		t.Fatalf("discovered reasoning levels %v, err %v", info.ReasoningEfforts, err)
	}
	send("", "high")
	send("basic", "")
	info, err = app.ProviderSetModel("basic")
	if err != nil || info.ReasoningEfforts != nil {
		t.Fatalf("reasoning levels survived a model switch: %v, err %v", info.ReasoningEfforts, err)
	}
	send("", "")
}
