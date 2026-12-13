package kallisti

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOriginAndToken(t *testing.T) {
	for _, s := range []string{"http://chat.example.org", "https://user:password@example.org", "https://example.org/?key=123", "https://example.org/#foo", "https://example.org/path", "https://", "http://127.0.0.1.evil.example"} {
		if _, err := New(s, WithToken("test")); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	for _, token := range []string{"", "unsafe\nvalue", "space here"} {
		if _, err := New("https://example.org", WithToken(token)); err == nil {
			t.Error("accepted invalid token")
		}
	}
}

func TestRequestSafety(t *testing.T) {
	const token = "test-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/channels" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("unexpected request")
		}
		w.Header().Set("Location", "/sink")
		w.WriteHeader(307)
		_, _ = io.WriteString(w, `{"error":"denied\n test-secret"}`)
	}))
	defer server.Close()
	client, err := New(server.URL, WithToken(token), WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Channels(t.Context())
	var api *APIError
	if !errors.As(err, &api) || api.StatusCode != 307 || api.Message != "denied [redacted]" {
		t.Fatalf("redirect: %v", err)
	}
	if strings.Contains(fmt.Sprintf("%v %#v %v", client, client, err), token) {
		t.Error("exposed token")
	}
}

func TestStatusErrors(t *testing.T) {
	for code, want := range map[int]error{401: ErrUnauthorized, 403: ErrForbidden, 404: ErrNotFound, 429: ErrRateLimited} {
		if !errors.Is(&APIError{StatusCode: code}, want) {
			t.Errorf("status %d", code)
		}
	}
}

func TestInvalidAcknowledgement(t *testing.T) {
	for _, response := range []string{`{}`, `{"message":{"id":4,"channel":42}}`, `{"message":`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(201)
			_, _ = io.WriteString(w, response)
		}))
		c, err := New(server.URL, WithToken("test"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Send(t.Context(), 12, SendRequest{Text: "test"})
		server.Close()
		if err == nil {
			t.Fatalf("accepted %s", response)
		}
	}
}
