package main

import (
	"context"
	"testing"
	"time"

	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/adapter"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/codexwake"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/envelope"
	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/presence"
)

type oneMail struct{}

func (oneMail) PeekNewMail() ([]adapter.Message, int, error) {
	return []adapter.Message{{Envelope: envelope.Envelope{ID: "m1", From: "bob@alice"}}}, 1, nil
}
func (oneMail) MarkNotified([]string) {}

func TestHookSessionEventsReachTheWaker(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	var runs int
	waker := &codexwake.Waker{
		Mail: oneMail{}, Bin: "codex", Now: func() time.Time { return now }, Log: func(string, ...any) {},
		Runner: func(context.Context, string, ...string) ([]byte, error) { runs++; return nil, nil },
	}
	session := hookSession{Publisher: presence.NewPublisher(nil, time.Minute, func() time.Time { return now }), waker: waker}

	session.Event(presence.Event{Kind: presence.EventStop, Harness: "codex", Session: "019a-b7"})
	now = now.Add(time.Minute)
	waker.Step(context.Background())
	if runs != 1 {
		t.Errorf("the waker ran codex %d times, want 1", runs)
	}

	// Without a waker the event still reaches presence and nothing panics.
	hookSession{Publisher: presence.NewPublisher(nil, time.Minute, func() time.Time { return now })}.Event(presence.Event{Kind: presence.EventStop})
}

func TestTheWakerIsStartedOnlyWithCodexWakeAndItsStateIsPublished(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	publisher := presence.NewPublisher(nil, time.Minute, time.Now)

	if startWaker(ctx, &CLI{CodexBin: "true"}, nil, publisher) != nil || publisher.Wake != nil {
		t.Error("a waker without --codex-wake")
	}
	if startWaker(ctx, &CLI{CodexWake: true, CodexBin: "agent-bus-no-such-codex"}, nil, publisher) != nil || publisher.Wake != nil {
		t.Error("a waker without a codex binary")
	}
	if startWaker(ctx, &CLI{CodexWake: true, CodexBin: "true"}, nil, publisher) == nil || publisher.Wake == nil {
		t.Error("the waker's state is not published")
	}
}
