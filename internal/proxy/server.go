// server.go: server proxy HTTP(S) MITM lokal. Satu listener loopback;
// CONNECT diteruskan lewat TLS leaf dari CA proyek, request/response
// direkam lewat Recorder (gateway → store.traffic_flows).
package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Flow satu request/response yang terekam.
type Flow struct {
	Method        string
	URL           string
	Host          string
	Scheme        string
	ReqHeaders    map[string][]string
	ReqBody       []byte
	RespStatus    int
	RespHeaders   map[string][]string
	RespBody      []byte
	DurationMS    int64
	StartedAt     int64
	TruncatedReq  bool
	TruncatedResp bool
}

// Recorder dipanggil proxy untuk setiap request yang selesai
// (termasuk yang gagal — status 502 dengan note di header sintetis).
type Recorder interface {
	RecordFlow(ctx context.Context, f Flow) error
}

// RewriteRule menulis ulang URL request (substring literal → replace).
type RewriteRule struct {
	Match   string `json:"match"`
	Replace string `json:"replace"`
}

// Options konfigurasi server proxy.
type Options struct {
	Addr      string // default 127.0.0.1:0 (port acak)
	ProjectID string
	ConvID    string
	CA        *CA
	Recorder  Recorder
	// Allow memeriksa scope sebelum forwarding. Nil = semua diizinkan.
	// Error = tolak (403), tidak ada request yang dikirim ke target.
	Allow func(method, targetURL string) error
	// Rewrites diterapkan berurutan pada URL request sebelum Allow/dial.
	Rewrites []RewriteRule
	// MaxBodyBytes batas body tersimpan (default 1 MiB); hash selalu
	// dihitung atas byte yang terbaca.
	MaxBodyBytes int64
	// Logger opsional.
	Logf func(format string, args ...any)
}

// Server proxy yang sedang berjalan.
type Server struct {
	opts Options
	ln   net.Listener
	tr   *http.Transport
	wg   sync.WaitGroup
	mu   sync.Mutex
	done bool
	// conns koneksi klien aktif — ditutup saat Stop supaya goroutine
	// reader yang blocking di Read tidak menahan Stop sampai deadline.
	conns map[net.Conn]struct{}
}

const defaultMaxBody = 1 << 20

// Start membuka listener dan mulai melayani di goroutine.
func Start(o Options) (*Server, error) {
	if o.Addr == "" {
		o.Addr = "127.0.0.1:0"
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = defaultMaxBody
	}
	if o.CA == nil {
		return nil, errors.New("proxy: CA wajib")
	}
	ln, err := net.Listen("tcp", o.Addr)
	if err != nil {
		return nil, fmt.Errorf("proxy: listen %s: %w", o.Addr, err)
	}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		// Verifikasi cert upstream dimatikan SENGAJA: proxy ini dipakai
		// untuk lab/target pentest yang sering bersertifikat self-signed;
		// klien tetap memverifikasi leaf dari CA proyek.
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
		MaxIdleConns:        100,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 15 * time.Second,
		DisableCompression:  true,
	}
	s := &Server{opts: o, ln: ln, tr: tr, conns: map[net.Conn]struct{}{}}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// Addr alamat listener (host:port).
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Stop menutup listener dan koneksi.
func (s *Server) Stop() error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	s.done = true
	s.mu.Unlock()
	err := s.ln.Close()
	s.mu.Lock()
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	s.tr.CloseIdleConnections()
	s.wg.Wait()
	return err
}

func (s *Server) logf(format string, args ...any) {
	if s.opts.Logf != nil {
		s.opts.Logf(format, args...)
	}
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.done {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			s.serveConn(conn, "")
		}()
	}
}

