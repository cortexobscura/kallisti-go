package sidecar

import (
	"context"
	"testing"
	"time"

	kallisti "github.com/cortexobscura/kallisti-go"
)

// exercise the upstream handler and storage with the server's own test identities.
func TestKallistiGoContract(t *testing.T) {
	h := newHub(t, "general")
	h.SetVoice(&fakeVoice{}, "")
	srv := agentServer(t, h)
	c, err := kallisti.New(srv.URL, kallisti.WithToken("w"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	channels, err := c.Channels(ctx)
	if err != nil || len(channels) != 1 {
		t.Fatalf("channels: %v %v", channels, err)
	}
	id := channels[0].ID
	stream, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	if ev, err := stream.Next(); err != nil || ev.Type() != "ready" {
		t.Fatalf("ready: %v %v", ev, err)
	}
	req := kallisti.SendRequest{Text: "hello", Nonce: "contract-1"}
	msg, err := c.Send(ctx, id, req)
	if err != nil || !msg.Bot || msg.ChannelID != id || msg.ID == 0 {
		t.Fatalf("send: %+v %v", msg, err)
	}
	ev, err := stream.Next()
	created, ok := ev.(*kallisti.MessageCreated)
	if err != nil || !ok || created.Message.ID != msg.ID {
		t.Fatalf("event: %+v %v", ev, err)
	}
	again, err := c.Send(ctx, id, req)
	if err != nil || again.ID != msg.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	reply, err := c.Send(ctx, id, kallisti.SendRequest{Text: "hi", Reply: msg.ID})
	if err != nil || reply.Reply == nil || reply.Reply.ID != msg.ID {
		t.Fatalf("reply: %+v %v", reply, err)
	}
	if err := c.React(ctx, id, msg.ID, "👍", true); err != nil {
		t.Fatal(err)
	}
	page, err := c.Messages(ctx, id, kallisti.MessageOptions{})
	if err != nil || len(page.Messages) != 2 || len(page.Messages[0].Reactions) != 1 {
		t.Fatalf("history: %+v %v", page, err)
	}
}
