package gateway

// Mode agen — kebijakan otonomi per conversation (PLAN/13). Enforcement
// tunggal di Gateway.Execute; mode dibaca per-pemanggilan supaya
// pergantian mode di tengah giliran langsung berlaku.

import (
	"context"
	"encoding/json"
	"fmt"

	"agent1337/internal/store"
)

// Setting keys: default global + override per conversation.
const (
	SettingModeGlobal  = "agent.mode"
	settingModePerConv = "agent.mode." // + convID
)

// Mode kebijakan otonomi agent.
type Mode string

const (
	ModePlan     Mode = "plan"     // tidak mengeksekusi apa pun — hanya tool read-only
	ModeCautious Mode = "cautious" // semua tool eksekusi minta persetujuan
	ModeStandard Mode = "standard" // perilaku awal: high gate, sisanya jalan
	ModeFull     Mode = "full"     // semua gate dilewati — audit tetap merekam
)

// ParseMode memvalidasi string mode dari binding/settings.
func ParseMode(s string) (Mode, error) {
	switch Mode(s) {
	case ModePlan, ModeCautious, ModeStandard, ModeFull:
		return Mode(s), nil
	default:
		return "", fmt.Errorf("mode %q tidak dikenal (plan|cautious|standard|full)", s)
	}
}

// ModeFor me-resolve mode sebuah conversation: override per-conversation
// → default global → standard. Diekspor karena agent BuildContext juga
// memakainya untuk memberi tahu model mode aktif.
func ModeFor(ctx context.Context, db *store.DB, convID string) Mode {
	all, err := db.AllSettings(ctx)
	if err != nil {
		return ModeStandard // gagal baca → perilaku awal, aman
	}
	if convID != "" {
		if raw, ok := all[settingModePerConv+convID]; ok {
			if m, perr := ParseMode(unquoteSettingValue(raw)); perr == nil {
				return m
			}
		}
	}
	if raw, ok := all[SettingModeGlobal]; ok {
		if m, perr := ParseMode(unquoteSettingValue(raw)); perr == nil {
			return m
		}
	}
	return ModeStandard
}

// unquoteSettingValue: nilai settings selalu string JSON — parse sekali.
// Diekspor karena binding settings yang menyimpan daftar (deny list)
// butuh membaca nilai dengan aturan yang sama.
func unquoteSettingValue(raw string) string {
	var out string
	if err := json.Unmarshal([]byte(raw), &out); err == nil {
		return out
	}
	return raw
}

// UnquoteSettingValue adalah bentuk exported dari unquoteSettingValue.
func UnquoteSettingValue(raw string) string { return unquoteSettingValue(raw) }

// Instruction teks mode untuk konteks model (BuildContext). Kosong untuk
// standard — perilaku bawaan tidak perlu dijelaskan ulang.
func (m Mode) Instruction() string {
	switch m {
	case ModePlan:
		return "CURRENT MODE: plan. Execution tools are DISABLED — the gateway rejects every non-read-only call. " +
			"Propose a concrete plan (tools, commands, targets, order) in chat and wait for the user to switch modes. " +
			"Read-only analysis tools still work."
	case ModeCautious:
		return "CURRENT MODE: cautious. Every execution tool call (including shell) is parked for explicit user approval. " +
			"Keep steps small, explain what each call does before making it, and expect pauses between calls."
	case ModeFull:
		return "CURRENT MODE: full access. The user has authorized automatic execution — confirmation gates are skipped. " +
			"Still narrate every action clearly and stop immediately if something looks unintended."
	default:
		return ""
	}
}
