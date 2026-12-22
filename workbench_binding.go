package main

// Contextual Workbench backend (UX Phase 4).
//
// Every binding here is project-scoped and read-only. Project files are
// resolved strictly below the registered project root with traversal,
// absolute-path, symlink/reparse and internal-marker rejection; previews are
// bounded. Task output and artifacts must prove project ownership through
// their conversation/Run provenance. None of these bindings execute tools,
// invoke the LLM, or inject file/output content into model context.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"agent1337/internal/store"
)

const (
	workbenchMaxEntries        = 500
	workbenchMaxTextBytes      = 256 * 1024
	workbenchMaxImageBytes     = 5 << 20
	workbenchMaxImageDimension = 8192
	workbenchMaxImagePixels    = 16_000_000
	workbenchHexPreviewBytes   = 4096
	workbenchMaxTaskPage       = 200
	workbenchMaxLogTail        = 1000
	workbenchDefaultLogTail    = 300
	workbenchInternalMarker    = ".agent1337-project.json"
	workbenchInternalDir       = ".agent1337"
)

// WorkbenchFileEntry is one safe directory entry with a project-relative path.
type WorkbenchFileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"isDir"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   int64  `json:"modTime"`
}

// WorkbenchFileList is a bounded project directory listing.
type WorkbenchFileList struct {
	ProjectID string               `json:"projectId"`
	Path      string               `json:"path"`
	Entries   []WorkbenchFileEntry `json:"entries"`
	Truncated bool                 `json:"truncated,omitempty"`
}

// WorkbenchFilePreview is a bounded, read-only preview of one project file.
type WorkbenchFilePreview struct {
	ProjectID string   `json:"projectId"`
	Path      string   `json:"path"`
	Name      string   `json:"name"`
	SizeBytes int64    `json:"sizeBytes"`
	ModTime   int64    `json:"modTime"`
	Kind      string   `json:"kind"` // text | image | binary
	Content   string   `json:"content,omitempty"`
	DataURL   string   `json:"dataUrl,omitempty"`
	Hex       []HexRow `json:"hex,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
	Message   string   `json:"message,omitempty"`
}

// WorkbenchTaskSummary is safe task metadata for project output browsing.
type WorkbenchTaskSummary struct {
	ID             string `json:"id"`
	Tool           string `json:"tool"`
	Status         string `json:"status"`
	RunID          string `json:"runId,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	StartedAt      *int64 `json:"startedAt,omitempty"`
	FinishedAt     *int64 `json:"finishedAt,omitempty"`
	FailReason     string `json:"failReason,omitempty"`
}

// WorkbenchTaskContext is one task's origin metadata plus its safe params and
// counters for the Workbench Output view.
type WorkbenchTaskContext struct {
	WorkbenchTaskSummary
	ProjectID string           `json:"projectId"`
	Params    map[string]any   `json:"params,omitempty"`
	Counters  map[string]int64 `json:"counters,omitempty"`
}

// WorkbenchArtifact is a generated artifact with project/Run/Task provenance
// and a project-relative path (never an arbitrary absolute path).
type WorkbenchArtifact struct {
	ID             string `json:"id"`
	TaskID         string `json:"taskId"`
	Name           string `json:"name"`
	Path           string `json:"path,omitempty"`
	Kind           string `json:"kind"`
	SizeBytes      int64  `json:"sizeBytes"`
	Entries        int64  `json:"entries,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	ProjectID      string `json:"projectId"`
	Tool           string `json:"tool,omitempty"`
	TaskStatus     string `json:"taskStatus,omitempty"`
	RunID          string `json:"runId,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
	Readable       bool   `json:"readable"`
	Unavailable    string `json:"unavailable,omitempty"`
}

func workbenchHiddenPart(name string) bool {
	return strings.EqualFold(name, workbenchInternalMarker) || strings.EqualFold(name, workbenchInternalDir)
}

