package main

// Phase 3 Operations bindings: project-scoped and global Run inventory,
// Run details (metadata, timeline, linked agents/tasks/gates), and global
// Agents inventory. All authorization and execution remain in the existing
// gateway/taskmgr/agent runtime; these bindings only project persisted data.
// No tool params, traffic bodies, or evidence content are included.

import (
	"fmt"
	"strings"

	"agent1337/internal/store"
)

// RunFilter filters Operations Runs inventory.
type RunFilter struct {
	ProjectID string `json:"projectId,omitempty"`
	Status    string `json:"status,omitempty"`
	Trigger   string `json:"trigger,omitempty"`
	Query     string `json:"query,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// RunSummary is a bounded Run inventory row with display names and counts.
type RunSummary struct {
	store.Run
	ProjectName       string `json:"projectName,omitempty"`
	ConversationTitle string `json:"conversationTitle,omitempty"`
	TaskCount         int    `json:"taskCount"`
	ActiveTaskCount   int    `json:"activeTaskCount"`
	AgentCount        int    `json:"agentCount"`
	ActiveAgentCount  int    `json:"activeAgentCount"`
}

// RunTaskSummary is metadata-only task information inside Run details.
// Opening the task drawer (TaskGet) remains the explicit reveal path for
// full task parameters and evidence.
type RunTaskSummary struct {
	ID             string `json:"id"`
	Tool           string `json:"tool"`
	ToolVersion    string `json:"toolVersion"`
	Status         string `json:"status"`
	FailReason     string `json:"failReason,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
	RunID          string `json:"runId,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	StartedAt      int64  `json:"startedAt,omitempty"`
	FinishedAt     int64  `json:"finishedAt,omitempty"`
	GateLevel      string `json:"gateLevel,omitempty"`
	GateReason     string `json:"gateReason,omitempty"`
	GateSubject    string `json:"gateSubject,omitempty"`
	GateDecision   string `json:"gateDecision,omitempty"`
}

// RunGateSummary describes one confirmation gate associated with a Run.
type RunGateSummary struct {
	TaskID   string `json:"taskId"`
	Tool     string `json:"tool"`
	Level    string `json:"level"`
	Reason   string `json:"reason,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Decision string `json:"decision,omitempty"`
	Status   string `json:"status"`
}

// RunDetailView is the complete observability view of one Run.
type RunDetailView struct {
	Run               store.Run        `json:"run"`
	ProjectName       string           `json:"projectName,omitempty"`
	ConversationTitle string           `json:"conversationTitle,omitempty"`
	Events            []store.RunEvent `json:"events"`
	Tasks             []RunTaskSummary `json:"tasks"`
	Agents            []store.Agent    `json:"agents"`
	Gates             []RunGateSummary `json:"gates"`
	Parent            *store.Run       `json:"parent,omitempty"`
	Children          []store.Run      `json:"children"`
	TaskCount         int              `json:"taskCount"`
	ActiveTaskCount   int              `json:"activeTaskCount"`
	AgentCount        int              `json:"agentCount"`
	ActiveAgentCount  int              `json:"activeAgentCount"`
}

// RunList lists recent runs, optionally scoped to a registered project.
func (a *App) RunList(projectID string, limit int) ([]store.Run, error) {
	if projectID != "" {
		if _, err := a.workspaceEntry(projectID); err != nil {
			return nil, err
		}
	}
	return a.db.ListRuns(a.ctx, projectID, limit)
}

// RunGet returns one run by id.
func (a *App) RunGet(id string) (store.Run, error) {
	if id == "" {
		return store.Run{}, fmt.Errorf("run id is required")
	}
	return a.db.GetRun(a.ctx, id)
}

