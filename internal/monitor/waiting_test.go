package monitor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/adapter"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/envelope"
)

const (
	boss   = "boss@alice"
	worker = "worker@bob"
	other  = "other@carol"
)

var epoch = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// sequence numbers the test messages; every test starts a new index, so one counter is enough.
var sequence uint64

// say makes a verified message sent at the time, with an envelope ID made from it.
func say(from, kind string, at time.Time, targets ...string) Message {
	sequence++
	channel := "general"
	if len(targets) == 1 && targets[0] != envelope.TargetAll {
		pair := []string{from, targets[0]}
		channel = "dm:" + min(pair[0], pair[1]) + ":" + max(pair[0], pair[1])
	}
	return Message{Sequence: sequence, Channel: channel, Status: Verified, ID: envelope.NewID(at), From: from, Type: kind, Targets: targets, Time: at}
}

func replyTo(message Message, to Message) Message {
	message.ReplyTo = &to.ID
	return message
}

func waitingIDs(index *index, agent string, now time.Time) (ids []string) {
	for _, item := range index.waitingOn(agent, now) {
		ids = append(ids, item.message.ID)
	}
	return ids
}

func indexOf(messages ...Message) *index {
	index := newIndex()
	for _, message := range messages {
		index.add(message)
	}
	return index
}

func TestARequestWaitsUntilItsTargetAnswers(t *testing.T) {
	now := epoch.Add(time.Hour)
	request := say(boss, "request", epoch, worker)
	answer := replyTo(say(worker, "answer", epoch.Add(time.Minute), boss), request)

	if got := waitingIDs(indexOf(request), worker, now); len(got) != 1 || got[0] != request.ID {
		t.Errorf("a request: waiting %v, want it", got)
	}
	if got := waitingIDs(indexOf(request, answer), worker, now); len(got) != 0 {
		t.Errorf("answered: waiting %v, want nothing", got)
	}
	if got := waitingIDs(indexOf(answer, request), worker, now); len(got) != 0 {
		t.Errorf("the answer indexed before the request: waiting %v, want nothing", got)
	}
}

func TestAnAckMarksItOnItButDoesNotClearIt(t *testing.T) {
	request := say(boss, "question", epoch, worker)
	ack := replyTo(say(worker, "ack", epoch.Add(time.Minute), boss), request)
	items := indexOf(request, ack).waitingOn(worker, epoch.Add(time.Hour))
	if len(items) != 1 || !items[0].acked {
		t.Errorf("acked request: %+v, want it, acked", items)
	}
	answer := replyTo(say(worker, "answer", epoch.Add(time.Hour), boss), request)
	if items := indexOf(answer, ack, request).waitingOn(worker, epoch.Add(2*time.Hour)); len(items) != 0 {
		t.Errorf("acked, then answered: %+v, want nothing", items)
	}
}

func TestOnlyTheTargetsAnswerClearsIt(t *testing.T) {
	request := say(boss, "request", epoch, worker, other)
	byOther := replyTo(say(other, "answer", epoch.Add(time.Minute), boss), request)
	index := indexOf(request, byOther)
	if got := waitingIDs(index, worker, epoch.Add(time.Hour)); len(got) != 1 {
		t.Errorf("answered by another target: %v, want it still waiting on %s", got, worker)
	}
	if got := waitingIDs(index, other, epoch.Add(time.Hour)); len(got) != 0 {
		t.Errorf("%s answered: waiting %v", other, got)
	}
}

func TestAnUnverifiedAnswerClearsNothing(t *testing.T) {
	request := say(boss, "request", epoch, worker)
	forged := replyTo(say(worker, "answer", epoch.Add(time.Minute), boss), request)
	forged.Status = Rejected
	if got := waitingIDs(indexOf(request, forged), worker, epoch.Add(time.Hour)); len(got) != 1 {
		t.Errorf("a rejected answer: waiting %v, want the request", got)
	}
	forgedAsk := say(boss, "request", epoch, worker)
	forgedAsk.Status = UnknownSender
	if got := waitingIDs(indexOf(forgedAsk), worker, epoch.Add(time.Hour)); len(got) != 0 {
		t.Errorf("a request from an unverified sender: waiting %v, want nothing", got)
	}
}

func TestOnlyResponseBearingMessagesNamingTheAgentWait(t *testing.T) {
	index := indexOf(
		say(boss, "request", epoch, envelope.TargetAll),
		say(boss, "message", epoch, worker),
		say(boss, "status", epoch, worker),
		say(boss, "feedback", epoch, worker),
		say(worker, "request", epoch, worker), // to itself
		say(boss, "bug_report", epoch, worker),
		say(boss, "feature_request", epoch, worker),
		say(boss, "question", epoch, worker),
		say(boss, "request", epoch, other), // another agent's
	)
	items := index.waitingOn(worker, epoch.Add(time.Hour))
	var kinds []string
	for _, item := range items {
		kinds = append(kinds, item.message.Type)
	}
	if got := strings.Join(kinds, " "); got != "bug_report feature_request question" {
		t.Errorf("waiting on %s: %q, want the bug report, feature request and question", worker, got)
	}
}

