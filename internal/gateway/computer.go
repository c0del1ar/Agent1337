package gateway

import (
	"context"
	"strings"
)

// SettingComputerEnabled adalah opt-in global untuk tool computer_*
// (kontrol layar/mouse/keyboard lokal). Default MATI; ditulis user lewat
// Settings → Shell & Security. Gateway menolak seluruh tool computer_*
// selama setting ini false.
const SettingComputerEnabled = "computer.enabled"

func (g *Gateway) computerControlEnabled(ctx context.Context) bool {
	if g.db == nil {
		return false
	}
	raw, ok, err := g.db.GetSetting(ctx, SettingComputerEnabled)
	if err != nil || !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(unquoteSettingValue(raw))) {
	case "true", "1", "on", "yes":
		return true
	}
	return false
}
