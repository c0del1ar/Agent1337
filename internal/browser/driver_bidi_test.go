package browser

// Unit test driver BiDI TANPA browser: framing pesan (id-matched,
// respons error) + decoder nilai ter-serialisasi, memakai server
// WebSocket palsu in-process. Jalur nyata Firefox diuji e2e
// (browser_e2e_test.go, skip tanpa firefox).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// dialTestBidi jalankan server WS palsu (handler melayani koneksi lalu
// balas/dorong pesan sesuai skenario test), dial, dan kembalikan sisi
// client. Cleanup ditangani t.Cleanup.
func dialTestBidi(t *testing.T, handler func(c *websocket.Conn)) *websocket.Conn {
	t.Helper()
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		handler(c)
	}))
	t.Cleanup(srv.Close)

	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial server palsu: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// echoHandler balas semua command dengan success + result BiDi dari map.
func echoHandler(results map[string]any) func(*websocket.Conn) {
	return func(c *websocket.Conn) {
		for {
			var msg struct {
				ID     uint64         `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if err := c.ReadJSON(&msg); err != nil {
				return
			}
			result, ok := results[msg.Method]
			if !ok {
				result = nil
			}
			if err := c.WriteJSON(map[string]any{
				"type": "success", "id": msg.ID, "result": result,
			}); err != nil {
				return
			}
		}
	}
}

func newTestBidiDriver(t *testing.T, handler func(c *websocket.Conn)) *bidiDriver {
	t.Helper()
	conn := dialTestBidi(t, handler)
	d := &bidiDriver{
		bin:     "fake-firefox",
		conn:    conn,
		pending: map[uint64]chan bidiResp{},
		prompts: map[string]func(string){},
		done:    make(chan struct{}),
	}
	go d.readPump()
	return d
}

func TestBidiCallMatchesID(t *testing.T) {
	d := newTestBidiDriver(t, echoHandler(map[string]any{
		"test.cmd": "pong", // hasil command = JSON polos
	}))
	for i := 1; i <= 3; i++ {
		raw, err := d.call("test.cmd", map[string]any{"n": i})
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		var s string
		if err := decodeJSON(raw, &s); err != nil || s != "pong" {
			t.Fatalf("call %d hasil = %q, %v", i, s, err)
		}
	}
}

func TestBidiCallError(t *testing.T) {
	conn := dialTestBidi(t, func(c *websocket.Conn) {
		for {
			var msg struct {
				ID     uint64 `json:"id"`
				Method string `json:"method"`
			}
			if err := c.ReadJSON(&msg); err != nil {
				return
			}
			if err := c.WriteJSON(map[string]any{
				"type": "error", "id": msg.ID,
				"error": "unknown command", "message": "browsingContext.nope",
			}); err != nil {
				return
			}
		}
	})
	d := &bidiDriver{conn: conn, pending: map[uint64]chan bidiResp{}, prompts: map[string]func(string){}, done: make(chan struct{})}
	go d.readPump()

	_, err := d.call("browsingContext.nope", nil)
	if err == nil || !strings.Contains(err.Error(), "unknown command") || !strings.Contains(err.Error(), "perbarui browser") {
		t.Fatalf("error harus memuat nama + hint: %v", err)
	}
}

func TestBidiPromptsEvent(t *testing.T) {
	// Server: balas semua call, lalu dorong event userPromptOpened saat
	// melihat command trigger-event.
	conn := dialTestBidi(t, func(c *websocket.Conn) {
		for {
			var msg struct {
				ID     uint64 `json:"id"`
				Method string `json:"method"`
			}
			if err := c.ReadJSON(&msg); err != nil {
				return
			}
			if err := c.WriteJSON(map[string]any{"type": "success", "id": msg.ID, "result": nil}); err != nil {
				return
			}
			if msg.Method == "trigger-event" {
				_ = c.WriteJSON(map[string]any{
					"type":   "event",
					"method": "browsingContext.userPromptOpened",
					"params": map[string]any{"context": "ctx-1", "message": "validation failed"},
				})
			}
		}
	})
	d := &bidiDriver{conn: conn, pending: map[uint64]chan bidiResp{}, prompts: map[string]func(string){}, done: make(chan struct{})}
	go d.readPump()

	got := make(chan string, 1)
	d.mu.Lock()
	d.prompts["ctx-1"] = func(msg string) { got <- msg }
	d.mu.Unlock()

	if _, err := d.call("trigger-event", nil); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	select {
	case msg := <-got:
		if msg != "validation failed" {
			t.Fatalf("pesan prompt = %q", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("callback dialog tidak terpanggil")
	}
}

func TestDecodeBidiValue(t *testing.T) {
	// Fixture nested dibangun via json.Marshal supaya kurung dijamin
	// valid — format BiDi: object.value = list pasangan [key, nilai].
	nested := map[string]any{"type": "object", "value": []any{
		[]any{"nodes", map[string]any{"type": "array", "value": []any{
			map[string]any{"type": "object", "value": []any{
				[]any{"ref", map[string]any{"type": "string", "value": "e1"}},
				[]any{"r", map[string]any{"type": "string", "value": "button"}},
			}},
		}}},
		[]any{"text", map[string]any{"type": "array", "value": []any{}}},
	}}
	nestedRaw, err := json.Marshal(nested)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   string
		want string // JSON polos yang diharapkan
	}{
		{"string", `{"type":"string","value":"ok"}`, `"ok"`},
		{"number", `{"type":"number","value":42}`, `42`},
		{"boolean", `{"type":"boolean","value":true}`, `true`},
		{"null", `{"type":"null"}`, `null`},
		{"undefined", `{"type":"undefined"}`, `null`},
		{"array", `{"type":"array","value":[{"type":"string","value":"a"},{"type":"number","value":1}]}`, `["a",1]`},
		{"object", `{"type":"object","value":[["x",{"type":"number","value":1}],["y",{"type":"string","value":"z"}]]}`, `{"x":1,"y":"z"}`},
		{"nested", string(nestedRaw), `{"nodes":[{"r":"button","ref":"e1"}],"text":[]}`},
		{"unknown-type-null", `{"type":"node","sharedId":"x"}`, `null`},
		{"plain-map-passthrough", `{"url":"https://x.test/","title":"Hi"}`, `{"title":"Hi","url":"https://x.test/"}`},
	}
	for _, c := range cases {
		raw, err := decodeBidiValue(json.RawMessage(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		// Bandingkan sebagai JSON nilai, bukan string byte-per-byte.
		var got, want any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("%s: hasil tidak valid: %v", c.name, err)
		}
		if err := json.Unmarshal([]byte(c.want), &want); err != nil {
			t.Fatal(err)
		}
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		if string(gb) != string(wb) {
			t.Errorf("%s: got %s, want %s", c.name, gb, wb)
		}
	}
}

func TestBidiTabEvalJS(t *testing.T) {
	d := newTestBidiDriver(t, func(c *websocket.Conn) {
		for {
			var msg struct {
				ID     uint64         `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if err := c.ReadJSON(&msg); err != nil {
				return
			}
			if msg.Method != "script.callFunction" {
				t.Errorf("method tak terduga: %s", msg.Method)
				_ = c.WriteJSON(map[string]any{"type": "success", "id": msg.ID, "result": nil})
				return
			}
			args, _ := msg.Params["arguments"].([]any)
			if len(args) != 1 {
				t.Errorf("arguments = %v", msg.Params["arguments"])
			} else if arg, ok := args[0].(map[string]any); !ok || arg["type"] != "string" || arg["value"] != "e7" {
				t.Errorf("argumen = %v", args[0])
			}
			target, _ := msg.Params["target"].(map[string]any)
			if target == nil || target["context"] != "ctx-1" {
				t.Errorf("target = %v", msg.Params["target"])
			}
			// callFunction result = ScriptCommandResult: wrapper
			// {type:"success"} + nilai ter-serialisasi di result.
			_ = c.WriteJSON(map[string]any{
				"type": "success", "id": msg.ID,
				"result": map[string]any{
					"type":   "success",
					"result": map[string]any{"type": "boolean", "value": true},
				},
			})
		}
	})
	tab := &bidiTab{d: d, ctxID: "ctx-1"}
	raw, err := tab.EvalJS(context.Background(), `() => true`, "e7")
	if err != nil {
		t.Fatalf("EvalJS: %v", err)
	}
	var b bool
	if err := decodeJSON(raw, &b); err != nil || !b {
		t.Fatalf("hasil = %s, %v", raw, err)
	}
}