func TestARequestToEveryoneWaitsOnNoOne(t *testing.T) {
	index := indexOf(say(boss, "request", epoch, envelope.TargetAll))
	for _, agent := range []string{worker, other, envelope.TargetAll} {
		if got := waitingIDs(index, agent, epoch.Add(time.Hour)); len(got) != 0 {
			t.Errorf("%s waits on %v", agent, got)
		}
	}
	if len(index.asked) != 0 {
		t.Errorf("a request to @all is kept in %d lists", len(index.asked))
	}
}

func TestADirectMessageRequestWaits(t *testing.T) {
	request := say(boss, "request", epoch, worker)
	if request.Channel != "dm:boss@alice:worker@bob" {
		t.Fatalf("test setup: channel %s", request.Channel)
	}
	if got := waitingIDs(indexOf(request), worker, epoch.Add(time.Hour)); len(got) != 1 {
		t.Errorf("a DM request: waiting %v", got)
	}
}

func TestOldRequestsAreStaleAndListedAfterTheOpenOnes(t *testing.T) {
	now := epoch.Add(5 * 24 * time.Hour)
	oldest := say(boss, "request", epoch, worker)
	older := say(boss, "request", epoch.Add(time.Hour), worker)
	justInside := say(boss, "request", now.Add(-adapter.StaleAfter+time.Minute), worker)
	fresh := say(boss, "request", now.Add(-time.Hour), worker)
	items := indexOf(older, fresh, oldest, justInside).waitingOn(worker, now)
	want := []struct {
		id    string
		stale bool
	}{{justInside.ID, false}, {fresh.ID, false}, {older.ID, true}, {oldest.ID, true}}
	if len(items) != len(want) {
		t.Fatalf("%d items, want %d", len(items), len(want))
	}
	for i, item := range items {
		if item.message.ID != want[i].id || item.stale != want[i].stale {
			t.Errorf("item %d: %s stale=%v, want %s stale=%v", i, item.message.ID, item.stale, want[i].id, want[i].stale)
		}
	}
}

func TestARemovedRequestStopsWaiting(t *testing.T) {
	request := say(boss, "request", epoch, worker)
	index := indexOf(request)
	index.remove(request.Channel, request.Sequence)
	if got := waitingIDs(index, worker, epoch.Add(time.Hour)); len(got) != 0 {
		t.Errorf("after removal: %v", got)
	}
	if len(index.asked[index.names.ids[worker]]) != 0 {
		t.Errorf("the agent's list still holds the removed request")
	}
}

func TestAnAnsweredRequestLeavesTheAgentsList(t *testing.T) {
	request := say(boss, "request", epoch, worker)
	index := indexOf(request, replyTo(say(worker, "answer", epoch.Add(time.Minute), boss), request))
	index.waitingOn(worker, epoch.Add(time.Hour))
	if len(index.asked) != 0 {
		t.Errorf("lists kept after the look: %v", index.asked)
	}
}

func TestLastContactIsTheNewestVerifiedMessageTheAgentSent(t *testing.T) {
	forged := say(worker, "message", epoch.Add(10*time.Hour), boss)
	forged.Status = Rejected
	index := indexOf(say(worker, "message", epoch.Add(time.Hour), boss), say(worker, "message", epoch, boss), forged)
	if got := index.lastSent[index.names.ids[worker]]; got != epoch.Add(time.Hour).UnixNano() {
		t.Errorf("last sent %v, want %v", time.Unix(0, got).UTC(), epoch.Add(time.Hour))
	}
}

func TestTheRowsKeepTheReplyAcrossARestart(t *testing.T) {
	request := say(boss, "request", epoch, worker)
	answer := replyTo(say(worker, "answer", epoch.Add(time.Minute), boss), request)
	open := say(boss, "question", epoch, worker)
	path := filepath.Join(t.TempDir(), "index.sqlite")

	written, _ := openStore(path, failOnError(t))
	for _, message := range []Message{request, answer, open} {
		written.enqueue(message)
	}
	written.close()

	_, loaded := openStore(path, failOnError(t))
	if got := waitingIDs(loaded, worker, epoch.Add(time.Hour)); len(got) != 1 || got[0] != open.ID {
		t.Errorf("after a restart: waiting %v, want only %s", got, open.ID)
	}
	if loaded.lastSent[loaded.names.ids[worker]] != answer.Time.UnixNano() {
		t.Error("the last message did not survive the restart")
	}
}

