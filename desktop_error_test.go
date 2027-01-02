package main

import (
	"context"
	"fmt"
	"testing"

	"agent1337/internal/agent"
	"agent1337/internal/providerapi"
)

func TestDesktopErrorOmitsPrivateFields(t *testing.T) {
	provider := &providerapi.FailureError{Kind: "auth_failed", Message: "Failed", Cause: fmt.Errorf("private upstream data")}
	for err, want := range map[error]string{
		fmt.Errorf("provider: %w", provider): `{"code":"auth_failed"}`,
		agent.ErrTurnInProgress:              `{"code":"turn_in_progress"}`,
		context.Canceled:                     `{"code":"canceled"}`,
		context.DeadlineExceeded:             `{"code":"timeout"}`,
		fmt.Errorf("storage error"):          "null",
	} {
		if got := string(marshalDesktopError(err)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