// RunSearch lists Runs with optional project/status/trigger filters and
// metadata-only search. A project-scoped query validates the registered
// project before touching runs.
func (a *App) RunSearch(filter RunFilter) ([]RunSummary, error) {
	if filter.ProjectID != "" {
		if _, err := a.workspaceEntry(filter.ProjectID); err != nil {
			return nil, err
		}
	}
	if filter.Limit <= 0 {
		filter.Limit = 100
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	runs, err := a.db.ListRunsFiltered(a.ctx, store.RunFilter{
		ProjectID: filter.ProjectID,
		Status:    strings.TrimSpace(filter.Status),
		Trigger:   strings.TrimSpace(filter.Trigger),
		Query:     strings.TrimSpace(filter.Query),
		Limit:     filter.Limit,
	})
	if err != nil {
		return nil, err
	}
	projectNames := map[string]string{}
	if list, err := a.loadWorkspaces(); err == nil {
		for _, p := range list {
			projectNames[p.ID] = p.Name
		}
	}
	out := make([]RunSummary, 0, len(runs))
	for _, r := range runs {
		s := RunSummary{Run: r, ProjectName: projectNames[r.ProjectID]}
		if r.ConversationID != "" {
			if conv, err := a.db.GetConversation(a.ctx, r.ConversationID); err == nil {
				s.ConversationTitle = conv.Title
			}
		}
		s.TaskCount, s.ActiveTaskCount, s.AgentCount, s.ActiveAgentCount, _ = a.db.CountRunRelations(a.ctx, r.ID)
		out = append(out, s)
	}
	return out, nil
}

// RunDetail returns one Run with its persisted timeline, task/agent/gate
// associations and parent/continuation links. When projectID is non-empty
// the Run must belong to that registered project.
func (a *App) RunDetail(projectID, id string) (RunDetailView, error) {
	if strings.TrimSpace(id) == "" {
		return RunDetailView{}, fmt.Errorf("run id is required")
	}
	if projectID != "" {
		if _, err := a.workspaceEntry(projectID); err != nil {
			return RunDetailView{}, err
		}
	}
	run, err := a.db.GetRun(a.ctx, id)
	if err != nil {
		return RunDetailView{}, err
	}
	if projectID != "" && run.ProjectID != projectID {
		return RunDetailView{}, fmt.Errorf("run %q not found in project %q", id, projectID)
	}
	view := RunDetailView{Run: run, Events: []store.RunEvent{}, Tasks: []RunTaskSummary{}, Agents: []store.Agent{}, Gates: []RunGateSummary{}, Children: []store.Run{}}
	if run.ProjectID != "" {
		if list, err := a.loadWorkspaces(); err == nil {
			for _, p := range list {
				if p.ID == run.ProjectID {
					view.ProjectName = p.Name
					break
				}
			}
		}
	}
	if run.ConversationID != "" {
		if conv, err := a.db.GetConversation(a.ctx, run.ConversationID); err == nil {
			view.ConversationTitle = conv.Title
		}
	}
	if events, err := a.db.ListRunEvents(a.ctx, run.ID, 1000); err == nil {
		view.Events = events
	}
	tasks, err := a.db.ListTasksByRun(a.ctx, run.ID, 500)
	if err != nil {
		return RunDetailView{}, err
	}
	for _, t := range tasks {
		sum := RunTaskSummary{
			ID: t.ID, Tool: t.Tool, ToolVersion: t.ToolVersion, Status: t.Status,
			ConversationID: derefString(t.ConversationID), RunID: t.RunID,
			CreatedAt: t.CreatedAt, GateLevel: t.GateLevel, GateReason: t.GateReason,
			GateSubject: t.GateSubject, GateDecision: t.GateDecision,
		}
		if t.FailReason != nil {
			sum.FailReason = *t.FailReason
		}
		if t.StartedAt != nil {
			sum.StartedAt = *t.StartedAt
		}
		if t.FinishedAt != nil {
			sum.FinishedAt = *t.FinishedAt
		}
		view.Tasks = append(view.Tasks, sum)
		if t.GateLevel != "" || t.GateDecision != "" || t.Status == "pending_confirmation" {
			view.Gates = append(view.Gates, RunGateSummary{
				TaskID: t.ID, Tool: t.Tool, Level: t.GateLevel, Reason: t.GateReason,
				Subject: t.GateSubject, Decision: t.GateDecision, Status: t.Status,
			})
		}
	}
	if agents, err := a.db.ListAgentsByRun(a.ctx, run.ID); err == nil {
		if agents != nil {
			view.Agents = agents
		}
	}
	view.TaskCount, view.ActiveTaskCount, view.AgentCount, view.ActiveAgentCount, _ = a.db.CountRunRelations(a.ctx, run.ID)
	if run.ParentRunID != "" {
		if parent, err := a.db.GetRun(a.ctx, run.ParentRunID); err == nil {
			view.Parent = &parent
		}
	}
	if children, err := a.db.ListRunsByParent(a.ctx, run.ID, 100); err == nil {
		view.Children = children
	}
	return view, nil
}

// AgentListRecent returns recent persisted agents for the Operations
// Agents destination (global across conversations, bounded).
func (a *App) AgentListRecent(limit int) ([]store.Agent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	return a.db.ListAgentsRecent(a.ctx, limit)
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
