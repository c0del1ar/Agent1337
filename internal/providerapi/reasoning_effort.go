package providerapi

import (
	"encoding/json"
	"slices"
	"strings"
)

// ModelCapabilities describes features supported by the selected model on
// the resolved route. A nil ReasoningEfforts means the levels are unknown;
// an empty, non-nil list means the route does not support an effort override.
type ModelCapabilities struct {
	ImageInput       ImageSupport
	ReasoningEfforts []string
}

var reasoningEffortOrder = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// ModelReasoningEfforts reads optional Chat Completions capability metadata.
// A model name or a list of supported parameter names cannot prove which
// effort values this endpoint accepts.
func ModelReasoningEfforts(models []ModelInfo, model, protocol string) []string {
	if protocol == ProtocolAnthropic {
		return []string{}
	}
	var result []string
	for _, entry := range models {
		if model == "" || strings.TrimSpace(entry.ID) != model {
			continue
		}
		levels := advertisedReasoningEfforts(entry.Capabilities)
		if levels == nil {
			continue
		}
		if result != nil && !slices.Equal(result, levels) {
			return nil
		}
		result = levels
	}
	return result
}

func advertisedReasoningEfforts(raw json.RawMessage) []string {
	var capabilities struct {
		ReasoningEffort struct {
			Supported *bool    `json:"supported"`
			Levels    []string `json:"levels"`
		} `json:"reasoning_effort"`
	}
	if json.Unmarshal(raw, &capabilities) != nil {
		return nil
	}
	effort := capabilities.ReasoningEffort
	if effort.Supported != nil && !*effort.Supported {
		if len(effort.Levels) != 0 {
			return nil
		}
		return []string{}
	}
	var levels []string
	for _, known := range reasoningEffortOrder {
		if slices.Contains(effort.Levels, known) {
			levels = append(levels, known)
		}
	}
	return levels
}
