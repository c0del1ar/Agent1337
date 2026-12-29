package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/llm"
)

func TestDiscoveredModelLimitBoundsTextReply(t *testing.T) {
	t.Setenv("AGENT1337_API_BASE_URL", "")
	app := newWorkspaceTestApp(t)
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			fmt.Fprint(w, `{"data":[{"id":"small","context_length":8192},{"id":"tiny","context_length":512},{"id":"other"}]}`)
		case "POST /v1/chat/completions":
			posts.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Notes ready.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rawCatalogSettings(t, app, fmt.Sprintf(`[{"id":"local","name":"Workshop","baseUrl":"%s/v1","model":"small"}]`, srv.URL), "local")
	clientFor := agent.ProviderFromSettingsWithCapabilities(app.db, nil, "", app.chatModelCapabilities)
	budget := func() int {
		t.Helper()
		client, err := clientFor(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return client.InputBudget()
	}
	if got := budget(); got != llm.ChatInputBudget(0) {
		t.Fatalf("undiscovered route budget = %d", got)
	}
	if check := app.ProviderTest(); !check.Ok {
		t.Fatalf("test endpoint: %+v", check)
	}
	if got := budget(); got != 4096 {
		t.Fatalf("discovered 8,192-token model input budget = %d, want 4,096", got)
	}

	runtime := agent.New(app.gateway, app.db, clientFor, nil, app.logger)
	conv, err := app.db.CreateConversation(t.Context(), "Workshop", "")
	if err != nil {
		t.Fatal(err)
	}
	largePrompt := "/reply Summarize: " + strings.Repeat("Workshop notes. ", 950)
	if err := runtime.Send(t.Context(), conv.ID, largePrompt, nil); err != nil {
		t.Fatal(err)
	}
	if got := posts.Load(); got != 0 {
		t.Fatalf("oversized text reply reached the provider %d times", got)
	}
	rows, err := app.db.ListMessages(t.Context(), conv.ID)
	if err != nil || len(rows) == 0 || !strings.Contains(rows[len(rows)-1].Content, "exceed the estimated context budget") {
		t.Fatalf("missing budget error in the saved conversation: %v, %v", rows, err)
	}
	if err := runtime.Send(t.Context(), conv.ID, "/reply Confirm the agenda is ready.", nil); err != nil {
		t.Fatal(err)
	}
	if got := posts.Load(); got != 1 {
		t.Fatalf("short text reply reached the bounded provider %d times, want 1", got)
	}

	if _, err := app.ProviderSetModel("tiny"); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Send(t.Context(), conv.ID, "Summarize our workshop agenda.", nil); err != nil {
		t.Fatal(err)
	}
	rows, err = app.db.ListMessages(t.Context(), conv.ID)
	if err != nil || len(rows) == 0 || !strings.Contains(rows[len(rows)-1].Content, "workspace context exceeds") {
		t.Fatalf("missing workspace budget guidance in saved conversation: %v, %v", rows, err)
	}
	if got := posts.Load(); got != 1 {
		t.Fatalf("workspace context above the model limit changed the provider call count to %d", got)
	}

	if _, err := app.ProviderSetModel("other"); err != nil {
		t.Fatal(err)
	}
	if got := budget(); got != llm.ChatInputBudget(0) {
		t.Fatalf("model with no advertised limit inherited another model’s budget: %d", got)
	}
	if err := runtime.Send(t.Context(), conv.ID, "/reply Confirm the agenda is ready.", nil); err != nil {
		t.Fatal(err)
	}
	if got := posts.Load(); got != 2 {
		t.Fatalf("reply after switching models left the provider call count at %d, want 2", got)
	}
}
