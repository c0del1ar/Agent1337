// replay.go: kirim ulang request dari flow yang terekam, dan ekspor HAR.
package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ReplayRequest parameter replay satu flow.
type ReplayRequest struct {
	Method  string
	URL     string
	Headers map[string][]string
	Body    []byte
	// Timeout default 20 detik.
	Timeout time.Duration
}

// ReplayResult hasil replay.
type ReplayResult struct {
	Status  int
	Headers map[string][]string
	Body    []byte
	Err     string
}

// Replay mengirim ulang request (tanpa proxy — langsung) dan mengembalikan
// response. Tidak merekam flow sendiri; pemanggil (gateway) yang memutuskan.
func Replay(ctx context.Context, r ReplayRequest) ReplayResult {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var body io.Reader
	if len(r.Body) > 0 {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.URL, body)
	if err != nil {
		return ReplayResult{Err: err.Error()}
	}
	for k, vs := range r.Headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	req.Header.Del("Host")
	req.Header.Del("Content-Length")
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:               nil,
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return ReplayResult{Err: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, defaultMaxBody))
	if err != nil {
		return ReplayResult{Status: resp.StatusCode, Headers: cloneHeaders(resp.Header), Err: err.Error()}
	}
	return ReplayResult{
		Status:  resp.StatusCode,
		Headers: cloneHeaders(resp.Header),
		Body:    raw,
	}
}

// HAR types (subset:v1.2 yang cukup untuk viewer/export).
type habHAR struct {
	Log harLog `json:"log"`
}

type harLog struct {
	Version string     `json:"version"`
	Creator harCreator `json:"creator"`
	Entries []harEntry `json:"entries"`
}

type harCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type harEntry struct {
	StartedDateTime string      `json:"startedDateTime"`
	Time            int64       `json:"time"`
	Request         harRequest  `json:"request"`
	Response        harResponse `json:"response"`
}

type harRequest struct {
	Method      string       `json:"method"`
	URL         string       `json:"url"`
	HTTPVersion string       `json:"httpVersion"`
	Headers     []harNameVal `json:"headers"`
	QueryString []harNameVal `json:"queryString"`
	PostData    *harPostData `json:"postData,omitempty"`
}

type harResponse struct {
	Status      int          `json:"status"`
	StatusText  string       `json:"statusText"`
	HTTPVersion string       `json:"httpVersion"`
	Headers     []harNameVal `json:"headers"`
	Content     harContent   `json:"content"`
}

type harNameVal struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harPostData struct {
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

type harContent struct {
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

// HARFlow bahan minimal untuk entri HAR.
type HARFlow struct {
	Method      string
	URL         string
	ReqHeaders  map[string][]string
	ReqBody     string
	RespStatus  int
	RespHeaders map[string][]string
	RespBody    string
	DurationMS  int64
	StartedAt   int64
}

// ExportHAR membuat dokumen HAR 1.2 dari daftar flow.
func ExportHAR(flows []HARFlow) ([]byte, error) {
	entries := make([]harEntry, 0, len(flows))
	for _, f := range flows {
		var reqHeaders []harNameVal
		for k, vs := range f.ReqHeaders {
			for _, v := range vs {
				reqHeaders = append(reqHeaders, harNameVal{k, v})
			}
		}
		var respHeaders []harNameVal
		for k, vs := range f.RespHeaders {
			for _, v := range vs {
				respHeaders = append(respHeaders, harNameVal{k, v})
			}
		}
		e := harEntry{
			StartedDateTime: time.Unix(f.StartedAt, 0).UTC().Format(time.RFC3339),
			Time:            f.DurationMS,
			Request: harRequest{
				Method: f.Method, URL: f.URL, HTTPVersion: "HTTP/1.1",
				Headers: reqHeaders,
			},
			Response: harResponse{
				Status: f.RespStatus, StatusText: http.StatusText(f.RespStatus),
				HTTPVersion: "HTTP/1.1", Headers: respHeaders,
				Content: harContent{Size: int64(len(f.RespBody)), Text: f.RespBody},
			},
		}
		if len(f.ReqBody) > 0 {
			e.Request.PostData = &harPostData{Text: f.ReqBody}
		}
		entries = append(entries, e)
	}
	doc := habHAR{Log: harLog{
		Version: "1.2",
		Creator: harCreator{Name: "Agent1337", Version: "1.0"},
		Entries: entries,
	}}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("proxy: har marshal: %w", err)
	}
	return b, nil
}
