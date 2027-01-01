package tools

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Serialize the short read/verify/write section in both file tools,
// including aliases. The lock is released before emitting events.
var fileMutationMu sync.Mutex

const fileApprovalKey = "file_mutation_approval"

type fileVersion struct {
	path   string
	exists bool
	digest [sha256.Size]byte
}

func fileSnapshot(path string) (fileVersion, []byte, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileVersion{path: filepath.Clean(path)}, nil, nil
	}
	if err != nil {
		return fileVersion{}, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > fsWriteMaxBytes {
		return fileVersion{}, nil, errors.New("the file is not a regular file within the edit size limit")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fileVersion{}, nil, err
	}
	f, err := os.Open(real)
	if err != nil {
		return fileVersion{}, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, fsWriteMaxBytes+1))
	if err != nil {
		return fileVersion{}, nil, err
	}
	if len(data) > fsWriteMaxBytes {
		return fileVersion{}, nil, errors.New("the file exceeds the edit size limit")
	}
	return fileVersion{path: real, exists: true, digest: sha256.Sum256(data)}, data, nil
}

// PrepareFileApproval binds the preview and the approved version to the
// very same file contents. Extras stay internal to the executing task.
func PrepareFileApproval(tool string, params map[string]any) (string, map[string]any, error) {
	var target, next string
	switch tool {
	case "write_file":
		var err error
		target, err = writeTarget(params)
		if err != nil {
			return "", nil, err
		}
		next, _ = params["content"].(string)
	case "edit_file":
		target, _ = params["file"].(string)
		if target == "" {
			return "", nil, errors.New("file is required")
		}
	default:
		return "", nil, nil
	}
	fileMutationMu.Lock()
	version, data, err := fileSnapshot(target)
	fileMutationMu.Unlock()
	if err != nil {
		return "", nil, fmt.Errorf("could not read the file for approval: %w", err)
	}
	extra := map[string]any{fileApprovalKey: version}
	if tool == "edit_file" {
		oldText, _ := params["old_string"].(string)
		newText, _ := params["new_string"].(string)
		if oldText == "" || !version.exists {
			return "", extra, nil
		}
		next, _, err = applyEdit(string(data), oldText, newText, boolParam(params, "replace_all", false), filepath.Base(target))
		if err != nil {
			return "", extra, nil
		}
	}
	return DiffPreview(filepath.Base(target), string(data), next), extra, nil
}

func withFileMutation(ctx context.Context, target string, extra map[string]any, update func() error) error {
	fileMutationMu.Lock()
	defer fileMutationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if approved, ok := extra[fileApprovalKey].(fileVersion); ok {
		current, _, err := fileSnapshot(target)
		if err != nil || current != approved {
			return errors.New("the file changed after approval was requested. Read the current file and request approval again")
		}
	}
	return update()
}
