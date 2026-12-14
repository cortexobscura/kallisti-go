package sidecar

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	kallisti "github.com/cortexobscura/kallisti-go"
	"kallisti.chat/server/internal/mumble"
)

// exercise the upstream handler and storage with the server's own test identities.
func TestKallistiGoContract(t *testing.T) {
	t.Run("messages and permissions", testContractMessages)
	t.Run("reactions", testContractReactions)
	t.Run("edits and deletions", testContractEdits)
}

type contractFixture struct {
	ctx            context.Context
	hub            *Hub
	reader, writer *kallisti.Client
	channel        int64
	stream         *kallisti.Stream
}

func newContractFixture(t *testing.T) contractFixture {
	t.Helper()
	h := newHub(t, "general")
	h.SetVoice(&fakeVoice{}, "")
	srv := agentServer(t, h)
	c, err := kallisti.New(srv.URL, kallisti.WithToken("w"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := kallisti.New(srv.URL, kallisti.WithToken("r"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	channels, err := reader.Channels(ctx)
	if err != nil || len(channels) != 1 {
		t.Fatalf("channels: %v %v", channels, err)
	}
	id := channels[0].ID
	stream, err := reader.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	nextContractEvent[*kallisti.Ready](t, stream)
	return contractFixture{ctx: ctx, hub: h, reader: reader, writer: c, channel: id, stream: stream}
}

func testContractMessages(t *testing.T) {
	f := newContractFixture(t)
	req := kallisti.SendRequest{Text: "hello", Nonce: "contract-1"}
	msg, err := f.writer.Send(f.ctx, f.channel, req)
	if err != nil || !msg.Bot || msg.ChannelID != f.channel || msg.ID == 0 {
		t.Fatalf("send: %+v %v", msg, err)
	}
	if created := nextContractEvent[*kallisti.MessageCreated](t, f.stream); created.Message.ID != msg.ID {
		t.Fatalf("created: %+v", created)
	}
	if _, err := f.reader.Send(f.ctx, f.channel, kallisti.SendRequest{Text: "denied"}); !errors.Is(err, kallisti.ErrForbidden) {
		t.Fatalf("read-only send: got %v, want forbidden", err)
	}
	if err := f.reader.React(f.ctx, f.channel, msg.ID, "👍", true); !errors.Is(err, kallisti.ErrForbidden) {
		t.Fatalf("read-only reaction: got %v, want forbidden", err)
	}
	again, err := f.writer.Send(f.ctx, f.channel, req)
	if err != nil || again.ID != msg.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	reply, err := f.writer.Send(f.ctx, f.channel, kallisti.SendRequest{Text: "hi", Reply: msg.ID})
	if err != nil || reply.Reply == nil || reply.Reply.ID != msg.ID {
		t.Fatalf("reply: %+v %v", reply, err)
	}
	if created := nextContractEvent[*kallisti.MessageCreated](t, f.stream); created.Message.ID != reply.ID {
		t.Fatalf("reply event: %+v", created)
	}
	latest, err := f.reader.Messages(f.ctx, f.channel, kallisti.MessageOptions{Limit: 1})
	if err != nil || !latest.More || len(latest.Messages) != 1 || latest.Messages[0].ID != reply.ID {
		t.Fatalf("latest page: %+v %v", latest, err)
	}
	older, err := f.reader.Messages(f.ctx, f.channel, kallisti.MessageOptions{Before: latest.Messages[0].ID, Limit: 1})
	if err != nil || older.More || len(older.Messages) != 1 || older.Messages[0].ID != msg.ID {
		t.Fatalf("older page: %+v %v", older, err)
	}
}

func testContractReactions(t *testing.T) {
	f := newContractFixture(t)
	msg, err := f.writer.Send(f.ctx, f.channel, kallisti.SendRequest{Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if created := nextContractEvent[*kallisti.MessageCreated](t, f.stream); created.Message.ID != msg.ID {
		t.Fatalf("created: %+v", created)
	}
	for _, on := range []bool{true, false} {
		if err := f.writer.React(f.ctx, f.channel, msg.ID, "👍", on); err != nil {
			t.Fatal(err)
		}
		changed := nextContractEvent[*kallisti.ReactionsChanged](t, f.stream)
		if changed.ChannelID != f.channel || changed.MessageID != msg.ID || !contractReactionMatches(changed.Reactions, on) {
			t.Fatalf("reaction event (on=%t): %+v", on, changed)
		}
		page, err := f.reader.Messages(f.ctx, f.channel, kallisti.MessageOptions{})
		if err != nil || len(page.Messages) != 1 || page.Messages[0].ID != msg.ID || !contractReactionMatches(page.Messages[0].Reactions, on) {
			t.Fatalf("history (on=%t): %+v %v", on, page, err)
		}
	}
}

func testContractEdits(t *testing.T) {
	f := newContractFixture(t)
	// edits and deletions originate from a regular client, outside the agent api.
	bob := joinAs(t, f.hub, mumble.Identity{Session: 2, Name: "bob", Registered: true, UserID: 504})
	post := func(text string) int64 {
		t.Helper()
		mid := say(t, f.hub, bob, text)
		if created := nextContractEvent[*kallisti.MessageCreated](t, f.stream); created.Message.ID != mid {
			t.Fatalf("post: %+v", created)
		}
		return mid
	}
	mid := post("draft")
	bob.Handle(fmt.Appendf(nil, `{"type":"edit-message","message":%d,"text":"edited"}`, mid))
	nextOf(t, bob, "message-edited")
	edited := nextContractEvent[*kallisti.MessageEdited](t, f.stream)
	if edited.Message.ID != mid || edited.Message.ChannelID != f.channel || edited.Message.Text != "edited" {
		t.Fatalf("edit: %+v", edited)
	}
	bob.Handle(fmt.Appendf(nil, `{"type":"delete-message","message":%d}`, mid))
	nextOf(t, bob, "message-deleted")
	deleted := nextContractEvent[*kallisti.MessageDeleted](t, f.stream)
	if deleted.ChannelID != f.channel || deleted.MessageID != mid {
		t.Fatalf("delete: %+v", deleted)
	}
	mod := joinAs(t, f.hub, mumble.Identity{Session: 1, Name: "mod", Registered: true, UserID: 372})
	ids := []int64{post("one"), post("two")}
	mod.Handle([]byte(`{"type":"delete-messages","user":504,"seconds":86400}`))
	batch := nextContractEvent[*kallisti.MessagesDeleted](t, f.stream)
	if batch.ChannelID != f.channel || !slices.Equal(batch.MessageIDs, ids) {
		t.Fatalf("batch delete: %+v", batch)
	}
}

func contractReactionMatches(rs []kallisti.Reaction, on bool) bool {
	if !on {
		return len(rs) == 0
	}
	return len(rs) == 1 && rs[0].Emoji == "👍" && slices.Equal(rs[0].IDs, []uint32{7})
}

func nextContractEvent[T kallisti.Event](t *testing.T, stream *kallisti.Stream) T {
	t.Helper()
	var want T
	ev, err := stream.Next()
	if err != nil {
		t.Fatalf("waiting for %T: %v", want, err)
	}
	got, ok := ev.(T)
	if !ok {
		t.Fatalf("got %T, want %T", ev, got)
	}
	return got
}
