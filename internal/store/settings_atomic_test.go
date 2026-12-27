package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplySettingsIfUnchangedAtomicAndConflictSafe(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.SetSetting(ctx, "ui.theme", `"dark"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := db.SetSetting(ctx, "provider.api_key", `"secret-key"`); err != nil {
		t.Fatalf("SetSetting secret: %v", err)
	}

	// Stale expectation returns ErrSettingsConflict and writes nothing,
	// including deletions and other keys in the same patch.
	err = db.ApplySettingsIfUnchanged(ctx,
		map[string]string{"ui.theme": `"light"`},
		map[string]string{"ui.theme": `"light"`, "provider.model": `"m"`},
		[]string{"provider.api_key"},
	)
	if !errors.Is(err, ErrSettingsConflict) {
		t.Fatalf("conflict error = %v", err)
	}
	if v, ok, _ := db.GetSetting(ctx, "ui.theme"); !ok || v != `"dark"` {
		t.Fatalf("stale write mutated ui.theme: %q", v)
	}
	if _, ok, _ := db.GetSetting(ctx, "provider.model"); ok {
		t.Fatal("stale patch partially wrote provider.model")
	}
	if v, ok, _ := db.GetSetting(ctx, "provider.api_key"); !ok || v != `"secret-key"` {
		t.Fatalf("stale patch deleted credential")
	}

	// Matching expectations commit all writes/deletes atomically and keep
	// secret encryption intact.
	err = db.ApplySettingsIfUnchanged(ctx,
		map[string]string{
			"ui.theme":         `"dark"`,
			"provider.api_key": `"secret-key"`,
			"provider.custom":  "",
		},
		map[string]string{
			"ui.theme":         `"light"`,
			"provider.api_key": `"new-secret-key"`,
			"provider.model":   `"m1"`,
		},
		[]string{"provider.custom"},
	)
	if err != nil {
		t.Fatalf("ApplySettingsIfUnchanged: %v", err)
	}
	if v, _, _ := db.GetSetting(ctx, "ui.theme"); v != `"light"` {
		t.Fatalf("ui.theme = %q", v)
	}
	if v, _, _ := db.GetSetting(ctx, "provider.model"); v != `"m1"` {
		t.Fatalf("provider.model = %q", v)
	}
	if v, _, _ := db.GetSetting(ctx, "provider.api_key"); v != `"new-secret-key"` {
		t.Fatalf("provider.api_key = %q", v)
	}
	raw, err := db.readSettingRaw(ctx, "provider.api_key")
	if err != nil {
		t.Fatalf("readSettingRaw: %v", err)
	}
	if !strings.HasPrefix(raw, "enc:v1:") || strings.Contains(raw, "new-secret-key") {
		t.Fatalf("secret was not encrypted at rest: %q", raw)
	}
}