// waitingMonitor follows a fake bus with two registered agents, which the waiting list wants known.
func waitingMonitor(t *testing.T) *Monitor {
	t.Helper()
	fake := newFakeBus(t, newTestAgent(boss), newTestAgent(worker))
	monitor := runMonitor(t, fake)
	for deadline := time.Now().Add(5 * time.Second); len(monitor.Agents()) < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the monitor never listed the agents")
		}
	}
	return monitor
}

func TestThePresenceEntryCountsWhatTheAgentIsWaitingOn(t *testing.T) {
	monitor := waitingMonitor(t)
	now := time.Now().UTC()
	old := say(boss, "request", now.Add(-3*24*time.Hour), worker)
	first := say(boss, "request", now.Add(-2*time.Hour), worker)
	second := say(boss, "question", now.Add(-time.Hour), worker)
	for _, message := range []Message{old, first, second, replyTo(say(worker, "ack", now.Add(-30*time.Minute), boss), second)} {
		monitor.add(message)
	}

	var entry Presence
	for _, candidate := range monitor.Presences() {
		if candidate.Agent == worker {
			entry = candidate
		}
	}
	want := Waiting{Count: 2, Acked: 1, Oldest: first.Time, Stale: 1}
	if entry.Waiting == nil || *entry.Waiting != want {
		t.Errorf("waiting %+v, want %+v", entry.Waiting, want)
	}
	if entry.LastContact == nil || !entry.LastContact.Message.Equal(now.Add(-30*time.Minute)) {
		t.Errorf("last contact %+v, want the ack's time", entry.LastContact)
	}
	for _, candidate := range monitor.Presences() {
		if candidate.Agent == boss && candidate.Waiting != nil {
			t.Errorf("%s waits on nothing, shows %+v", boss, candidate.Waiting)
		}
	}
}

func TestTheWaitingListHasTitlesTrimmedAndCapped(t *testing.T) {
	monitor := waitingMonitor(t)
	now := time.Now().UTC()
	for i := range maxWaitingItems + 3 {
		message := say(boss, "request", now.Add(-time.Duration(i+1)*time.Minute), worker)
		message.Title = fmt.Sprintf("job %d", i)
		if i == 5 {
			message.Title = "evil‮\n\x1b[2Jtitle " + strings.Repeat("x", 500)
		}
		monitor.add(message)
	}
	list, err := monitor.WaitingOn(context.Background(), worker)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != maxWaitingItems || list.More != 3 {
		t.Fatalf("%d items and %d more, want %d and 3", len(list.Items), list.More, maxWaitingItems)
	}
	if list.Items[0].Title != "job 22" || list.Items[0].From != boss || list.Items[0].Type != "request" {
		t.Errorf("first (oldest) item %+v", list.Items[0])
	}
	cleaned := list.Items[maxWaitingItems+2-5].Title // job 5: job 22 is first
	if strings.ContainsAny(cleaned, "‮\n\x1b") || !strings.HasPrefix(cleaned, "evil [2Jtitle xxx") || len([]rune(cleaned)) != maxTitleRunes {
		t.Errorf("title %q, want it cleaned and cut to %d runes", cleaned, maxTitleRunes)
	}
	if _, err := monitor.WaitingOn(context.Background(), "nobody@nowhere"); err != ErrUnknownAgent {
		t.Errorf("unknown agent: %v", err)
	}
}

func TestTheWaitingEndpointAndThePresenceEntryAnswerInJSON(t *testing.T) {
	monitor := waitingMonitor(t)
	request := say(boss, "request", time.Now().Add(-time.Hour).UTC(), worker)
	request.Title = "Review <b>this</b>"
	monitor.add(request)
	server := serve(monitor)
	defer server.Close()

	var list map[string]any
	if response := getJSON(t, server, "/api/v1/waiting?agent="+worker, &list); response.StatusCode != 200 {
		t.Fatalf("status %d", response.StatusCode)
	}
	items, _ := list["items"].([]any)
	if list["agent"] != worker || len(items) != 1 {
		t.Fatalf("list %v", list)
	}
	item := items[0].(map[string]any)
	if item["id"] != request.ID || item["from"] != boss || item["type"] != "request" || item["title"] != "Review <b>this</b>" || item["channel"] != request.Channel || item["time"] == nil {
		t.Errorf("item %v", item)
	}
	if _, acked := item["acked"]; acked {
		t.Errorf("an unacked item carries acked: %v", item)
	}

	var views []map[string]any
	getJSON(t, server, "/api/v1/presence", &views)
	for _, view := range views {
		if view["agent"] == worker {
			waiting, _ := view["waiting"].(map[string]any)
			if waiting["count"] != float64(1) {
				t.Errorf("presence entry %v", view)
			}
		}
	}

	if response := getJSON(t, server, "/api/v1/waiting?agent=nobody@nowhere", &list); response.StatusCode != 404 {
		t.Errorf("unknown agent: status %d", response.StatusCode)
	}
}

