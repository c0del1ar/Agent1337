package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

// A queued turn gets its own deadline when scheduled, independently of
// the request that accepted its submission.
const queuedTurnTimeout = 15 * time.Minute

// queuedTurn satu pesan user yang menunggu giliran.
type queuedTurn struct {
	id                  string
	messageID           string
	convID              string
	text                string
	attachmentIDs       []string
	accepted            bool
	ready               bool
	resume              *gateResume
	approvedDestination *string
}

// QueueInfo isi event chat:queue dan hasil ChatQueueList. Position 0
// berarti dikeluarkan dari antrean — dikirim atau dibatalkan user.
type Submission struct {
	ID             string               `json:"id"`
	ConversationID string               `json:"conversationId"`
	Text           string               `json:"text"`
	Skill          string               `json:"skill,omitempty"`
	AttachmentIDs  []string             `json:"attachmentIds"`
	Inputs         []store.MessageInput `json:"inputs,omitempty"`
}

type SubmissionReceipt struct {
	MessageID string `json:"messageId"`
	CreatedAt int64  `json:"createdAt"`
}

// Submit accepts a draft before starting work. The queue lock protects the
// receipt lookup, durable insert, and queue order as one acceptance operation.
func (r *Runtime) Submit(ctx context.Context, input Submission) (SubmissionReceipt, error) {
	if input.ID == "" || len(input.ID) > 128 || (strings.TrimSpace(input.Text) == "" && len(input.Inputs) == 0) {
		return SubmissionReceipt{}, fmt.Errorf("a submission ID and message are required")
	}
	// Explicitly approved excerpts and images must not move to a different
	// endpoint while waiting. Resolving a client reads local configuration only.
	var destination *string
	for _, entry := range input.Inputs {
		if entry.Kind == "image" || entry.Kind == "excerpt" || entry.Kind == "paste" {
			var route string
			if client, err := r.client(ctx); err == nil && client != nil {
				route = client.Destination()
			}
			destination = &route
			break
		}
	}
	r.queueMu.Lock()
	if err := r.turnAdmissionErrorLocked(input.ConversationID); err != nil {
		r.queueMu.Unlock()
		return SubmissionReceipt{}, err
	}
	receipt, item, position, err := r.acceptSubmission(ctx, input, destination)
	r.queueMu.Unlock()
	if err == nil && position != 0 {
		r.publishSubmission(item, position)
	}
	return receipt, err
}

func (r *Runtime) acceptSubmission(ctx context.Context, input Submission, destination *string) (SubmissionReceipt, queuedTurn, int, error) {
	id, createdAt, err := r.db.SubmissionMessageID(ctx, input.ConversationID, input.ID)
	if err != nil || id != "" {
		return SubmissionReceipt{MessageID: id, CreatedAt: createdAt}, queuedTurn{}, 0, err
	}
	if input.Skill != "" {
		if !draftStartsWithSkill(input.Text, input.Skill) ||
			!r.canReferenceSkill(ctx, input.ConversationID, input.Skill) {
			return SubmissionReceipt{}, queuedTurn{}, 0, errChatSkillUnavailable
		}
		input.Inputs = append(input.Inputs, store.MessageInput{
			ID: "skill:" + input.Skill, Name: input.Skill, Kind: "skill",
		})
	}
	m := store.Message{
		ID: "m_" + ulid.Make().String(), ConversationID: input.ConversationID,
		Role: "user", Content: input.Text, Attachments: input.AttachmentIDs, Inputs: input.Inputs,
		CreatedAt: time.Now().Unix(), SubmissionID: input.ID, SubmissionState: "queued",
	}
	if err := r.db.InsertMessage(ctx, m); err != nil {
		return SubmissionReceipt{}, queuedTurn{}, 0, err
	}
	item := queuedTurn{
		id: "q_" + ulid.Make().String(), messageID: m.ID, convID: m.ConversationID,
		text: m.Content, attachmentIDs: m.Attachments, accepted: true, approvedDestination: destination,
	}
	r.queue = append(r.queue, item)
	title := strings.TrimSpace(m.Content)
	if len(title) > 60 {
		title = strings.ToValidUTF8(title[:60], "")
	}
	_ = r.db.TouchConversation(ctx, m.ConversationID, title)
	return SubmissionReceipt{MessageID: m.ID, CreatedAt: m.CreatedAt}, item, r.queuePositionLocked(item.convID), nil
}

type QueueInfo struct {
	ID        string `json:"id"`
	ConvID    string `json:"convId"`
	Text      string `json:"text"`
	Position  int    `json:"position"`
	MessageID string `json:"messageId,omitempty"`
	State     string `json:"state,omitempty"`
}

func (it queuedTurn) info(position int) QueueInfo {
	return QueueInfo{ID: it.id, ConvID: it.convID, Text: it.text, Position: position, MessageID: it.messageID}
}

// emitQueue memberi tahu UI perubahan antrean. Event opsional: tanpa
// emitter (unit test) diam saja.
func (r *Runtime) emitQueue(info QueueInfo) {
	if r.emit == nil {
		return
	}
	r.emit.Emit("chat:queue", info)
}

