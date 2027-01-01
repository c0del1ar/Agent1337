package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"agent1337/internal/providerapi"
)

// Config client provider.
type Config struct {
	Protocol            string
	BaseURL             string // contoh: https://api.openai.com/v1 (tanpa /chat/completions)
	APIKey              string
	Model               string
	ContextWindowTokens int // optional model limit supplied by the route
	MaxInputTokens      int // optional input-only limit, with no output reserve to subtract
	ImageInput          providerapi.ImageSupport
	Timeout             time.Duration // per request (default 120s)
	// ReasoningEffort low|medium|high — kosong = auto (field tidak
	// dikirim). Hanya model reasoning yang menerimanya; endpoint lain
	// bisa menolak param tak dikenal dan error-nya terlihat jujur di
	// giliran pertama.
	ReasoningEffort string
}

// Client streams responses from the configured provider.
type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 120 * time.Second
	}
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout: cfg.Timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return errRedirectBlocked
			},
		},
	}
}

// DefaultChatContextWindow is the estimated window when model capacity is unknown.
const DefaultChatContextWindow = 131_072

func ChatInputBudget(window int) int {
	if window <= 0 {
		window = DefaultChatContextWindow
	}
	return max(1, window-4096, window/2)
}

// Destination identifies where input is sent. It never contains the API key.
func (c *Client) Destination() string {
	return c.cfg.Protocol + "\x00" + strings.TrimRight(c.cfg.BaseURL, "/")
}

// InputBudget leaves headroom for generation and applies tighter provider limits.
func (c *Client) InputBudget() int {
	budget := min(ChatInputBudget(c.cfg.ContextWindowTokens), ChatInputBudget(0))
	if c.cfg.MaxInputTokens > 0 {
		budget = min(budget, c.cfg.MaxInputTokens)
	}
	return budget
}

func (c *Client) RejectsImageInput() bool {
	return c.cfg.ImageInput == providerapi.ImageUnsupported
}

var errRedirectBlocked = errors.New("llm: provider request redirect blocked")

const maxRetries = 2

// InnerRetryBackoff menentukan jeda antar attempt retry internal. Var,
// bukan const func: test lintas package memendekkannya agar suite tidak
// menunggu backoff detik-nyata (default tetap eksponensial + jitter).
var InnerRetryBackoff = func(attempt int) time.Duration {
	return time.Duration(1<<attempt)*time.Second + time.Duration(rand.Int63n(int64(500*time.Millisecond)))
}

// RetryNotify dipanggil sebelum tiap percobaan ulang. Pemanggil (agent
// loop) memakainya untuk memberi tahu UI bahwa teks in-flight dari
// attempt yang putus harus dibuang: attempt baru menghasilkan ulang
// jawaban dari awal, jadi delta lama yang dibiarkan akan menggandakan
// teks di layar.
type RetryNotify func(attempt int, err error)

// StreamResult adalah pesan assistant final hasil akumulasi stream.
type StreamResult struct {
	Content string
	// Reasoning menampung thinking model (delta reasoning_content/reasoning
	// ala DeepSeek/GLM/OpenRouter) — kosong untuk model non-thinking.
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
}

// StreamChat mengirim chat completion streaming; callback dipanggil untuk
// tiap delta/finish, dan hasil final (content + tool call terakumulasi)
// dikembalikan. Error transport/5xx di-retry eksponensial ×2 dengan jitter
// (PLAN/02 §8); 401/403 tidak di-retry.
func (c *Client) StreamChat(ctx context.Context, req Request, onEvent func(StreamEvent) error) (*StreamResult, error) {
	return c.StreamChatWithRetry(ctx, req, onEvent, nil)
}