// serveConn melayani satu koneksi. hostHint terisi setelah CONNECT
// (tunnel TLS); kosong berarti koneksi plain proxy.
func (s *Server) serveConn(conn net.Conn, hostHint string) {
	br := bufio.NewReader(conn)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Time{})
		if req.Method == http.MethodConnect {
			s.connectTunnel(conn, br, req)
			return
		}
		if hostHint != "" && req.URL.Host == "" {
			req.URL.Host = hostHint
			req.URL.Scheme = "https"
		}
		s.handleHTTP(conn, req)
		if req.Close || br.Buffered() == 0 && req.Header.Get("Proxy-Connection") == "close" {
			return
		}
	}
}

// connectTunnel menjawab CONNECT dengan 200 lalu melayani request di
// dalam TLS yang di-intercept memakai leaf cert dari CA proyek.
func (s *Server) connectTunnel(conn net.Conn, br *bufio.Reader, req *http.Request) {
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	if !hasPort(host) {
		host += ":443"
	}
	allowTarget := "https://" + host
	if s.opts.Allow != nil {
		if err := s.opts.Allow(http.MethodConnect, allowTarget); err != nil {
			_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
	}
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	tlsCfg, err := s.opts.CA.TLSConfigFor(host)
	if err != nil {
		s.logf("proxy: leaf cert %s: %v", host, err)
		return
	}
	// Bungkus koneksi client dengan TLS server; data sisa di bufio (bila
	// ada) disambung lewat wrapper.
	tlsConn := tls.Server(prefixedConn{Conn: conn, r: br}, tlsCfg)
	if err := tlsConn.Handshake(); err != nil {
		s.logf("proxy: tls handshake %s: %v", host, err)
		return
	}
	s.serveTunneled(tlsConn, host)
}

func (s *Server) serveTunneled(tlsConn *tls.Conn, host string) {
	br := bufio.NewReader(tlsConn)
	for {
		_ = tlsConn.SetReadDeadline(time.Now().Add(2 * time.Minute))
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_ = tlsConn.SetReadDeadline(time.Time{})
		if req.Method == http.MethodConnect {
			return
		}
		req.URL.Scheme = "https"
		if req.URL.Host == "" {
			req.URL.Host = host
		}
		req.Host = req.URL.Host
		s.handleHTTP(tlsConn, req)
		if req.Close {
			return
		}
	}
}

func hasPort(h string) bool {
	_, _, err := net.SplitHostPort(h)
	return err == nil
}

// handleHTTP mem-forward satu request, merekam flow-nya.
func (s *Server) handleHTTP(client net.Conn, req *http.Request) {
	started := time.Now()
	if req.URL.Scheme == "" {
		req.URL.Scheme = "http"
	}
	if req.URL.Host == "" {
		req.URL.Host = req.Host
	}
	targetURL := req.URL.String()
	for _, r := range s.opts.Rewrites {
		if r.Match != "" {
			targetURL = strings.ReplaceAll(targetURL, r.Match, r.Replace)
		}
	}
	flow := Flow{
		Method:     req.Method,
		URL:        targetURL,
		Host:       req.URL.Hostname(),
		Scheme:     req.URL.Scheme,
		ReqHeaders: cloneHeaders(req.Header),
		StartedAt:  started.Unix(),
	}
	// Body dibaca ter-bound.
	reqBody, truncReq, err := readBounded(req.Body, s.opts.MaxBodyBytes)
	if req.Body != nil {
		_ = req.Body.Close()
	}
	if err != nil {
		s.respondError(client, req, http.StatusBadRequest, "proxy: read request body: "+err.Error(), flow)
		return
	}
	flow.ReqBody, flow.TruncatedReq = reqBody, truncReq

	if s.opts.Allow != nil {
		if err := s.opts.Allow(req.Method, targetURL); err != nil {
			s.respondError(client, req, http.StatusForbidden, "proxy: scope: "+err.Error(), flow)
			return
		}
	}

	parsed, err := url.Parse(targetURL)
	if err != nil {
		s.respondError(client, req, http.StatusBadRequest, "proxy: bad url: "+err.Error(), flow)
		return
	}
	outReq := req.Clone(context.Background())
	outReq.URL = parsed
	outReq.RequestURI = ""
	outReq.Host = parsed.Host
	outReq.Body = io.NopCloser(bytes.NewReader(reqBody))
	outReq.ContentLength = int64(len(reqBody))
	outReq.Header.Del("Proxy-Connection")
	outReq.Header.Del("Proxy-Authorization")
	outReq.Header.Del("Connection")
	outReq.Header.Del("Keep-Alive")
	outReq.Header.Del("Transfer-Encoding")
	outReq.Header.Del("Accept-Encoding") // jaga body terbaca apa adanya
	resp, err := s.tr.RoundTrip(outReq)
	if err != nil {
		s.respondError(client, req, http.StatusBadGateway, "proxy: upstream: "+err.Error(), flow)
		return
	}
	defer resp.Body.Close()
	respBody, truncResp, err := readBounded(resp.Body, s.opts.MaxBodyBytes)
	if err != nil {
		s.respondError(client, req, http.StatusBadGateway, "proxy: read response: "+err.Error(), flow)
		return
	}
	flow.RespStatus = resp.StatusCode
	flow.RespHeaders = cloneHeaders(resp.Header)
	flow.RespBody, flow.TruncatedResp = respBody, truncResp
	flow.DurationMS = time.Since(started).Milliseconds()

	s.record(flow)
	s.writeResponse(client, resp, respBody, truncResp)
}

func (s *Server) record(f Flow) {
	if s.opts.Recorder == nil {
		return
	}
	if err := s.opts.Recorder.RecordFlow(context.Background(), f); err != nil {
		s.logf("proxy: record flow: %v", err)
	}
}

func (s *Server) respondError(client net.Conn, req *http.Request, status int, msg string, flow Flow) {
	body := []byte(msg + "\n")
	flow.RespStatus = status
	flow.RespHeaders = map[string][]string{"Content-Type": {"text/plain; charset=utf-8"}}
	flow.RespBody = body
	flow.DurationMS = time.Since(time.Unix(flow.StartedAt, 0)).Milliseconds()
	s.record(flow)
	resp := &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		ContentLength: int64(len(body)),
	}
	s.writeResponse(client, resp, body, false)
}

