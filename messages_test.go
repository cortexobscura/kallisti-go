package kallisti

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestReadChannelsAndMessages(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /api/agent/channels":
			_, _ = w.Write([]byte(`{"channels":[{"id":42,"name":"lounge","slowMode":5}]}`))
		case "GET /api/agent/channels/42/messages":
			_, _ = w.Write([]byte(`{"messages":[{"id":13,"channel":42}],"more":true}`))
		case "GET /api/agent/channels/42/messages?before=13&limit=2":
			_, _ = w.Write([]byte(`{"messages":[
 {"id":11,"channel":42,"verified":true,"authorId":0,"text":"hello","newField":true},
 {"id":12,"channel":42,"bot":true,"reply":{"id":11},"uploads":[{"url":"/files/audio","artist":"guest"}],"reactions":[{"emoji":"☀️","users":["someone"],"ids":[5]}]}],"more":false}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	c, err := New(s.URL, WithToken("test"))
	if err != nil {
		t.Fatal(err)
	}
	channels, err := c.Channels(t.Context())
	if err != nil || len(channels) != 1 || channels[0].Name != "lounge" || channels[0].SlowMode != 5 {
		t.Fatalf("channels: %+v, %v", channels, err)
	}
	page, err := c.Messages(t.Context(), channels[0].ID, MessageOptions{})
	if err != nil || !page.More || len(page.Messages) != 1 {
		t.Fatalf("latest: %+v, %v", page, err)
	}
	page, err = c.Messages(t.Context(), 42, MessageOptions{Before: page.Messages[0].ID, Limit: 2})
	if err != nil || page.More || len(page.Messages) != 2 {
		t.Fatalf("older: %+v, %v", page, err)
	}
	a, b := page.Messages[0], page.Messages[1]
	if a.ID != 11 || a.ChannelID != 42 || !a.Verified || a.AuthorID == nil || *a.AuthorID != 0 || a.Text != "hello" {
		t.Errorf("first: %+v", a)
	}
	if b.ID != 12 || b.AuthorID != nil || !b.Bot || b.Reply == nil || b.Reply.ID != 11 || len(b.Uploads) != 1 || b.Uploads[0].Artist != "guest" || len(b.Reactions) != 1 || !reflect.DeepEqual(b.Reactions[0].IDs, []uint32{5}) {
		t.Errorf("second: %+v", b)
	}
}

func TestSendAndReact(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		body       map[string]any
		send       *SendRequest
	}{
		{"post", "", map[string]any{"text": "hello"}, &SendRequest{Text: "hello"}},
		{"reply", "", map[string]any{"text": "hey", "reply": float64(10), "nonce": "retry-1"}, &SendRequest{Text: "hey", Reply: 10, Nonce: "retry-1"}},
		{"add", "/11/reactions", map[string]any{"emoji": ":wave:", "on": true}, nil},
		{"remove", "/11/reactions", map[string]any{"emoji": ":wave:", "on": false}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.RequestURI() != "/api/agent/channels/42/messages"+tc.path {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !reflect.DeepEqual(body, tc.body) {
					t.Errorf("body: %+v, %v", body, err)
				}
				if tc.send == nil {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"message":{"id":11,"channel":42,"text":"stored"}}`))
			}))
			defer s.Close()
			c, err := New(s.URL, WithToken("test"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.send == nil {
				if err = c.React(t.Context(), 42, 11, ":wave:", tc.name == "add"); err != nil {
					t.Fatal(err)
				}
				return
			}
			got, err := c.Send(t.Context(), 42, *tc.send)
			if err != nil || got.ID != 11 || got.ChannelID != 42 || got.Text != "stored" {
				t.Fatalf("send: %+v, %v", got, err)
			}
		})
	}
}
