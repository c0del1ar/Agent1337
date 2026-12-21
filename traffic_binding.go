package main

// Read-only traffic and evidence contracts (Phase 0). Traffic capture,
// replay, scope checks, and gateway enforcement are unchanged; these
// bindings only project already-captured project traffic for the UI and
// resolve evidence references without returning file contents or raw
// bodies in list/summary responses.

import (
	"fmt"
	"strings"

	"agent1337/internal/store"
)

// TrafficSummary is a metadata-only flow row for list views (no headers
// or body content).
type TrafficSummary struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId,omitempty"`
	Source         string `json:"source"`
	Method         string `json:"method"`
	URL            string `json:"url"`
	Host           string `json:"host"`
	Scheme         string `json:"scheme,omitempty"`
	RespStatus     int64  `json:"respStatus,omitempty"`
	DurationMS     int64  `json:"durationMs,omitempty"`
	StartedAt      int64  `json:"startedAt"`
	HasReqBody     bool   `json:"hasReqBody"`
	HasRespBody    bool   `json:"hasRespBody"`
	ReqBodySHA256  string `json:"reqBodySha256,omitempty"`
	RespBodySHA256 string `json:"respBodySha256,omitempty"`
}

func summarizeTraffic(f store.TrafficFlow) TrafficSummary {
	return TrafficSummary{
		ID: f.ID, ConversationID: f.ConversationID, Source: f.Source,
		Method: f.Method, URL: f.URL, Host: f.Host, Scheme: f.Scheme,
		RespStatus: f.RespStatus, DurationMS: f.DurationMS, StartedAt: f.StartedAt,
		HasReqBody: f.ReqBody != "", HasRespBody: f.RespBody != "",
		ReqBodySHA256: f.ReqBodySHA256, RespBodySHA256: f.RespBodySHA256,
	}
}

// TrafficList returns metadata-only flows for a registered project.
func (a *App) TrafficList(projectID string, filter store.TrafficFilter) ([]TrafficSummary, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	if filter.Limit <= 0 {
		filter.Limit = 100
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	flows, err := a.db.ListTrafficFlows(a.ctx, projectID, filter)
	if err != nil {
		return nil, err
	}
	out := make([]TrafficSummary, 0, len(flows))
	for _, f := range flows {
		out = append(out, summarizeTraffic(f))
	}
	return out, nil
}

// TrafficGet returns one complete captured flow scoped to the project.
func (a *App) TrafficGet(projectID, flowID string) (store.TrafficFlow, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return store.TrafficFlow{}, err
	}
	if strings.TrimSpace(flowID) == "" {
		return store.TrafficFlow{}, fmt.Errorf("traffic flow id is required")
	}
	return a.db.GetTrafficFlow(a.ctx, projectID, flowID)
}

// EvidenceRef is one resolved evidence reference (task:<id>,
// att:<id>, traffic:<id>). Summary is metadata only: no file contents,
// headers, or bodies.
type EvidenceRef struct {
	Ref     string `json:"ref"`
	Kind    string `json:"kind"` // task | attachment | traffic | unknown
	ID      string `json:"id"`
	Found   bool   `json:"found"`
	Summary string `json:"summary,omitempty"`
}

const maxEvidenceRefs = 200

// EvidenceResolve resolves evidence references within one registered
// project. References pointing at another project or missing rows are
// reported Found=false rather than leaking cross-project data.
//
// Resolution before Phase 2: attachment membership uses the exact
// project-scoped store lookup (conversations.workspace_id JOIN messages
// JSON array, backed by idx_conversations_workspace), never a fixed page
// of conversations. Batch size stays bounded by maxEvidenceRefs; bulk
// evidence views should page unresolved references, not conversations.
func (a *App) EvidenceResolve(projectID string, refs []string) ([]EvidenceRef, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	if len(refs) > maxEvidenceRefs {
		return nil, fmt.Errorf("too many evidence references (max %d)", maxEvidenceRefs)
	}
	out := make([]EvidenceRef, 0, len(refs))
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		item := EvidenceRef{Ref: ref}
		kind, id, ok := splitEvidenceRef(ref)
		item.Kind, item.ID = kind, id
		if !ok {
			out = append(out, item)
			continue
		}
		switch kind {
		case "task":
			task, err := a.db.GetTask(a.ctx, id)
			if err == nil && task.ConversationID != nil && *task.ConversationID != "" {
				conv, cerr := a.db.GetConversation(a.ctx, *task.ConversationID)
				if cerr == nil && conv.WorkspaceID == projectID {
					item.Found = true
					item.Summary = fmt.Sprintf("%s · %s", task.Tool, task.Status)
				}
			}
		case "attachment":
			belongs, err := a.db.AttachmentBelongsToProject(a.ctx, projectID, id)
			if err == nil && belongs {
				att, err := a.db.GetAttachment(a.ctx, id)
				if err == nil {
					item.Found = true
					item.Summary = fmt.Sprintf("%s · %d bytes", att.Filename, att.SizeBytes)
				}
			}
		case "traffic":
			flow, err := a.db.GetTrafficFlow(a.ctx, projectID, id)
			if err == nil {
				item.Found = true
				item.Summary = fmt.Sprintf("%s %s · %d", flow.Method, flow.Host, flow.RespStatus)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func splitEvidenceRef(ref string) (kind, id string, ok bool) {
	i := strings.IndexByte(ref, ':')
	if i <= 0 || i == len(ref)-1 {
		return "unknown", "", false
	}
	kind = strings.ToLower(strings.TrimSpace(ref[:i]))
	id = strings.TrimSpace(ref[i+1:])
	if id == "" {
		return "unknown", "", false
	}
	switch kind {
	case "task", "attachment", "traffic":
		return kind, id, true
	}
	// "att" is the shorthand used in evidence arrays; normalise it to
	// the public attachment kind while keeping the original Ref.
	if kind == "att" {
		return "attachment", id, true
	}
	return "unknown", id, false
}
