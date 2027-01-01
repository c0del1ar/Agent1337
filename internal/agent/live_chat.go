package agent

import (
	"encoding/json"
	"slices"
)

type chatEmitter func(string, any)

func (f chatEmitter) Emit(name string, payload any) { f(name, payload) }

const (
	maxChatPlaybackBytes  = 512 << 10
	maxChatPlaybackEvents = 384
)

type liveChatEvent struct {
	Name     string          `json:"name"`
	Sequence int             `json:"sequence"`
	Payload  json.RawMessage `json:"payload"`
}

// emitLive retains a bounded, in-memory tail for a frontend that reconnects
// during an active turn. Forward typed events normally for existing sinks.
func (r *Runtime) emitLive(name string, payload any) {
	switch p := payload.(type) {
	case streamFragmentPayload:
		payload = r.rememberLive(name, p.ConvID, p.MsgID, "", func(seq int) any { p.Sequence = seq; return p })
	case toolPayload:
		payload = r.rememberLive(name, p.ConvID, p.MsgID, "", func(seq int) any { p.Sequence = seq; return p })
	case resetPayload:
		payload = r.rememberLive(name, p.ConvID, p.MsgID, "", func(seq int) any { p.Sequence = seq; return p })
	case retryPayload:
		payload = r.rememberLive(name, p.ConvID, p.MsgID, "", func(seq int) any { p.Sequence = seq; return p })
	case chatContextPayload:
		payload = r.rememberLive(name, p.ConvID, "", p.RunID, func(seq int) any { p.Sequence = seq; return p })
	}
	if r.emit != nil {
		r.emit.Emit(name, payload)
	}
}

func (r *Runtime) rememberLive(name, convID, msgID, runID string, withSequence func(int) any) any {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	turn, ok := r.turnCancels[convID]
	if !ok || (msgID != "" && turn.status.MessageID != msgID) || (runID != "" && turn.runID != runID) {
		return withSequence(0)
	}
	turn.sequence++
	payload := withSequence(turn.sequence)
	raw, err := json.Marshal(payload)
	if err == nil && len(raw) <= maxChatPlaybackBytes {
		turn.playback = append(turn.playback, liveChatEvent{Name: name, Sequence: turn.sequence, Payload: raw})
		turn.playbackBytes += len(raw)
		for turn.playbackBytes > maxChatPlaybackBytes || len(turn.playback) > maxChatPlaybackEvents {
			turn.playbackBytes -= len(turn.playback[0].Payload)
			turn.playback = slices.Delete(turn.playback, 0, 1)
		}
	}
	r.turnCancels[convID] = turn
	return payload
}
