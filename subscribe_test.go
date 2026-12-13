package kallisti

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSubscription(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: ready\ndata: {}\n\n")
	}))
	defer server.Close()
	c, err := New(server.URL, WithToken("test"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	stop := errors.New("stop")
	err = c.Subscribe(t.Context(), func(e Event) error {
		count++
		if count == 2 {
			return stop
		}
		return nil
	}, func(err error, n int) (time.Duration, bool) { return 0, n == 1 && errors.Is(err, io.EOF) })
	if !errors.Is(err, stop) || count != 2 {
		t.Fatalf("%d: %v", count, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = c.Subscribe(ctx, func(Event) error { return nil }, func(error, int) (time.Duration, bool) { cancel(); return time.Hour, true })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
