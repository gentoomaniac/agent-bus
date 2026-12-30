package monitor

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/adapter"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/envelope"
)

// "Waiting on" (docs/design/pending-and-reminders.md): the request, question, feature request and
// bug report that name an agent, by ID or as a DM, and that it has not answered. An ack does not
// clear one, but marks it "on it". The index derives it from the messages it holds; nothing here
// reads the stream except the titles of the few items a client opens.

// maxWaitingItems caps the list a client gets for one agent.
const maxWaitingItems = 20

// maxTitleRunes caps a title in the waiting list: it is a peer's text, shown in one line.
const maxTitleRunes = 120

// ErrUnknownAgent is returned for an agent the registry does not list.
var ErrUnknownAgent = errors.New("unknown agent")

// replyKey is the reply one agent sent to one message.
type replyKey struct {
	to   [16]byte
	from uint32
}

const (
	replyAck    uint8 = 1
	replyAnswer uint8 = 2
)

// replyRows counts the rows that back one replyKey, by strength. An ack and an answer share the
// key and the strongest wins, so dropping one row must not drop the key while another backs it.
type replyRows struct {
	acks, answers uint32
}

// strongest is the reply the key stands for, 0 when no row backs it.
func (rows replyRows) strongest() uint8 {
	switch {
	case rows.answers > 0:
		return replyAnswer
	case rows.acks > 0:
		return replyAck
	}
	return 0
}

// replyCode says whether the row is the ack or the answer to a message, and 0 for any other. Only
// a verified row counts, so a forged answer clears nothing. track counts only verified rows, so
// forget must too: an unverified row that shared the key would otherwise take away the count of a
// verified one.
func (index *index) replyCode(entry row) uint8 {
	if entry.replyTo == [16]byte{} || verifications[entry.status] != Verified {
		return 0
	}
	switch index.names.str(entry.kind) {
	case "answer":
		return replyAnswer
	case "ack":
		return replyAck
	}
	return 0
}

// track feeds what "waiting on" and "last contact" are derived from. It is called once for each
// row, in any order: an answer may come before its request, because the two travel on the
// subjects of two agents.
func (index *index) track(entry row) {
	if verifications[entry.status] != Verified {
		return
	}
	if entry.time != 0 {
		index.lastSent[entry.from] = max(index.lastSent[entry.from], entry.time)
	}
	if code := index.replyCode(entry); code != 0 {
		key := replyKey{entry.replyTo, entry.from}
		rows := index.replies[key]
		if code == replyAnswer {
			rows.answers++
		} else {
			rows.acks++
		}
		index.replies[key] = rows
		return
	}
	if entry.id == [16]byte{} || !slices.Contains(envelope.ResponseBearingTypes, index.names.str(entry.kind)) {
		return
	}
	for _, target := range index.names.pool[entry.targetsAt : entry.targetsAt+uint32(entry.targetsN)] {
		if index.names.str(target) != envelope.TargetAll && target != entry.from {
			index.asked[target] = append(index.asked[target], entry.id)
		}
	}
}

// waitingItem is a request the agent has not answered.
type waitingItem struct {
	message Message // as the index describes it: no title
	acked   bool
	stale   bool
}

// waitingOn lists what the agent has not answered: the open ones oldest first, since the oldest
// has waited longest, then the stale ones newest first. It drops from the agent's list the
// requests answered or gone since the last look, so the list holds the open ones, and a look
// costs as much as there are those.
func (index *index) waitingOn(agent string, now time.Time) []waitingItem {
	id, known := index.names.ids[agent]
	if !known {
		return nil
	}
	var items []waitingItem
	open := index.asked[id][:0]
	for _, ask := range index.asked[id] {
		at, found := index.byID[ask]
		if !found {
			continue
		}
		entry, found := index.find(at.channel, at.sequence)
		reply := index.replies[replyKey{ask, id}].strongest()
		if !found || reply == replyAnswer {
			continue
		}
		open = append(open, ask)
		items = append(items, waitingItem{
			message: index.describe(at.channel, entry), acked: reply == replyAck,
			stale: now.Sub(time.Unix(0, entry.time)) > adapter.StaleAfter,
		})
	}
	if len(open) == 0 {
		delete(index.asked, id)
	} else {
		index.asked[id] = open
	}
	slices.SortFunc(items, func(a, b waitingItem) int {
		switch {
		case a.stale != b.stale && a.stale:
			return 1
		case a.stale != b.stale:
			return -1
		case a.stale:
			return b.message.Time.Compare(a.message.Time)
		}
		return a.message.Time.Compare(b.message.Time)
	})
	return items
}

// Waiting counts what an agent has not answered, on its presence entry. The list is served apart
// (WaitingOn), since the titles come from the bodies.
type Waiting struct {
	Count  int       `json:"count"`           // not older than a day
	Acked  int       `json:"acked,omitempty"` // of those, acknowledged ("on it")
	Oldest time.Time `json:"oldest,omitzero"` // of those, the time of the oldest
	Stale  int       `json:"stale,omitempty"` // older than a day, not in Count
}