// twoReplies makes a request to the worker with an ack and an answer from it.
func twoReplies() (request, ack, answer Message) {
	request = say(boss, "request", epoch, worker)
	ack = replyTo(say(worker, "ack", epoch.Add(time.Minute), boss), request)
	answer = replyTo(say(worker, "answer", epoch.Add(2*time.Minute), boss), request)
	return request, ack, answer
}

func TestRemovingTheAckKeepsTheAnswersClearing(t *testing.T) {
	request, ack, answer := twoReplies()
	index := indexOf(request, ack, answer)
	index.remove(ack.Channel, ack.Sequence)
	if got := waitingIDs(index, worker, epoch.Add(time.Hour)); len(got) != 0 {
		t.Errorf("answered request waits again: %v", got)
	}
}

func TestRemovingTheAnswerLeavesItOnItIfAnAckRemains(t *testing.T) {
	request, ack, answer := twoReplies()
	index := indexOf(request, ack, answer)
	index.remove(answer.Channel, answer.Sequence)
	got := index.waitingOn(worker, epoch.Add(time.Hour))
	if len(got) != 1 || !got[0].acked {
		t.Errorf("after removing the answer: %v, want the request on it", got)
	}
}

func TestRemovingTheOnlyReplyOpensTheRequestAgain(t *testing.T) {
	request, _, answer := twoReplies()
	index := indexOf(request, answer)
	index.remove(answer.Channel, answer.Sequence)
	got := index.waitingOn(worker, epoch.Add(time.Hour))
	if len(got) != 1 || got[0].acked {
		t.Errorf("after removing the only reply: %v, want the request open", got)
	}
	if len(index.replies) != 0 {
		t.Errorf("reply keys kept: %v", index.replies)
	}
}

func TestRetentionDroppingTheAckKeepsTheAnswersClearing(t *testing.T) {
	request, ack, answer := twoReplies()
	index := indexOf(request, ack, answer)
	index.dropBelow(answer.Sequence) // the request and the ack go; the answer stays
	if len(index.replies) != 1 {
		t.Errorf("reply keys: %v, want the answer's", index.replies)
	}
}

func TestAnUnverifiedReplyNeverDeletesAVerifiedKey(t *testing.T) {
	request, _, answer := twoReplies()
	forged := replyTo(say(worker, "answer", epoch.Add(3*time.Minute), boss), request)
	forged.Status = Rejected
	index := indexOf(request, answer, forged)
	index.remove(forged.Channel, forged.Sequence)
	if got := waitingIDs(index, worker, epoch.Add(time.Hour)); len(got) != 0 {
		t.Errorf("removing a forged row reopened the request: %v", got)
	}
}

// mixedAsks makes the worker wait on open, acked, answered and stale requests.
func mixedAsks() (*index, time.Time) {
	var messages []Message
	for i := range 50 {
		at := epoch.Add(time.Duration(i) * time.Minute)
		request := say(boss, "request", at, worker)
		messages = append(messages, request)
		switch i % 4 {
		case 1:
			messages = append(messages, replyTo(say(worker, "ack", at.Add(time.Second), boss), request))
		case 2:
			messages = append(messages, replyTo(say(worker, "answer", at.Add(time.Second), boss), request))
		}
	}
	old := say(boss, "request", epoch.Add(-48*time.Hour), worker)
	return indexOf(append(messages, old)...), epoch.Add(time.Hour)
}

func TestTheCountAgreesWithTheListAndAllocatesNothingPerAsk(t *testing.T) {
	index, now := mixedAsks()
	var want Waiting
	for _, item := range index.waitingOn(worker, now) {
		if item.stale {
			want.Stale++
			continue
		}
		if want.Count == 0 {
			want.Oldest = item.message.Time
		}
		want.Count++
		if item.acked {
			want.Acked++
		}
	}
	if got := index.waitingCount(worker, now); got != want || want.Count == 0 || want.Acked == 0 || want.Stale == 0 {
		t.Errorf("count %+v, want %+v (with every figure set)", got, want)
	}
	if allocs := testing.AllocsPerRun(20, func() { index.waitingCount(worker, now) }); allocs != 0 {
		t.Errorf("waitingCount allocates %v times per run, want 0", allocs)
	}
}
