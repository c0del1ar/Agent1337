package store

// DAO rekaman lalu lintas HTTP(S) hasil proxy capture (migrasi 0012).

import (
	"context"
	"fmt"
	"strings"

	"github.com/oklog/ulid/v2"
)

// TrafficFlow satu request/response yang terekam proxy atau replay.
// Header disimpan sebagai JSON object string (pola findings.evidence);
// body terpotong oleh batas capture proxy, sha256 selalu atas body penuh.
type TrafficFlow struct {
	ID             string `json:"id"`
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId,omitempty"`
	Source         string `json:"source"`
	Method         string `json:"method"`
	URL            string `json:"url"`
	Host           string `json:"host"`
	Scheme         string `json:"scheme,omitempty"`
	ReqHeaders     string `json:"reqHeaders,omitempty"`
	ReqBody        string `json:"reqBody,omitempty"`
	ReqBodySHA256  string `json:"reqBodySha256,omitempty"`
	RespStatus     int64  `json:"respStatus,omitempty"`
	RespHeaders    string `json:"respHeaders,omitempty"`
	RespBody       string `json:"respBody,omitempty"`
	RespBodySHA256 string `json:"respBodySha256,omitempty"`
	DurationMS     int64  `json:"durationMs,omitempty"`
	StartedAt      int64  `json:"startedAt"`
}

const trafficColumns = `id, project_id, conversation_id, source, method, url,
	host, scheme, req_headers, req_body, req_body_sha256, resp_status,
	resp_headers, resp_body, resp_body_sha256, duration_ms, started_at`

func scanTrafficFlow(scan func(...any) error) (TrafficFlow, error) {
	var f TrafficFlow
	var convID, scheme, reqHdr, reqBody, reqHash, respHdr, respBody, respHash *string
	var status, dur *int64
	if err := scan(&f.ID, &f.ProjectID, &convID, &f.Source, &f.Method, &f.URL,
		&f.Host, &scheme, &reqHdr, &reqBody, &reqHash, &status,
		&respHdr, &respBody, &respHash, &dur, &f.StartedAt); err != nil {
		return TrafficFlow{}, err
	}
	f.ConversationID, f.Scheme = derefStr(convID), derefStr(scheme)
	f.ReqHeaders, f.ReqBody, f.ReqBodySHA256 = derefStr(reqHdr), derefStr(reqBody), derefStr(reqHash)
	f.RespHeaders, f.RespBody, f.RespBodySHA256 = derefStr(respHdr), derefStr(respBody), derefStr(respHash)
	if status != nil {
		f.RespStatus = *status
	}
	if dur != nil {
		f.DurationMS = *dur
	}
	return f, nil
}

