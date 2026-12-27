package main

// agents_binding.go — binding operasi agen: autonomy mode per percakapan,
// daftar/pembatalan baris agen, dan jawaban ask_user.

import (
	"sync"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

// conversationModeLock mengembalikan lock serial per conversation. Peta
// dilindungi modeMu; lock-nya sendiri tidak pernah dipegang saat modeMu
// dipegang.
func (a *App) conversationModeLock(convID string) *sync.Mutex {
	a.modeMu.Lock()
	defer a.modeMu.Unlock()
	if a.modeLocks == nil {
		a.modeLocks = make(map[string]*sync.Mutex)
	}
	if a.modeLatestSeq == nil {
		a.modeLatestSeq = make(map[string]uint64)
	}
	lock := a.modeLocks[convID]
	if lock == nil {
		lock = &sync.Mutex{}
		a.modeLocks[convID] = lock
	}
	return lock
}

// AgentModeGet mengembalikan mode otonomi aktif untuk satu conversation
// (PLAN/13): override per-conversation → default global → standard.
func (a *App) AgentModeGet(convID string) (string, error) {
	lock := a.conversationModeLock(convID)
	lock.Lock()
	defer lock.Unlock()
	return string(gateway.ModeFor(a.ctx, a.db, convID)), nil
}

// AgentModeSet mengganti mode otonomi conversation (plan | cautious |
// standard | full). Setiap perubahan masuk audit dengan mode sebelum/
// sesudah — "kapan full access dinyalakan" harus bisa direkonstruksi.
//
// Penulisan diserialkan per conversation. Nomor urut dan latest submitted
// sequence dicatat saat call masuk; call lama yang masih mengantre lock
// dilewati begitu ada call lebih baru terdaftar, bahkan bila call baru itu
// kemudian gagal. Call yang sudah menulis sebelum call baru datang boleh
// selesai; call baru tetap otoritatif setelahnya.
func (a *App) AgentModeSet(convID, mode string) (string, error) {
	parsed, err := gateway.ParseMode(mode)
	if err != nil {
		return "", err
	}
	lock := a.conversationModeLock(convID)
	a.modeMu.Lock()
	a.modeSeq++
	seq := a.modeSeq
	a.modeLatestSeq[convID] = seq
	a.modeMu.Unlock()

	lock.Lock()
	defer lock.Unlock()

	a.modeMu.Lock()
	latest := a.modeLatestSeq[convID]
	a.modeMu.Unlock()
	if seq < latest {
		// Call lama kalah oleh call yang lebih baru; jangan timpa setting.
		return string(gateway.ModeFor(a.ctx, a.db, convID)), nil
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
