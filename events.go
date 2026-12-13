package kallisti

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// event is a typed notification from the agent stream.
type Event interface {
	Type() string
}

// ready marks the start of a new subscription. missed events are not replayed.
type Ready struct{}

// messagecreated carries a new message.
type MessageCreated struct {
	Message Message `json:"message"`
}

// messageedited carries the updated message.
type MessageEdited struct {
	Message Message `json:"message"`
}

// messagedeleted identifies one removed message.
type MessageDeleted struct {
	ChannelID int64 `json:"channel"`
	MessageID int64 `json:"id"`
}

// messagesdeleted identifies a batch of removed messages.
type MessagesDeleted struct {
	ChannelID  int64   `json:"channel"`
	MessageIDs []int64 `json:"ids"`
}

// reactionschanged contains the complete updated reaction list.
type ReactionsChanged struct {
	ChannelID int64      `json:"channel"`
	MessageID int64      `json:"message"`
	Reactions []Reaction `json:"reactions"`
}

// unknownevent preserves unrecognized event types and their raw data.
type UnknownEvent struct {
	Name string
	Data []byte
}

func (*Ready) Type() string            { return "ready" }
func (*MessageCreated) Type() string   { return "message" }
func (*MessageEdited) Type() string    { return "message-edited" }
func (*MessageDeleted) Type() string   { return "message-deleted" }
func (*MessagesDeleted) Type() string  { return "messages-deleted" }
func (*ReactionsChanged) Type() string { return "reactions" }
func (e *UnknownEvent) Type() string   { return e.Name }

const maxEventBytes = 1 << 20

var (
	ErrInvalidEvent  = errors.New("kallisti: invalid event stream or payload")
	ErrEventTooLarge = errors.New("kallisti: event exceeds 1 MiB")
)

// stream reads one server-sent event subscription. only one goroutine may call next.
type Stream struct {
	ctx      context.Context
	body     io.ReadCloser
	lines    *bufio.Scanner
	once     sync.Once
	closeErr error
}

// events opens a subscription until the context is canceled or the stream is closed.
// the caller must close the returned stream.
func (c *Client) Events(ctx context.Context) (*Stream, error) {
	resp, err := c.open(ctx, http.MethodGet, "events", nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || media != "text/event-stream" {
		_ = resp.Body.Close()
		return nil, ErrInvalidEvent
	}
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, maxEventBytes)
	return &Stream{ctx: ctx, body: resp.Body, lines: lines}, nil
}

// close interrupts a blocked next and releases the connection.
func (s *Stream) Close() error {
	s.once.Do(func() { s.closeErr = s.body.Close() })
	return s.closeErr
}

// next reads one frame, skipping keep-alives. any error ends the subscription.
// reconnect explicitly and reconcile history after a disconnect.
func (s *Stream) Next() (Event, error) {
	var name string
	var data strings.Builder
	var size int
	for {
		if err := s.ctx.Err(); err != nil {
			return nil, err
		}
		if !s.lines.Scan() {
			if err := s.ctx.Err(); err != nil {
				return nil, err
			}
			if err := s.lines.Err(); err != nil {
				if errors.Is(err, bufio.ErrTooLong) {
					return nil, ErrEventTooLarge
				}
				return nil, err
			}
			if data.Len() > 0 || name != "" {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, io.EOF
		}
		line := s.lines.Text()
		if line == "" {
			if data.Len() != 0 {
				return decodeEvent(name, []byte(strings.TrimSuffix(data.String(), "\n")))
			}
			name = ""
			size = 0
			continue
		}
		size += len(line) + 1
		if size > maxEventBytes {
			return nil, ErrEventTooLarge
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
}

func decodeEvent(name string, data []byte) (Event, error) {
	var event Event
	switch name {
	case "ready":
		event = &Ready{}
	case "message":
		event = &MessageCreated{}
	case "message-edited":
		event = &MessageEdited{}
	case "message-deleted":
		event = &MessageDeleted{}
	case "messages-deleted":
		event = &MessagesDeleted{}
	case "reactions":
		event = &ReactionsChanged{}
	default:
		return &UnknownEvent{Name: name, Data: data}, nil
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) || json.Unmarshal(data, event) != nil {
		return nil, ErrInvalidEvent
	}
	switch e := event.(type) {
	case *MessageCreated:
		if e.Message.ID <= 0 || e.Message.ChannelID == 0 {
			return nil, ErrInvalidEvent
		}
	case *MessageEdited:
		if e.Message.ID <= 0 || e.Message.ChannelID == 0 {
			return nil, ErrInvalidEvent
		}
	case *MessageDeleted:
		if e.MessageID <= 0 || e.ChannelID == 0 {
			return nil, ErrInvalidEvent
		}
	case *MessagesDeleted:
		if len(e.MessageIDs) == 0 || slices.Min(e.MessageIDs) <= 0 || e.ChannelID == 0 {
			return nil, ErrInvalidEvent
		}
	case *ReactionsChanged:
		if e.MessageID <= 0 || e.ChannelID == 0 || e.Reactions == nil {
			return nil, ErrInvalidEvent
		}
	}
	return event, nil
}
