package agent

// Pemetaan error gateway → pesan ramah (PLAN/09 §5.4: 402/429 → pesan
// yang bisa dibaca user di bubble chat).

import (
	"errors"
	"strings"
	"testing"

	"agent1337/internal/llm"
)

func TestFriendlyTurnError(t *testing.T) {
	cases := []struct {
		err      error
		contains string
	}{
		{&llm.ErrStatus{Status: 402, Body: "insufficient credits"}, "Kredit"},
		{&llm.ErrStatus{Status: 429, Body: "slow down"}, "membatasi laju"},
		{&llm.ErrAuth{Status: 401, Body: "bad key"}, "Settings"},
		// Error non-auth/non-4xx tergolong sementara setelah lapisan
		// retry luar — pesannya ramah dan menawarkan jalan lanjut.
		{errors.New("llm: gagal setelah retry: connection reset"), "terputus"},
	}
	for _, c := range cases {
		got := friendlyTurnError(c.err)
		if !strings.Contains(strings.ToLower(got), strings.ToLower(c.contains)) {
			t.Errorf("friendlyTurnError(%v) = %q, ingin mengandung %q", c.err, got, c.contains)
		}
	}
}
