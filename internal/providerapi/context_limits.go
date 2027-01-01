package providerapi

import (
	"encoding/json"
	"strings"
)

// ModelContextLimits separates total context capacity from an input-only cap.
// A zero value means the provider did not advertise a usable limit.
type ModelContextLimits struct {
	WindowTokens int
	InputTokens  int
}

// ContextLimitsForModel reads the selected model's advertised limits.
// If the endpoint lists several limits, the smallest usable one wins.
func ContextLimitsForModel(models []ModelInfo, model string) ModelContextLimits {
	var limits ModelContextLimits
	if model == "" {
		return limits
	}
	for _, entry := range models {
		if strings.TrimSpace(entry.ID) != model {
			continue
		}
		limits.WindowTokens = narrowTokenLimit(limits.WindowTokens, readTokenLimit(entry.ContextLength))
		limits.InputTokens = narrowTokenLimit(limits.InputTokens, readTokenLimit(entry.MaxInputTokens))
		var top struct {
			ContextLength json.RawMessage `json:"context_length"`
		}
		if json.Unmarshal(entry.TopProvider, &top) == nil {
			limits.WindowTokens = narrowTokenLimit(limits.WindowTokens, readTokenLimit(top.ContextLength))
		}
	}
	return limits
}

func readTokenLimit(raw json.RawMessage) int {
	var limit int
	if json.Unmarshal(raw, &limit) != nil || limit < 1 {
		return 0
	}
	return limit
}

func narrowTokenLimit(current, reported int) int {
	if reported > 0 && (current == 0 || reported < current) {
		return reported
	}
	return current
}
