package mcp

// Elicitation end-to-end: server MCP meminta input user DI TENGAH call
// (multi-round-trip middleware SDK), handler kami menampilkannya ke
// chat (mcp:elicit) dan MEMBLOKIR sampai user menjawab — watchdog
// timeout call dijeda selama itu, jadi waktu manusia tidak memicu
// timeout jaringan.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/oklog/ulid/v2"

	"agent1337/internal/registry"
)

// runElicitServer: server MCP dengan tool "ask" yang memakai pola
// multi-round-trip — call pertama mengembalikan InputRequests (form),
// retry membawa InputResponses dan menghasilkan jawaban akhir.
func runElicitServer() int {
	srv := mcp.NewServer(&mcp.Implementation{Name: "fake-eliciting", Version: "0.0.1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "ask"}, func(_ context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		if len(req.Params.InputResponses) == 0 {
			return &mcp.CallToolResult{
				InputRequests: mcp.InputRequestMap{
					"scope": &mcp.ElicitParams{
						Message: "Which scope should I target?",
						RequestedSchema: map[string]any{
							"type": "object",
							"properties": map[string]any{
								"scope": map[string]any{"type": "string", "description": "CIDR or host"},
							},
							"required": []string{"scope"},
						},
					},
				},
				RequestState: "step=1",
			}, nil, nil
		}
		res, _ := req.Params.InputResponses["scope"].(*mcp.ElicitResult)
		scope := ""
		if res != nil && res.Content != nil {
			scope, _ = res.Content["scope"].(string)
		}
		action := "cancel"
		if res != nil {
			action = res.Action
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("action=%s scope=%s", action, scope)}},
		}, nil, nil
	})
	if err := srv.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "fake eliciting server:", err)
		return 1
	}
	return 0
}

// elicitServerConfig menjalankan test binary ini sebagai server yang
// meng-elicitation (env kedua, pembeda dari fake stdio biasa).
func elicitServerConfig(name string) ServerConfig {
	return ServerConfig{
		Name:     name,
		Command:  os.Args[0],
		Args:     []string{"-test.run=^$"},
		Env:      map[string]string{fakeElicitEnv: "1"},
		Enabled:  true,
		TimeoutS: 10,
	}
}

// emitCollector menampung event Emitter untuk assersi.
type emitCollector struct {
	mu      sync.Mutex
	names   []string
	payload []any
}

func (c *emitCollector) Emit(event string, payload any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.names = append(c.names, event)
	c.payload = append(c.payload, payload)
}

func (c *emitCollector) of(name string) []any {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []any
	for i, n := range c.names {
		if n == name {
			out = append(out, c.payload[i])
		}
	}
	return out
}

// callRes hasil satu Call untuk goroutine test.
type callRes struct {
	sum *registry.SummarySpec
	err error
}

