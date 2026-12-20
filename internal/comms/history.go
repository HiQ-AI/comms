package comms

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

func (w *worker) since() string {
	return first(w.st.str("backfill_since"), w.last, w.spec.Created, time.Now().In(w.spec.zone()).Format(layout))
}
func (w *worker) mark() { w.mu.Lock(); defer w.mu.Unlock(); w.markLocked() }
func (w *worker) markLocked() {
	if w.spec.all() {
		w.generation++
		w.save(object{"backfill_since": w.since()})
	}
}
func (w *worker) refill() { w.fills.Add(1); go func() { defer w.fills.Done(); w.backfill() }() }
func (w *worker) backfill() {
	w.mu.Lock()
	since, generation := w.since(), w.generation
	w.mu.Unlock()
	zone := w.spec.zone()
	start, e := time.ParseInLocation(layout, since, zone)
	if e != nil {
		w.fail(e)
		return
	}
	start = start.Add(-120 * time.Second)
	floor := time.Now().In(zone).Truncate(time.Second).Add(-72 * time.Hour)
	if start.Before(floor) {
		start = floor
		if w.spec.all() {
			w.update(object{"backfill_gap_before": floor.Format(layout)})
		}
	}
	var messages []object
	var complete bool
	for _, delay := range []time.Duration{0, 10, 30, 60} {
		if delay > 0 {
			pause(w.ctx, delay*time.Second)
		}
		if w.ctx.Err() != nil {
			return
		}
		w.gate.Lock()
		messages, complete, e = w.fetch(start)
		w.gate.Unlock()
		if w.ctx.Err() != nil {
			return
		}
		if e == nil {
			break
		}
		w.fail(fmt.Errorf("backfill failed: %w", e))
	}
	if e != nil {
		return
	}
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].str("createTime") < messages[j].str("createTime") })
	added := 0
	for _, m := range messages {
		if m.str("messageId") == "" {
			continue
		}
		ok, e := w.add(object{"message_id": m["messageId"], "conversation_id": m["conversationId"], "sender": m["sender"], "sender_id": m["senderId"], "time": m["createTime"], "content": m["text"], "source": "backfill"})
		if e != nil {
			w.fail(e)
			return
		}
		if ok {
			added++
		}
	}
	if !complete {
		w.fail(errors.New("backfill reported incomplete result"))
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if complete && w.spec.all() && generation == w.generation {
		w.st["backfill_since"] = nil
	}
	w.save(object{"last_backfill": now(), "last_backfill_added": added})
}
func (w *worker) fetch(start time.Time) ([]object, bool, error) {
	if w.spec.all() {
		return w.fetchAll(start)
	}
	args := []string{"chat", "+search-msg"}
	switch w.spec.Kind {
	case "group":
		args = []string{"chat", "+chat-messages", "--group", fmt.Sprint(w.spec.ID), "--start", start.Format(layout)}
	case "sender":
		args = append(args, "--senders", fmt.Sprint(w.spec.ID))
	default:
		args = append(args, "--at-me")
	}
	if w.spec.Kind != "group" {
		args = append(args, "--start", start.Format("2006-01-02T15:04:05-07:00"))
	}
	r, e := w.query(w.ctx, append(args, "--order", "asc", "--page-all")...)
	return r.rows("messages"), r["complete"] != false && r["truncated"] != true, e
}
func (w *worker) fetchAll(start time.Time) ([]object, bool, error) {
	end := time.Now().In(w.spec.zone()).Format(layout)
	seen := map[string]bool{}
	cursor := "0"
	var messages []object
	invalid := errors.New("invalid cross-conversation history")
	for cursor != "" && !seen[cursor] {
		seen[cursor] = true
		r, e := w.query(w.ctx, "chat", "message", "list-all", "--start", start.Format(layout), "--end", end, "--page-all", "--no-reactions", "--cursor", cursor)
		if e != nil {
			return nil, false, e
		}
		result, p := r.child("result"), r.child("paging")
		convs, ok := result["conversationMessagesList"].([]any)
		if r["success"] != true || !ok || p == nil {
			return nil, false, invalid
		}
		for _, item := range convs {
			conv, _ := item.(map[string]any)
			single, ok := conv["singleChat"].(bool)
			if !ok {
				return nil, false, invalid
			}
			if single != (w.spec.Kind == "all-direct") {
				continue
			}
			cid, _ := conv["openConversationId"].(string)
			items, ok := conv["messages"].([]any)
			if cid == "" || !ok {
				return nil, false, invalid
			}
			for _, raw := range items {
				m, _ := raw.(map[string]any)
				if _, e := time.Parse(layout, object(m).str("createTime")); e != nil || object(m).str("messageId") == "" {
					return nil, false, invalid
				}
				m["conversationId"], m["senderId"] = cid, m["senderOpenDingTalkId"]
				messages = append(messages, m)
			}
		}
		if result["hasMore"] != true || p["hasMore"] != true {
			return messages, result["hasMore"] == false && p["hasMore"] == false && p["requestSatisfied"] == true && p["sourceExhausted"] == true && p["truncated"] == false, nil
		}
		cursor = result.str("nextCursor")
	}
	return nil, false, errors.New("history cursor did not advance")
}