func cleanWorkbenchRelPath(rel string) (string, error) {
	if strings.ContainsRune(rel, '\x00') {
		return "", fmt.Errorf("invalid project path")
	}
	raw := strings.ReplaceAll(rel, "\\", "/")
	if raw == "" {
		return "", nil
	}
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("path must be project-relative")
	}
	for strings.HasSuffix(raw, "/") {
		raw = strings.TrimSuffix(raw, "/")
	}
	if raw == "" {
		return "", fmt.Errorf("path must be project-relative")
	}
	parts := strings.Split(raw, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid project path")
		}
		if strings.ContainsRune(seg, ':') || windowsReservedBase(seg) {
			return "", fmt.Errorf("invalid project path")
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f {
				return "", fmt.Errorf("invalid project path")
			}
		}
		if workbenchHiddenPart(seg) {
			return "", fmt.Errorf("internal project metadata is not exposed in Workbench")
		}
	}
	return strings.Join(parts, "/"), nil
}

// workbenchRoot resolves and validates a registered project root. canonical
// is used for containment checks; registered preserves the registered path
// spelling for relative display and artifact provenance resolution.
func (a *App) workbenchRoot(projectID string) (canonical, registered string, err error) {
	entry, err := a.workspaceEntry(projectID)
	if err != nil {
		return "", "", err
	}
	abs, err := filepath.Abs(entry.Path)
	if err != nil {
		return "", "", err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", "", fmt.Errorf("folder proyek tidak ada: %w", err)
	}
	if !fi.IsDir() {
		return "", "", fmt.Errorf("path proyek bukan folder: %s", abs)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root: %w", err)
	}
	rfi, err := os.Stat(real)
	if err != nil || !rfi.IsDir() {
		return "", "", fmt.Errorf("folder proyek tidak valid: %s", real)
	}
	return real, abs, nil
}

// resolveWorkbenchPath walks a project-relative path component by component,
// rejecting symlinks/reparse points and confirming final containment.
func resolveWorkbenchPath(root, rel string) (target string, info os.FileInfo, err error) {
	if rel == "" {
		fi, err := os.Stat(root)
		return root, fi, err
	}
	finalPath := targetRootJoin(root, rel)
	cur := root
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." || workbenchHiddenPart(seg) {
			return "", nil, fmt.Errorf("invalid project path")
		}
		cur = filepath.Join(cur, seg)
		if !pathInside(cur, root) {
			return "", nil, fmt.Errorf("path escapes project")
		}
		fi, lerr := os.Lstat(cur)
		if lerr != nil {
			return "", nil, fmt.Errorf("path not found: %s", rel)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("project path contains symlink: %s", seg)
		}
		reparse, rerr := isPathReparsePoint(cur)
		if rerr != nil {
			return "", nil, fmt.Errorf("inspect project path: %w", rerr)
		}
		if reparse {
			return "", nil, fmt.Errorf("project path contains reparse point: %s", seg)
		}
		if cur != finalPath && !fi.IsDir() {
			return "", nil, fmt.Errorf("path component is not a folder: %s", seg)
		}
		info = fi
	}
	if !pathInside(cur, root) {
		return "", nil, fmt.Errorf("path escapes project")
	}
	real, rerr := filepath.EvalSymlinks(cur)
	if rerr != nil {
		return "", nil, fmt.Errorf("resolve project path: %w", rerr)
	}
	if !pathInside(real, root) {
		return "", nil, fmt.Errorf("path escapes project")
	}
	return cur, info, nil
}

func targetRootJoin(root, rel string) string {
	full := root
	for _, seg := range strings.Split(rel, "/") {
		full = filepath.Join(full, seg)
	}
	return full
}