// StreamChatWithRetry adalah StreamChat dengan notifikasi retry — dipakai
// jalur yang merender stream ke UI (agent loop) supaya teks in-flight
// bisa di-reset antar attempt.
func (c *Client) StreamChatWithRetry(ctx context.Context, req Request, onEvent func(StreamEvent) error, onRetry RetryNotify) (*StreamResult, error) {
	req.Stream = true
	var lastErr error
	// partial menahan isi dari percobaan terakhir yang sudah streaming
	// sebelum putus, supaya tidak hilang saat retry.
	var partial *StreamResult
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 && onRetry != nil {
			onRetry(attempt, lastErr)
		}
		res, err := c.streamOnce(ctx, req, onEvent)
		if err == nil {
			return res, nil
		}
		if res != nil {
			partial = res
		}
		lastErr = err
		switch failure := err.(type) {
		case *ErrAuth, *ErrRedirect:
			return nil, err
		case *ErrStatus:
			if failure.Status < 500 {
				return nil, err
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt < maxRetries {
			backoff := InnerRetryBackoff(attempt)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}
	}
	// Percobaan terakhir yang partly-streaming: kembalikan isinya. Isi dari
	// retry SEBELUMNYA sengaja dibuang karena provider mengirim ulang dari
	// awal, jadi menjumlahkannya akan menduplikasi teks.
	return partial, fmt.Errorf("llm: gagal setelah retry: %w", lastErr)
}

// StreamChatOnce performs a single request without transport retries.
func (c *Client) StreamChatOnce(ctx context.Context, req Request, onEvent func(StreamEvent) error) (*StreamResult, error) {
	req.Stream = true
	if onEvent == nil {
		onEvent = func(StreamEvent) error { return nil }
	}
	return c.streamOnce(ctx, req, onEvent)
}

func (c *Client) streamOnce(ctx context.Context, req Request, onEvent func(StreamEvent) error) (*StreamResult, error) {
	if req.Model == "" {
		req.Model = c.cfg.Model
	}
	if req.ReasoningEffort == "" && req.Model == c.cfg.Model {
		req.ReasoningEffort = c.cfg.ReasoningEffort
	}
	var body []byte
	var err error
	path := "/chat/completions"
	if c.cfg.Protocol == providerapi.ProtocolAnthropic {
		path = "/messages"
		body, err = marshalAnthropic(req)
	} else {
		body, err = json.Marshal(req)
	}
	if err != nil {
		return nil, fmt.Errorf("llm: marshal request: %w", err)
	}
	url := strings.TrimRight(c.cfg.BaseURL, "/") + path
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if err := providerapi.SetProviderHeaders(httpReq, c.cfg.Protocol, c.cfg.APIKey); err != nil {
		return nil, err
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		if errors.Is(err, errRedirectBlocked) || errors.Is(err, providerapi.ErrRedirectBlocked) {
			return nil, &ErrRedirect{}
		}
		return nil, err // transport — di-retry pemanggil
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, &ErrAuth{Status: resp.StatusCode, Body: providerapi.RedactAndTruncate(string(b), 300, c.cfg.APIKey)}
	case resp.StatusCode >= 400:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		body := providerapi.RedactAndTruncate(string(b), 300, c.cfg.APIKey)
		return nil, &ErrStatus{Status: resp.StatusCode, Body: body, RetryAfter: resp.Header.Get("Retry-After")}
	}

	if c.cfg.Protocol == providerapi.ProtocolAnthropic {
		return readAnthropicSSE(resp.Body, onEvent)
	}
	return readSSE(resp.Body, onEvent, c.cfg.APIKey)
}

// readSSE mem-parse Server-Sent Events dan mengembalikan pesan final.
func readSSE(r io.Reader, onEvent func(StreamEvent) error, secrets ...string) (*StreamResult, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	acc := newAccumulator()

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}

		var chunk struct {
			Choices []struct {
				Delta        streamDelta `json:"delta"`
				FinishReason *string     `json:"finish_reason"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue // chunk rusak provider: lewati, jangan bunuh stream
		}
		if chunk.Error != nil {
			return nil, fmt.Errorf("llm: provider error: %s", providerapi.RedactAndTruncate(chunk.Error.Message, 300, secrets...))
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		acc.addDelta(choice.Delta)
		if r := choice.Delta.reasoningText(); r != "" {
			if err := onEvent(StreamEvent{Type: "reasoning", Content: r}); err != nil {
				return nil, err
			}
		}
		if choice.Delta.Content != "" {
			if err := onEvent(StreamEvent{Type: "delta", Content: choice.Delta.Content}); err != nil {
				return nil, err
			}
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			acc.finish = *choice.FinishReason
			if err := onEvent(StreamEvent{Type: "finish", FinishReason: acc.finish}); err != nil {
				return nil, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		// Kembalikan PARSIAL bersama error-nya.
		// Stream yang putus di tengah tetap berisi teks yang sudah terkirim
		// ke user; membuangnya berarti isi itu hilang dari riwayat. Pemanggil
		// butuh keduanya: teks untuk disimpan, error untuk dilaporkan.
		return &StreamResult{
			Content:      acc.content,
			Reasoning:    acc.reasoning,
			ToolCalls:    acc.orderedToolCalls(),
			FinishReason: acc.finish,
		}, fmt.Errorf("llm: stream read: %w", err)
	}
	return &StreamResult{
		Content:      acc.content,
		Reasoning:    acc.reasoning,
		ToolCalls:    acc.orderedToolCalls(),
		FinishReason: acc.finish,
	}, nil
}

// Ping memverifikasi endpoint + key dengan GET /models (cepat, tanpa
// biaya token). Dipakai tombol Test di Settings.
func (c *Client) Ping(ctx context.Context) (time.Duration, error) {
	url := strings.TrimRight(c.cfg.BaseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if err := providerapi.SetProviderHeaders(req, c.cfg.Protocol, c.cfg.APIKey); err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, errRedirectBlocked) || errors.Is(err, providerapi.ErrRedirectBlocked) {
			return 0, &ErrRedirect{}
		}
		return 0, err
	}
	defer resp.Body.Close()
	latency := time.Since(start)
	switch {
	case resp.StatusCode == 200:
		return latency, nil
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return latency, &ErrAuth{Status: resp.StatusCode}
	default:
		return latency, &ErrStatus{Status: resp.StatusCode}
	}
}