// waitForElicit menunggu event mcp:elicit dan mengembalikan payloadnya.
// Bila call justru selesai/gagal lebih dulu, error-nya yang dilaporkan.
func waitForElicit(t *testing.T, em *emitCollector, done chan callRes, minCount int) ElicitPayload {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if evs := em.of("mcp:elicit"); len(evs) >= minCount {
			return evs[len(evs)-1].(ElicitPayload)
		}
		select {
		case r := <-done:
			t.Fatalf("call selesai tanpa elicitation: err=%v samples=%v", r.err, r.sum)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("event mcp:elicit tidak muncul")
	return ElicitPayload{}
}

func TestElicitationAcceptRoundTrip(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	em := &emitCollector{}
	m.SetEmitter(em)
	t.Cleanup(m.Close)
	if err := m.Save(ctx, Config{Servers: []ServerConfig{elicitServerConfig("fake")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	done := make(chan callRes, 1)
	go func() {
		sum, _, err := m.Call(ctx, "mcp_fake__ask", nil)
		done <- callRes{sum, err}
	}()

	// Form muncul di event: server + conv routing + schema lengkap.
	ev := waitForElicit(t, em, done, 1)
	if ev.ID == "" || ev.Server != "fake" || ev.Tool != "ask" {
		t.Fatalf("payload = %+v", ev)
	}
	if !strings.Contains(ev.Message, "Which scope") {
		t.Fatalf("message = %q", ev.Message)
	}
	if !strings.Contains(string(ev.Schema), `"scope"`) {
		t.Fatalf("schema tidak membawa properti scope: %s", ev.Schema)
	}

	if pending := m.PendingElicitations(); len(pending) != 1 || pending[0].ID != ev.ID || string(pending[0].Schema) != string(ev.Schema) {
		t.Fatalf("snapshot missing active form: %+v", pending)
	}
	// User menjawab accept + isi form.
	if err := m.ElicitRespond(ev.ID, "accept", map[string]any{"scope": "10.0.0.0/24"}); err != nil {
		t.Fatalf("ElicitRespond: %v", err)
	}

	select {
	case r := <-done:
		if len(m.PendingElicitations()) != 0 {
			t.Fatal("snapshot contains completed form")
		}
		if r.err != nil {
			t.Fatalf("Call: %v", r.err)
		}
		if got := strings.Join(r.sum.Samples, "\n"); !strings.Contains(got, "action=accept scope=10.0.0.0/24") {
			t.Fatalf("hasil = %q, ingin jawaban user sampai ke server", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Call tidak selesai — elicitation macet")
	}
}

func TestElicitationDeclineAndSingleRespond(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	em := &emitCollector{}
	m.SetEmitter(em)
	t.Cleanup(m.Close)
	if err := m.Save(ctx, Config{Servers: []ServerConfig{elicitServerConfig("fake")}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	done := make(chan callRes, 1)
	go func() {
		sum, _, err := m.Call(ctx, "mcp_fake__ask", nil)
		done <- callRes{sum, err}
	}()
	ev := waitForElicit(t, em, done, 1)

	// Jawaban kedua ditolak: channel sudah terisi oleh yang pertama.
	if err := m.ElicitRespond(ev.ID, "accept", map[string]any{"scope": "x"}); err != nil {
		t.Fatalf("ElicitRespond pertama: %v", err)
	}
	if err := m.ElicitRespond(ev.ID, "accept", map[string]any{"scope": "y"}); err == nil {
		t.Fatal("jawaban kedua harus ditolak")
	}
	// ID tak dikenal juga ditolak dengan pesan jelas.
	if err := m.ElicitRespond("e_tidak_ada", "accept", nil); err == nil {
		t.Fatal("ElicitRespond untuk id tak dikenal harus error")
	}

	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("Call: %v", r.err)
		}
		if !strings.Contains(strings.Join(r.sum.Samples, "\n"), "action=accept scope=x") {
			t.Fatalf("hasil = %v", r.sum.Samples)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Call tidak selesai")
	}

	// Decline: server melihat action=decline tanpa content.
	done2 := make(chan callRes, 1)
	go func() {
		sum, _, err := m.Call(ctx, "mcp_fake__ask", nil)
		done2 <- callRes{sum, err}
	}()
	ev2 := waitForElicit(t, em, done2, 2)
	if err := m.ElicitRespond(ev2.ID, "decline", nil); err != nil {
		t.Fatalf("ElicitRespond decline: %v", err)
	}
	select {
	case r := <-done2:
		if r.err != nil {
			t.Fatalf("Call: %v", r.err)
		}
		if !strings.Contains(strings.Join(r.sum.Samples, "\n"), "action=decline") {
			t.Fatalf("hasil = %v", r.sum.Samples)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Call tidak selesai")
	}
}

// Watchdog dijeda: form dijawab SETELAH timeout asli berlalu — tanpa
// jeda, ctx call sudah mati di detik ke-2 dan elicitation batal.
func TestElicitationPausesCallTimeout(t *testing.T) {
	ctx := context.Background()
	m := New(testDB(t), nil)
	em := &emitCollector{}
	m.SetEmitter(em)
	t.Cleanup(m.Close)

	cfg := elicitServerConfig("fake")
	cfg.TimeoutS = 2
	if err := m.Save(ctx, Config{Servers: []ServerConfig{cfg}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	done := make(chan callRes, 1)
	go func() {
		sum, _, err := m.Call(ctx, "mcp_fake__ask", nil)
		done <- callRes{sum, err}
	}()
	ev := waitForElicit(t, em, done, 1)

	// Jawab setelah timeout asli (2s) berlalu.
	time.Sleep(2500 * time.Millisecond)
	if err := m.ElicitRespond(ev.ID, "accept", map[string]any{"scope": "late-but-fine"}); err != nil {
		t.Fatalf("ElicitRespond: %v", err)
	}

	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("Call gagal — watchdog tidak dijeda saat menunggu user: %v", r.err)
		}
		if !strings.Contains(strings.Join(r.sum.Samples, "\n"), "action=accept scope=late-but-fine") {
			t.Fatalf("hasil = %v", r.sum.Samples)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Call tidak selesai")
	}
}

// ID elicitation dihasilkan ulid — unik lintas server/call.
var _ = ulid.Make().String
