package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditHasEventExactAndMalformedSafe(t *testing.T) {
	dir := t.TempDir()
	auditDir := filepath.Join(dir, "audit")
	if err := os.MkdirAll(auditDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"event":"class.block","tool":"payload_craft","detail":{"msg":"not event: tool.invoke"}}

not-json-line
{"event":"tool.invoke","tool":"other","detail":{"msg":"class.block"}}
`
	if err := os.WriteFile(filepath.Join(auditDir, "audit-2026-12.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if !AuditHasEvent(t, dir, "class.block") {
		t.Error("class.block harus cocok pada field event")
	}
	if !AuditHasEvent(t, dir, "tool.invoke") {
		t.Error("tool.invoke harus cocok pada field event")
	}
	if !AuditHasEventForTool(t, dir, "class.block", "payload_craft") {
		t.Error("event+tool harus cocok")
	}
	if AuditHasEventForTool(t, dir, "class.block", "other") {
		t.Error("event milik baris lain dengan tool lain tidak boleh cocok")
	}
	if AuditHasEventForTool(t, dir, "tool.invoke", "payload_craft") {
		t.Error("nama event yang tertanam di detail tidak boleh false positive")
	}

	embedded := t.TempDir()
	embeddedAudit := filepath.Join(embedded, "audit")
	if err := os.MkdirAll(embeddedAudit, 0o755); err != nil {
		t.Fatal(err)
	}
	onlyEmbedded := `{"event":"settings.change","detail":{"msg":"class.block tool.invoke"}}` + "\n"
	if err := os.WriteFile(filepath.Join(embeddedAudit, "audit-2026-12.jsonl"), []byte(onlyEmbedded), 0o644); err != nil {
		t.Fatal(err)
	}
	if AuditHasEvent(t, embedded, "class.block") || AuditHasEvent(t, embedded, "tool.invoke") {
		t.Error("nama event yang hanya tertanam di field lain tidak boleh cocok")
	}
}
