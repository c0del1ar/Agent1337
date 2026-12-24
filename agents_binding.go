package main

// agents_binding.go — binding operasi agen: autonomy mode per percakapan,
// daftar/pembatalan baris agen, dan jawaban ask_user.

import (
	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

// AgentModeGet mengembalikan mode otonomi aktif untuk satu conversation
// (PLAN/13): override per-conversation → default global → standard.
func (a *App) AgentModeGet(convID string) (string, error) {
	return string(gateway.ModeFor(a.ctx, a.db, convID)), nil
}

// AgentModeSet mengganti mode otonomi conversation (plan | cautious |
// standard | full). Setiap perubahan masuk audit dengan mode sebelum/
// sesudah — "kapan full access dinyalakan" harus bisa direkonstruksi.
func (a *App) AgentModeSet(convID, mode string) (string, error) {
	parsed, err := gateway.ParseMode(mode)
	if err != nil {
		return "", err
	}
	prev := string(gateway.ModeFor(a.ctx, a.db, convID))
	if _, err := a.SettingsSave(map[string]string{
		"agent.mode." + convID: marshalSetting(string(parsed)),
	}); err != nil {
		return "", err
	}
	if err := a.audit.Record(audit.EventModeChange, "", "", audit.Detail{
		"conv": convID, "from": prev, "to": string(parsed),
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit mode change", "err", err)
	}
	return string(parsed), nil
}

// AgentList mengembalikan seluruh baris agen satu percakapan (pohon
// orchestrator → worker) untuk AgentTree UI. Urutan: waktu dibuat.
func (a *App) AgentList(convID string) ([]store.Agent, error) {
	return a.db.ListAgentsByConversation(a.ctx, convID)
}

// AgentCancel membatalkan satu worker beserta seluruh sub-pohonnya.
func (a *App) AgentCancel(agentID string) error {
	return a.agent.CancelAgent(a.ctx, agentID)
}

// AskUserRespond menjawab pertanyaan `ask_user` yang sedang menggantung.
// Jawaban menjadi tool result giliran yang menunggu, jadi giliran lanjut
// dengan keputusan user — bukan tebakan model. Hanya jawaban pertama yang
// berlaku; kartu yang sudah basi (giliran berhenti/timeout) ditolak.
func (a *App) AskUserRespond(id string, answers []string, declined bool) error {
	return a.agent.AskRespond(id, answers, declined)
}