// LastContact is when the agent last made itself known: its last heartbeat and the last message it
// sent that the monitor could verify.
type LastContact struct {
	Heartbeat time.Time `json:"heartbeat,omitzero"`
	Message   time.Time `json:"message,omitzero"`
}

// waitingCount is waitingOn reduced to the figures of the presence entry. It describes and sorts
// nothing, so it allocates nothing per ask: it runs on every heartbeat and presence poll.
func (index *index) waitingCount(agent string, now time.Time) (summary Waiting) {
	id, known := index.names.ids[agent]
	if !known {
		return summary
	}
	open := index.asked[id][:0]
	for _, ask := range index.asked[id] {
		at, found := index.byID[ask]
		if !found {
			continue
		}
		entry, found := index.find(at.channel, at.sequence)
		reply := index.replies[replyKey{ask, id}].strongest()
		if !found || reply == replyAnswer {
			continue
		}
		open = append(open, ask)
		sent := time.Unix(0, entry.time)
		switch {
		case now.Sub(sent) > adapter.StaleAfter:
			summary.Stale++
		default:
			summary.Count++
			if reply == replyAck {
				summary.Acked++
			}
			if summary.Oldest.IsZero() || sent.Before(summary.Oldest) {
				summary.Oldest = sent.UTC()
			}
		}
	}
	if len(open) == 0 {
		delete(index.asked, id)
	} else {
		index.asked[id] = open
	}
	return summary
}

// waitingSummary counts the agent's open requests; nil when it has none.
func (monitor *Monitor) waitingSummary(agent string, now time.Time) *Waiting {
	monitor.mu.Lock()
	summary := monitor.index.waitingCount(agent, now)
	monitor.mu.Unlock()
	if summary == (Waiting{}) {
		return nil
	}
	return &summary
}

// lastContact is nil when neither time is known.
func (monitor *Monitor) lastContact(agent string, heartbeat time.Time) *LastContact {
	contact := LastContact{Heartbeat: heartbeat}
	monitor.mu.Lock()
	if id, known := monitor.index.names.ids[agent]; known {
		if sent := monitor.index.lastSent[id]; sent != 0 {
			contact.Message = time.Unix(0, sent).UTC()
		}
	}
	monitor.mu.Unlock()
	if contact == (LastContact{}) {
		return nil
	}
	return &contact
}

// WaitingItem is one request an agent has not answered. Channel and Sequence open it.
type WaitingItem struct {
	ID       string    `json:"id"`
	Channel  string    `json:"channel"`
	Sequence uint64    `json:"sequence"`
	From     string    `json:"from"`
	Type     string    `json:"type"`
	Title    string    `json:"title,omitempty"`
	Time     time.Time `json:"time"`
	Acked    bool      `json:"acked,omitempty"`
	Stale    bool      `json:"stale,omitempty"`
}

// WaitingList is what an agent has not answered: at most maxWaitingItems, the open ones before the
// stale ones, and how many more there are.
type WaitingList struct {
	Agent string        `json:"agent"`
	Items []WaitingItem `json:"items"`
	More  int           `json:"more,omitempty"`
}

// WaitingOn lists what the agent has not answered, with the titles read from the bodies of the
// items it returns. An agent the registry does not list gets ErrUnknownAgent.
func (monitor *Monitor) WaitingOn(ctx context.Context, agent string) (WaitingList, error) {
	if !slices.ContainsFunc(monitor.registry.agents(), func(listed Agent) bool { return listed.ID == agent }) {
		return WaitingList{}, ErrUnknownAgent
	}
	monitor.mu.Lock()
	items := monitor.index.waitingOn(agent, time.Now())
	monitor.mu.Unlock()
	list := WaitingList{Agent: agent, Items: []WaitingItem{}, More: max(0, len(items)-maxWaitingItems)}
	items = items[:min(len(items), maxWaitingItems)]

	described := make([]Message, len(items))
	bySequence := map[uint64]waitingItem{}
	for i, item := range items {
		described[i] = item.message
		bySequence[item.message.Sequence] = item
	}
	withTitles, err := monitor.withBodies(ctx, described, true)
	if err != nil {
		return WaitingList{}, err
	}
	for _, message := range withTitles {
		item := bySequence[message.Sequence]
		list.Items = append(list.Items, WaitingItem{
			ID: message.ID, Channel: message.Channel, Sequence: message.Sequence, From: message.From, Type: message.Type,
			Title: cleanTitle(message.Title), Time: message.Time, Acked: item.acked, Stale: item.stale,
		})
	}
	return list, nil
}

// cleanTitle makes a peer's title one line of printable text of bounded length.
func cleanTitle(title string) string {
	title = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, title)
	runes := []rune(strings.Join(strings.Fields(title), " "))
	if len(runes) > maxTitleRunes {
		return string(runes[:maxTitleRunes-1]) + "…"
	}
	return string(runes)
}