// WorkbenchFiles lists one project-relative directory with bounded entries,
// hiding internal metadata and skipping symlinks/special files.
func (a *App) WorkbenchFiles(projectID, relPath string) (WorkbenchFileList, error) {
	root, _, err := a.workbenchRoot(projectID)
	if err != nil {
		return WorkbenchFileList{}, err
	}
	rel, err := cleanWorkbenchRelPath(relPath)
	if err != nil {
		return WorkbenchFileList{}, err
	}
	_, info, err := resolveWorkbenchPath(root, rel)
	if err != nil {
		return WorkbenchFileList{}, err
	}
	if !info.IsDir() {
		return WorkbenchFileList{}, fmt.Errorf("path is not a folder: %s", rel)
	}
	dirFile, err := openWorkbenchContained(root, rel, true)
	if err != nil {
		return WorkbenchFileList{}, fmt.Errorf("open project folder: %w", err)
	}
	defer dirFile.Close()
	dirInfo, err := dirFile.Stat()
	if err != nil {
		return WorkbenchFileList{}, err
	}
	if !dirInfo.IsDir() {
		return WorkbenchFileList{}, fmt.Errorf("path is not a folder: %s", rel)
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return WorkbenchFileList{}, err
	}
	defer rootFS.Close()
	dirEntries, err := dirFile.ReadDir(-1)
	if err != nil {
		return WorkbenchFileList{}, err
	}
	entries := make([]WorkbenchFileEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if workbenchHiddenPart(name) {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = path.Join(rel, name)
		}
		fi, lerr := rootFS.Lstat(filepath.FromSlash(childRel))
		if lerr != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		reparse, rerr := isPathReparsePoint(filepath.Join(root, filepath.FromSlash(childRel)))
		if rerr != nil || reparse {
			continue
		}
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			continue
		}
		entries = append(entries, WorkbenchFileEntry{
			Name:      name,
			Path:      childRel,
			IsDir:     fi.IsDir(),
			SizeBytes: fi.Size(),
			ModTime:   fi.ModTime().Unix(),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li == lj {
			return entries[i].Name < entries[j].Name
		}
		return li < lj
	})
	truncated := false
	if len(entries) > workbenchMaxEntries {
		entries = entries[:workbenchMaxEntries]
		truncated = true
	}
	return WorkbenchFileList{
		ProjectID: projectID,
		Path:      rel,
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

func workbenchHexRows(buf []byte, base int64) []HexRow {
	rows := make([]HexRow, 0, (len(buf)+15)/16)
	for i := 0; i < len(buf); i += 16 {
		end := i + 16
		if end > len(buf) {
			end = len(buf)
		}
		row := buf[i:end]
		hexPart := make([]string, 0, 16)
		var ascii strings.Builder
		for _, b := range row {
			hexPart = append(hexPart, fmt.Sprintf("%02x", b))
			if b >= 0x20 && b < 0x7f {
				ascii.WriteByte(b)
			} else {
				ascii.WriteByte('.')
			}
		}
		rows = append(rows, HexRow{
			Offset: base + int64(i),
			Hex:    strings.Join(hexPart, " "),
			ASCII:  ascii.String(),
		})
	}
	return rows
}

func readWorkbenchFile(root, rel string) (WorkbenchFilePreview, error) {
	if rel == "" {
		return WorkbenchFilePreview{}, fmt.Errorf("a file path is required")
	}
	if _, _, err := resolveWorkbenchPath(root, rel); err != nil {
		return WorkbenchFilePreview{}, err
	}
	f, err := openWorkbenchContained(root, rel, false)
	if err != nil {
		return WorkbenchFilePreview{}, fmt.Errorf("open project file: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	if info.IsDir() {
		return WorkbenchFilePreview{}, fmt.Errorf("path is a folder")
	}
	if !info.Mode().IsRegular() {
		return WorkbenchFilePreview{}, fmt.Errorf("path is not a regular file")
	}
	name := path.Base(rel)
	preview := WorkbenchFilePreview{
		Path:      rel,
		Name:      name,
		SizeBytes: info.Size(),
		ModTime:   info.ModTime().Unix(),
	}
	binaryPreview := func(data []byte, totalSize int64, message string) WorkbenchFilePreview {
		limit := len(data)
		if limit > workbenchHexPreviewBytes {
			limit = workbenchHexPreviewBytes
		}
		preview.Kind = "binary"
		preview.Hex = workbenchHexRows(data[:limit], 0)
		preview.Truncated = totalSize > int64(limit)
		preview.Message = message
		return preview
	}
	if strings.HasSuffix(strings.ToLower(name), ".png") {
		if info.Size() > workbenchMaxImageBytes {
			return WorkbenchFilePreview{}, fmt.Errorf("file terlalu besar untuk preview (maks 5 MB)")
		}
		data, err := io.ReadAll(io.LimitReader(f, workbenchMaxImageBytes+1))
		if err != nil {
			return WorkbenchFilePreview{}, err
		}
		if int64(len(data)) > workbenchMaxImageBytes {
			return WorkbenchFilePreview{}, fmt.Errorf("file terlalu besar untuk preview (maks 5 MB)")
		}
		if len(data) < 8 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
			msg := "Not a PNG image; showing a bounded hex preview."
			if len(data) > workbenchHexPreviewBytes {
				msg = "Not a PNG image; showing the first 4 KiB of file data as hex."
			}
			return binaryPreview(data, int64(len(data)), msg), nil
		}
		cfg, derr := png.DecodeConfig(bytes.NewReader(data))
		if derr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return binaryPreview(data, int64(len(data)), "Invalid PNG header; showing a bounded hex preview."), nil
		}
		if cfg.Width > workbenchMaxImageDimension || cfg.Height > workbenchMaxImageDimension ||
			int64(cfg.Width)*int64(cfg.Height) > workbenchMaxImagePixels {
			return WorkbenchFilePreview{}, fmt.Errorf("PNG dimensions exceed preview limit")
		}
		preview.Kind = "image"
		preview.DataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
		return preview, nil
	}

	data, err := io.ReadAll(io.LimitReader(f, workbenchMaxTextBytes+1))
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	readTruncated := len(data) > workbenchMaxTextBytes
	if readTruncated {
		data = data[:workbenchMaxTextBytes]
		// A byte truncation can split a trailing multibyte UTF-8 rune;
		// trim at most 3 bytes before deciding the file is binary.
		for trim := 0; trim <= 3 && len(data) > trim; trim++ {
			if utf8.Valid(data) || utf8.RuneStart(data[len(data)-1]) {
				break
			}
			data = data[:len(data)-1]
		}
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		p := binaryPreview(data, info.Size(), "")
		if p.Message == "" && p.Truncated {
			p.Message = "Binary preview is bounded to the first 4 KiB."
		}
		return p, nil
	}
	preview.Kind = "text"
	preview.Content = string(data)
	preview.Truncated = readTruncated || info.Size() > int64(len(data))
	if preview.Truncated {
		preview.Message = "Preview is truncated to the first 256 KiB."
	}
	return preview, nil
}

// WorkbenchFilePreview returns a bounded read-only preview of one file inside
// the registered project folder.
func (a *App) WorkbenchFilePreview(projectID, relPath string) (WorkbenchFilePreview, error) {
	root, _, err := a.workbenchRoot(projectID)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	rel, err := cleanWorkbenchRelPath(relPath)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	preview, err := readWorkbenchFile(root, rel)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	preview.ProjectID = projectID
	return preview, nil
}

// taskSummaryFromStore converts a stored Task row to safe Workbench metadata.
func workbenchTaskSummary(row store.Task) WorkbenchTaskSummary {
	out := WorkbenchTaskSummary{
		ID:         row.ID,
		Tool:       row.Tool,
		Status:     row.Status,
		RunID:      row.RunID,
		CreatedAt:  row.CreatedAt,
		StartedAt:  row.StartedAt,
		FinishedAt: row.FinishedAt,
	}
	if row.ConversationID != nil {
		out.ConversationID = *row.ConversationID
	}
	if row.FailReason != nil {
		out.FailReason = *row.FailReason
	}
	return out
}

// taskBelongsToProject proves task ownership using conversation workspace
// and Run project provenance. Contradictory provenance is rejected.
func (a *App) taskBelongsToProject(task store.Task, projectID string) error {
	evidenced := false
	if task.ConversationID != nil && *task.ConversationID != "" {
		conv, err := a.db.GetConversation(a.ctx, *task.ConversationID)
		if err != nil {
			return fmt.Errorf("task %s: conversation provenance unavailable", task.ID)
		}
		if conv.WorkspaceID != "" {
			if conv.WorkspaceID != projectID {
				return fmt.Errorf("task %s bukan milik proyek %s", task.ID, projectID)
			}
			evidenced = true
		}
	}
	if task.RunID != "" {
		run, err := a.db.GetRun(a.ctx, task.RunID)
		if err != nil {
			return fmt.Errorf("task %s: run provenance unavailable", task.ID)
		}
		if run.ProjectID != "" {
			if run.ProjectID != projectID {
				return fmt.Errorf("task %s bukan milik proyek %s", task.ID, projectID)
			}
			evidenced = true
		}
		if run.ConversationID != "" {
			conv, err := a.db.GetConversation(a.ctx, run.ConversationID)
			if err != nil {
				return fmt.Errorf("task %s: run conversation provenance unavailable", task.ID)
			}
			if conv.WorkspaceID != "" {
				if conv.WorkspaceID != projectID {
					return fmt.Errorf("task %s bukan milik proyek %s", task.ID, projectID)
				}
				evidenced = true
			}
		}
	}
	if !evidenced {
		return fmt.Errorf("task %s tidak terkait proyek %s", task.ID, projectID)
	}
	return nil
}

func (a *App) projectTask(projectID, taskID string) (store.Task, error) {
	if _, _, err := a.workbenchRoot(projectID); err != nil {
		return store.Task{}, err
	}
	row, err := a.db.GetTask(a.ctx, taskID)
	if err != nil {
		return store.Task{}, err
	}
	if err := a.taskBelongsToProject(row, projectID); err != nil {
		return store.Task{}, err
	}
	return row, nil
}

// WorkbenchTasks lists recent tasks belonging to one project (bounded).
func (a *App) WorkbenchTasks(projectID string, limit int) ([]WorkbenchTaskSummary, error) {
	if _, _, err := a.workbenchRoot(projectID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	ids, err := a.db.ListProjectTaskIDs(a.ctx, projectID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]WorkbenchTaskSummary, 0, len(ids))
	for _, id := range ids {
		row, err := a.db.GetTask(a.ctx, id)
		if err != nil {
			continue
		}
		out = append(out, workbenchTaskSummary(row))
	}
	return out, nil
}

// WorkbenchTask returns one task's origin context after project ownership is
// proven.
func (a *App) WorkbenchTask(projectID, taskID string) (WorkbenchTaskContext, error) {
	row, err := a.projectTask(projectID, taskID)
	if err != nil {
		return WorkbenchTaskContext{}, err
	}
	counters, _ := a.db.GetCounters(a.ctx, row.ID)
	var params map[string]any
	_ = json.Unmarshal([]byte(row.Params), &params)
	return WorkbenchTaskContext{
		WorkbenchTaskSummary: workbenchTaskSummary(row),
		ProjectID:            projectID,
		Params:               params,
		Counters:             counters,
	}, nil
}

// WorkbenchTaskLogs returns a bounded tail of one project-owned task's logs.
func (a *App) WorkbenchTaskLogs(projectID, taskID string, limit int) ([]store.LogRow, error) {
	if _, err := a.projectTask(projectID, taskID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = workbenchDefaultLogTail
	}
	if limit > workbenchMaxLogTail {
		limit = workbenchMaxLogTail
	}
	return a.TaskLogTail(taskID, limit)
}

// WorkbenchTaskResults returns a bounded, filtered page of one project-owned
// task's results using the existing result query contract.
func (a *App) WorkbenchTaskResults(projectID, taskID, state, search, sortBy, sortDir string, offset, limit int) (ResultPage, error) {
	if _, err := a.projectTask(projectID, taskID); err != nil {
		return ResultPage{}, err
	}
	if limit <= 0 || limit > workbenchMaxTaskPage {
		limit = workbenchMaxTaskPage
	}
	if offset < 0 {
		offset = 0
	}
	rows, total, err := a.db.QueryResultsFiltered(a.ctx, taskID, store.ResultQuery{
		State: state, Search: search, SortBy: sortBy, SortDir: sortDir,
		Offset: offset, Limit: limit,
	})
	if err != nil {
		return ResultPage{}, err
	}
	return ResultPage{Rows: rows, Total: total}, nil
}

// workbenchArtifactRelative resolves an artifact's absolute path to a
// project-relative path, rejecting paths outside the project or through a
// symlink/reparse component.
func workbenchArtifactRelative(canonicalRoot, registeredRoot, artifactPath string) (string, error) {
	if strings.TrimSpace(artifactPath) == "" {
		return "", fmt.Errorf("artifact has no path")
	}
	if !filepath.IsAbs(artifactPath) {
		return "", fmt.Errorf("artifact path is not absolute")
	}
	clean := filepath.Clean(artifactPath)
	if pathInside(clean, registeredRoot) {
		if err := ensureNoReparseFrom(registeredRoot, clean); err != nil {
			return "", err
		}
		rel, err := filepath.Rel(registeredRoot, clean)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(rel), nil
	}
	if pathInside(clean, canonicalRoot) {
		if err := ensureNoReparseFrom(canonicalRoot, clean); err != nil {
			return "", err
		}
		rel, err := filepath.Rel(canonicalRoot, clean)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(rel), nil
	}
	// Project roots that are addressed through a parent symlink can store a
	// path that canonicalizes inside the root. Resolve and verify strictly.
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", fmt.Errorf("artifact path outside project")
	}
	if !pathInside(real, canonicalRoot) {
		return "", fmt.Errorf("artifact path outside project")
	}
	rel, err := filepath.Rel(canonicalRoot, real)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

func (a *App) workbenchArtifact(projectID, canonicalRoot, registeredRoot string, row store.ProjectArtifactRow) WorkbenchArtifact {
	out := WorkbenchArtifact{
		ID:             row.ID,
		TaskID:         row.TaskID,
		Name:           row.Name,
		Kind:           row.Kind,
		SizeBytes:      row.SizeBytes,
		Entries:        row.Entries,
		CreatedAt:      row.CreatedAt,
		ProjectID:      projectID,
		Tool:           row.Tool,
		TaskStatus:     row.TaskStatus,
		RunID:          row.RunID,
		ConversationID: row.ConversationID,
	}
	rel, err := workbenchArtifactRelative(canonicalRoot, registeredRoot, row.Path)
	if err != nil {
		out.Unavailable = "Artifact path is outside the project or not safe to read."
		return out
	}
	if _, err := cleanWorkbenchRelPath(rel); err != nil {
		out.Unavailable = "Artifact path is internal or not safe to read."
		return out
	}
	out.Path = rel
	f, err := openWorkbenchContained(canonicalRoot, rel, false)
	if err != nil {
		out.Unavailable = "Artifact file is missing or not safe to read."
		return out
	}
	info, statErr := f.Stat()
	_ = f.Close()
	if statErr != nil || info == nil || !info.Mode().IsRegular() {
		out.Unavailable = "Artifact file is missing or not a regular file."
		return out
	}
	out.Readable = true
	return out
}

// WorkbenchArtifacts lists all artifacts generated by tasks belonging to one
// project, with Task/Run/conversation provenance and project-relative paths.
func (a *App) WorkbenchArtifacts(projectID string, limit int) ([]WorkbenchArtifact, error) {
	canonical, registered, err := a.workbenchRoot(projectID)
	if err != nil {
		return nil, err
	}
	rows, err := a.db.ListProjectArtifacts(a.ctx, projectID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]WorkbenchArtifact, 0, len(rows))
	for _, row := range rows {
		out = append(out, a.workbenchArtifact(projectID, canonical, registered, row))
	}
	return out, nil
}

