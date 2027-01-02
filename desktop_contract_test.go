package main

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/taskmgr"
)

// Freeze the Go service boundary independently of either Wails generator.
func TestDesktopBindingSignatures(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var signatures []string
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || fn.Recv == nil {
				continue
			}
			pointer, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			receiver, ok := pointer.X.(*ast.Ident)
			if !ok || receiver.Name != "App" {
				continue
			}
			var signature bytes.Buffer
			if err := format.Node(&signature, fset, fn.Type); err != nil {
				t.Fatal(err)
			}
			signatures = append(signatures, fn.Name.Name+strings.TrimPrefix(signature.String(), "func"))
		}
	}
	slices.Sort(signatures)
	want, err := os.ReadFile("frontend/src/test/fixtures/wails-v2/signatures.txt")
	if err != nil {
		t.Fatal(err)
	}
	// Normalize Git CRLF checkouts, while preserving argument order.
	expected := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")), "\n")
	// Keep the v2 fixture frozen. List intentional v3 additions separately.
	expected = append(expected, "DesktopSnapshot() DesktopSnapshotView")
	slices.Sort(expected)
	if !slices.Equal(expected, signatures) {
		for _, signature := range expected {
			if !slices.Contains(signatures, signature) {
				t.Errorf("missing or changed: %s", signature)
			}
		}
		for _, signature := range signatures {
			if !slices.Contains(expected, signature) {
				t.Errorf("added or changed: %s", signature)
			}
		}
	}
}

// The frontend adapter tests use the same JSON. Round-tripping into the
// actual Go types flags renamed fields, nil/empty drift, and RawMessage changes.
func TestDesktopChatWireContract(t *testing.T) {
	data, err := os.ReadFile("frontend/src/test/fixtures/wails-v2/chat.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]json.RawMessage
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	types := map[string]any{
		"submit":     &agent.Submission{},
		"receipt":    &agent.SubmissionReceipt{},
		"queue":      &agent.QueueInfo{},
		"reopen":     &ConversationDetail{},
		"emptyTasks": new([]taskmgr.DTO),
	}
	for name, target := range types {
		t.Run(name, func(t *testing.T) {
			raw, ok := examples[name]
			if !ok {
				t.Fatalf("missing fixture %s", name)
			}
			if err := json.Unmarshal(raw, target); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(target)
			if err != nil {
				t.Fatal(err)
			}
			var want, got any
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("wire shape changed:\nwant %s\n got %s", raw, encoded)
			}
		})
	}
}
