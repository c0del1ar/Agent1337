package registry

// Kontrak traffic capture proxy (P0 core-gaps): proxy_listen/stop/flows/
// replay. Seperti browser/scope_save: tool tidak mengenal store maupun
// internal/proxy — gateway menyuntikkan closure terikat proyek percakapan
// lewat Input.Extra.

// ProxyRewrite satu aturan rewrite URL (substring literal → replace).
type ProxyRewrite struct {
	Match   string `json:"match"`
	Replace string `json:"replace"`
}

// ProxyStartResult info proxy yang berjalan.
type ProxyStartResult struct {
	Addr   string `json:"addr"`
	CACert string `json:"caCert,omitempty"`
	// Reused true bila proxy proyek sudah berjalan dan dipakai ulang.
	Reused bool `json:"reused,omitempty"`
}

// ProxyStartFunc di-inject ke Extra["proxy_start"]: menjalankan listener
// proxy HTTP(S) MITM untuk proyek percakapan.
type ProxyStartFunc func(addr string, rewrites []ProxyRewrite) (ProxyStartResult, error)

// ProxyStopFunc di-inject ke Extra["proxy_stop"]: menghentikan proxy
// proyek; stopped=false bila tidak ada yang berjalan.
type ProxyStopFunc func() (stopped bool, addr string, err error)

// TrafficFilter filter daftar flow.
type TrafficFilter struct {
	Host   string
	Method string
	Search string
	Limit  int
}

// TrafficSummary ringkasan satu flow terekam untuk echo model.
type TrafficSummary struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	Method     string `json:"method"`
	URL        string `json:"url"`
	Host       string `json:"host"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"durationMs,omitempty"`
	StartedAt  int64  `json:"startedAt"`
}

// TrafficDetail satu flow lengkap dengan header+body (ter-bound).
type TrafficDetail struct {
	TrafficSummary
	ReqHeaders     string `json:"reqHeaders,omitempty"`
	ReqBody        string `json:"reqBody,omitempty"`
	ReqBodySHA256  string `json:"reqBodySha256,omitempty"`
	RespHeaders    string `json:"respHeaders,omitempty"`
	RespBody       string `json:"respBody,omitempty"`
	RespBodySHA256 string `json:"respBodySha256,omitempty"`
}

// ProxyFlowsFunc di-inject ke Extra["proxy_flows"]: daftar flow proyek.
type ProxyFlowsFunc func(f TrafficFilter) ([]TrafficSummary, error)

// TrafficGetFunc di-inject ke Extra["traffic_get"]: satu flow lengkap.
type TrafficGetFunc func(id string) (TrafficDetail, error)

// ReplayTarget bahan replay: flow_id (dari arsip) ATAU method+url+body.
type ReplayTarget struct {
	FlowID  string `json:"flowId,omitempty"`
	Method  string `json:"method,omitempty"`
	URL     string `json:"url,omitempty"`
	Headers string `json:"headers,omitempty"` // JSON object string → [][]
	Body    string `json:"body,omitempty"`
}

// ProxyReplayResult hasil replay.
type ProxyReplayResult struct {
	FlowID  string `json:"flowId,omitempty"`
	Status  int    `json:"status"`
	Headers string `json:"headers,omitempty"`
	Body    string `json:"body,omitempty"`
	Err     string `json:"err,omitempty"`
}

// ProxyReplayFunc di-inject ke Extra["proxy_replay"]: kirim ulang request
// (scope-check target, audit proxy.replay).
type ProxyReplayFunc func(t ReplayTarget) (ProxyReplayResult, error)