func (s *Server) writeResponse(client net.Conn, resp *http.Response, body []byte, truncated bool) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	for k, vs := range resp.Header {
		if strings.EqualFold(k, "Transfer-Encoding") || strings.EqualFold(k, "Content-Length") ||
			strings.EqualFold(k, "Connection") || strings.EqualFold(k, "Content-Encoding") {
			continue
		}
		for _, v := range vs {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n", len(body))
	if truncated {
		b.WriteString("X-Agent1337-Truncated: resp\r\n")
	}
	b.WriteString("Connection: keep-alive\r\n\r\n")
	b.Write(body)
	_, _ = client.Write(b.Bytes())
}

func cloneHeaders(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, v := range h {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// readBounded membaca maksimal max byte; truncated=true bila ada sisa.
func readBounded(r io.Reader, max int64) ([]byte, bool, error) {
	if r == nil {
		return nil, false, nil
	}
	lr := io.LimitReader(r, max+1)
	b, err := io.ReadAll(lr)
	if err != nil {
		return b, false, err
	}
	if int64(len(b)) > max {
		return b[:max], true, nil
	}
	return b, false, nil
}

// BodyHash sha256 hex dari body.
func BodyHash(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// prefixedConn menggabungkan buffer bufio yang tersisa dengan koneksi.
type prefixedConn struct {
	net.Conn
	r *bufio.Reader
}

func (p prefixedConn) Read(b []byte) (int, error) {
	if p.r != nil && p.r.Buffered() > 0 {
		return p.r.Read(b)
	}
	return p.Conn.Read(b)
}

// HeadersJSON marshal header map ke JSON object (stable untuk DB).
func HeadersJSON(h map[string][]string) string {
	if len(h) == 0 {
		return ""
	}
	b, err := json.Marshal(h)
	if err != nil {
		return ""
	}
	return string(b)
}