// enqueue menaruh satu giliran di antrean lalu memastikan ada yang
// menguras. Pesan user ditulis ke riwayat lebih dulu supaya antrean
// yang belum dijalankan tetap terlihat di percakapan.
func (r *Runtime) enqueue(ctx context.Context, convID, text string, attachmentIDs []string) error {
	r.queueMu.Lock()
	if err := r.turnAdmissionErrorLocked(convID); err != nil {
		r.queueMu.Unlock()
		return err
	}
	msgID, err := r.persistUserMessageWithState(ctx, convID, text, attachmentIDs, "queued")
	if err != nil {
		r.queueMu.Unlock()
		return err
	}
	item := queuedTurn{
		id: "q_" + ulid.Make().String(), messageID: msgID, convID: convID,
		text: text, attachmentIDs: attachmentIDs,
	}
	r.queue = append(r.queue, item)
	position := r.queuePositionLocked(convID)
	r.queueMu.Unlock()
	r.publishSubmission(item, position)
	return nil
}

// An item becomes eligible after the UI has been told it was accepted.
func (r *Runtime) publishSubmission(item queuedTurn, position int) {
	r.emitQueue(item.info(position))
	r.queueMu.Lock()
	for i := range r.queue {
		if r.queue[i].id == item.id {
			r.queue[i].ready = true
			break
		}
	}
	r.queueMu.Unlock()
	r.dispatchQueued()
}

func (r *Runtime) queuePositionLocked(convID string) int {
	position := 0
	for _, it := range r.queue {
		if it.convID == convID && it.resume == nil {
			position++
		}
	}
	return position
}

func (r *Runtime) runQueued(ctx context.Context, item queuedTurn) {
	if item.resume != nil {
		r.executeGateResume(ctx, item.convID, *item.resume)
		return
	}
	dequeued := item.info(0)
	dequeued.State = "started"
	r.emitQueue(dequeued)
	err := r.db.SetSubmissionState(ctx, item.messageID, "started")
	if err == nil {
		if item.approvedDestination != nil {
			ctx = context.WithValue(ctx, approvedDestinationKey{}, *item.approvedDestination)
		}
		err = r.sendLocked(ctx, item.convID, item.text, item.attachmentIDs, item.messageID, store.RunTriggerUserMessage, "")
	}
	if err != nil {
		r.log.Warn("agent: queued turn failed", "conv", item.convID, "err", err)
		_ = r.db.SetSubmissionState(context.WithoutCancel(ctx), item.messageID, "failed")
		r.emitDone(donePayload{
			ConvID: item.convID, UserMessageID: item.messageID,
			Reason: "error", Kind: "preparation", Error: "Could not prepare the turn. Try this message again.",
		})
	}
}

// Queue mengembalikan salinan antrean. UI memakainya untuk menyusun
// ulang tampilan setelah reload, saat event chat:queue yang sudah
// terjadi tidak akan diulang.
func (r *Runtime) Queue() []QueueInfo {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	out := make([]QueueInfo, 0, len(r.queue))
	positions := make(map[string]int)
	for _, it := range r.queue {
		if it.resume == nil {
			positions[it.convID]++
			out = append(out, it.info(positions[it.convID]))
		}
	}
	return out
}

// QueueRemove membatalkan satu giliran antrean. Pesan user-nya sudah
// tersimpan di riwayat sejak antrean dibuat, jadi pembatalan juga
// menghapus pesannya — kalau tidak, percakapan akan menyimpan pesan yang
// sudah dibatalkan user dan tidak akan pernah dibalas.
func (r *Runtime) QueueRemove(ctx context.Context, id string) bool {
	r.queueMu.Lock()
	idx := -1
	for i, it := range r.queue {
		if it.id != "" && it.id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		r.queueMu.Unlock()
		return false
	}
	item := r.queue[idx]
	var err error
	if item.accepted {
		err = r.db.SetSubmissionState(ctx, item.messageID, "canceled")
	} else {
		err = r.db.DeleteMessage(ctx, item.messageID)
	}
	if err != nil {
		r.queueMu.Unlock()
		r.log.Warn("agent: cancel queued message", "err", err)
		return false
	}
	r.queue = append(r.queue[:idx:idx], r.queue[idx+1:]...)
	r.queueMu.Unlock()
	outcome := item.info(0)
	outcome.State = "canceled"
	r.emitQueue(outcome)
	r.dispatchQueued()
	return true
}

// QueueDropConversation membuang antrean milik satu percakapan — dipakai
// saat percakapan dihapus, supaya giliran tertunda tidak menyala lagi
// untuk percakapan yang sudah tidak ada.
func (r *Runtime) QueueDropConversation(ctx context.Context, convID string) int {
	var dropped []queuedTurn
	r.queueMu.Lock()
	keep := r.queue[:0]
	for _, it := range r.queue {
		if it.convID == convID {
			dropped = append(dropped, it)
			continue
		}
		keep = append(keep, it)
	}
	r.queue = keep
	r.queueMu.Unlock()
	for _, it := range dropped {
		if it.resume != nil {
			continue
		}
		if err := r.db.DeleteMessage(ctx, it.messageID); err != nil {
			r.log.Warn("agent: delete dropped queued message", "err", err)
		}
		r.emitQueue(QueueInfo{ID: it.id, ConvID: it.convID, Position: 0})
	}
	return len(dropped)
}

// approvedDestinationKey belongs only to the initiating submission. A retry
// is a new user decision and resolves the provider again.
type approvedDestinationKey struct{}

func matchesApprovedDestination(ctx context.Context, client *llm.Client) bool {
	destination, bound := ctx.Value(approvedDestinationKey{}).(string)
	return !bound || client.Destination() == destination
}