// InsertTrafficFlow menyimpan satu flow (id diisi bila kosong).
func (d *DB) InsertTrafficFlow(ctx context.Context, f TrafficFlow) (TrafficFlow, error) {
	if f.ID == "" {
		f.ID = "tf_" + ulid.Make().String()
	}
	if f.Source == "" {
		f.Source = "proxy"
	}
	if f.StartedAt == 0 {
		f.StartedAt = nowUnix()
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO traffic_flows (id, project_id, conversation_id, source, method,
			url, host, scheme, req_headers, req_body, req_body_sha256,
			resp_status, resp_headers, resp_body, resp_body_sha256, duration_ms, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.ProjectID, nullStr(f.ConversationID), f.Source, f.Method,
		f.URL, f.Host, nullStr(f.Scheme), nullStr(f.ReqHeaders), nullStr(f.ReqBody),
		nullStr(f.ReqBodySHA256), nullInt(f.RespStatus), nullStr(f.RespHeaders),
		nullStr(f.RespBody), nullStr(f.RespBodySHA256), nullInt(f.DurationMS), f.StartedAt)
	if err != nil {
		return TrafficFlow{}, fmt.Errorf("store: insert traffic flow: %w", err)
	}
	return f, nil
}

// GetTrafficFlow by id, terikat proyek.
func (d *DB) GetTrafficFlow(ctx context.Context, projectID, id string) (TrafficFlow, error) {
	row := d.QueryRowContext(ctx,
		`SELECT `+trafficColumns+` FROM traffic_flows WHERE id = ? AND project_id = ?`, id, projectID)
	f, err := scanTrafficFlow(row.Scan)
	if err != nil {
		return TrafficFlow{}, fmt.Errorf("store: get traffic flow: %w", err)
	}
	return f, nil
}

// TrafficFilter menyaring daftar flow (kosong = semua).
type TrafficFilter struct {
	Host   string `json:"host,omitempty"`
	Method string `json:"method,omitempty"`
	Search string `json:"search,omitempty"` // substring URL
	Limit  int    `json:"limit,omitempty"`
}

// ListTrafficFlows daftar flow proyek, terbaru dulu.
func (d *DB) ListTrafficFlows(ctx context.Context, projectID string, filter TrafficFilter) ([]TrafficFlow, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	var where []string
	var args []any
	where = append(where, "project_id = ?")
	args = append(args, projectID)
	if h := strings.TrimSpace(filter.Host); h != "" {
		where = append(where, "host = ?")
		args = append(args, h)
	}
	if m := strings.TrimSpace(filter.Method); m != "" {
		where = append(where, "method = ?")
		args = append(args, strings.ToUpper(m))
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		where = append(where, "url LIKE ?")
		args = append(args, "%"+s+"%")
	}
	args = append(args, limit)
	rows, err := d.QueryContext(ctx,
		`SELECT `+trafficColumns+` FROM traffic_flows WHERE `+strings.Join(where, " AND ")+
			` ORDER BY started_at DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list traffic flows: %w", err)
	}
	defer rows.Close()
	out := make([]TrafficFlow, 0, 16)
	for rows.Next() {
		f, err := scanTrafficFlow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// LinkFindingTraffic menautkan temuan ke flow (idempoten).
func (d *DB) LinkFindingTraffic(ctx context.Context, projectID, findingID, flowID string) error {
	_, err := d.ExecContext(ctx, `
		INSERT OR IGNORE INTO finding_traffic (finding_id, flow_id, project_id)
		VALUES (?, ?, ?)`, findingID, flowID, projectID)
	if err != nil {
		return fmt.Errorf("store: link finding traffic: %w", err)
	}
	return nil
}

// FindingTrafficFlows daftar flow yang ditautkan ke temuan (terlama dulu —
// urutan bukti mengikuti kronologi).
func (d *DB) FindingTrafficFlows(ctx context.Context, projectID, findingID string) ([]TrafficFlow, error) {
	rows, err := d.QueryContext(ctx, `
		SELECT t.id, t.project_id, t.conversation_id, t.source, t.method, t.url,
			t.host, t.scheme, t.req_headers, t.req_body, t.req_body_sha256,
			t.resp_status, t.resp_headers, t.resp_body, t.resp_body_sha256,
			t.duration_ms, t.started_at
		FROM finding_traffic ft
		JOIN traffic_flows t ON t.id = ft.flow_id
		WHERE ft.finding_id = ? AND ft.project_id = ?
		ORDER BY t.started_at ASC, t.id ASC`, findingID, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: finding traffic flows: %w", err)
	}
	defer rows.Close()
	var out []TrafficFlow
	for rows.Next() {
		f, err := scanTrafficFlow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// TrafficFlowsByID ambil banyak flow sekaligus (untuk evidence refs
// traffic:<id> saat render temuan).
func (d *DB) TrafficFlowsByID(ctx context.Context, projectID string, ids []string) ([]TrafficFlow, error) {
	out := make([]TrafficFlow, 0, len(ids))
	for _, id := range ids {
		f, err := d.GetTrafficFlow(ctx, projectID, id)
		if err != nil {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}