// WorkbenchTaskArtifacts lists artifacts for one project-owned task.
func (a *App) WorkbenchTaskArtifacts(projectID, taskID string) ([]WorkbenchArtifact, error) {
	canonical, registered, err := a.workbenchRoot(projectID)
	if err != nil {
		return nil, err
	}
	row, err := a.projectTask(projectID, taskID)
	if err != nil {
		return nil, err
	}
	rows, err := a.db.ListArtifacts(a.ctx, row.ID)
	if err != nil {
		return nil, err
	}
	out := make([]WorkbenchArtifact, 0, len(rows))
	for _, art := range rows {
		prow := store.ProjectArtifactRow{Artifact: art, Tool: row.Tool, TaskStatus: row.Status, RunID: row.RunID}
		if row.ConversationID != nil {
			prow.ConversationID = *row.ConversationID
		}
		out = append(out, a.workbenchArtifact(projectID, canonical, registered, prow))
	}
	return out, nil
}

// WorkbenchArtifactPreview validates artifact ownership and containment, then
// returns the same bounded read-only preview as project file preview.
func (a *App) WorkbenchArtifactPreview(projectID, artifactID string) (WorkbenchFilePreview, error) {
	canonical, registered, err := a.workbenchRoot(projectID)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	row, err := a.db.GetArtifactProvenance(a.ctx, artifactID)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	if _, err := a.projectTask(projectID, row.TaskID); err != nil {
		return WorkbenchFilePreview{}, err
	}
	rel, err := workbenchArtifactRelative(canonical, registered, row.Path)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	cleanRel, err := cleanWorkbenchRelPath(rel)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	preview, err := readWorkbenchFile(canonical, cleanRel)
	if err != nil {
		return WorkbenchFilePreview{}, err
	}
	preview.ProjectID = projectID
	return preview, nil
}
