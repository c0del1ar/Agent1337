package main

import (
	"context"
	"encoding/json"
	"errors"

	"agent1337/internal/agent"
	"agent1337/internal/providerapi"
)

// Wails sends err.Error() as the message. Do not also serialize the concrete
// error as its cause: upstream errors can contain requests and credentials.
func marshalDesktopError(err error) []byte {
	var provider *providerapi.FailureError
	var code string
	switch {
	case errors.As(err, &provider):
		code = string(provider.Kind)
	case errors.Is(err, agent.ErrTurnInProgress):
		code = "turn_in_progress"
	case errors.Is(err, context.Canceled):
		code = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		code = "timeout"
	default:
		return []byte("null")
	}
	data, _ := json.Marshal(struct {
		Code string `json:"code"`
	}{code})
	return data
}
