package kallisti

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func eventClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := New(server.URL, WithToken("test"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEventStream(t *testing.T) {
	c := eventClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/agent/events" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected event request")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, "event: ready\r\ndata: {}\r\n\r\n: ping\n\n"+`event: message
data: {"type":"message",
data: "message":{"id":1,"channel":2,"text":"text"}}

event: message-edited
data: {"message":{"id":1,"channel":2,"text":"change"}}

event: message-deleted
data: {"id":1,"channel":2}

event: messages-deleted
data: {"ids":[3,4],"channel":2}

event: reactions
data: {"channel":2,"message":5,"reactions":[{"emoji":"👍","users":["a"],"ids":[0]}]}

event: future
data: first
data:second

`)
	})
	s, err := c.Events(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for _, name := range []string{"ready", "message", "message-edited", "message-deleted", "messages-deleted", "reactions", "future"} {
		e, err := s.Next()
		if err != nil {
			t.Fatal(err)
		}
		if e.Type() != name {
			t.Fatalf("got %s, want %s", e.Type(), name)
		}
		switch v := e.(type) {
		case *Ready:
		case *MessageCreated:
			if v.Message.Text != "text" {
				t.Fatal(v)
			}
		case *MessageEdited:
			if v.Message.Text != "change" {
				t.Fatal(v)
			}
		case *MessageDeleted:
			if v.MessageID != 1 {
				t.Fatal(v)
			}
		case *MessagesDeleted:
			if len(v.MessageIDs) != 2 {
				t.Fatal(v)
			}
		case *ReactionsChanged:
			if len(v.Reactions) != 1 || v.Reactions[0].Emoji != "👍" {
				t.Fatal(v)
			}
		case *UnknownEvent:
			if string(v.Data) != "first\nsecond" {
				t.Fatal(v)
			}
		default:
			t.Fatalf("unexpected event %T", e)
		}
	}
	if _, err := s.Next(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func TestStreamFailures(t *testing.T) {
	for _, tc := range []struct {
		name, frame string
		want        error
	}{
		{"bad json", "event: message\ndata: {\n\n", ErrInvalidEvent},
		{"missing payload", "event: message\ndata: {}\n\n", ErrInvalidEvent},
		{"null", "event: ready\ndata: null\n\n", ErrInvalidEvent},
		{"truncated", "event: ready\ndata: {}\n", io.ErrUnexpectedEOF},
		{"long line", strings.Repeat("x", maxEventBytes+1), ErrEventTooLarge},
		{"large frame", strings.Repeat("data: abcdefg\n", maxEventBytes/10), ErrEventTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := eventClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.frame)
			})
			s, err := c.Events(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			if _, err := s.Next(); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	c := eventClient(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "text/html") })
	if _, err := c.Events(t.Context()); !errors.Is(err, ErrInvalidEvent) {
		t.Fatal(err)
	}
}

func TestStreamCancellation(t *testing.T) {
	c := eventClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	done := make(chan error, 1)
	go func() { _, err := s.Next(); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("next blocked after cancellation")
	}
}
