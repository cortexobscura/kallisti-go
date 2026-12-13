package kallisti

import (
	"context"
	"errors"
	"time"
)

// subscribe delivers events sequentially until cancellation, a handler error,
// or a terminal stream error. after a disconnect, retry receives the failure
// and the total retry number (starting at one). return a delay and true to
// reconnect, or false to stop. nil disables retries. each new ready event is
// an opportunity to reconcile history before processing new messages.
func (c *Client) Subscribe(ctx context.Context, handle func(Event) error, retry func(error, int) (time.Duration, bool)) error {
	if handle == nil {
		return errors.New("kallisti: missing event handler")
	}
	for attempt := 1; ; attempt++ {
		stream, err := c.Events(ctx)
		if err == nil {
			for {
				var event Event
				event, err = stream.Next()
				if err != nil {
					break
				}
				if failure := handle(event); failure != nil {
					_ = stream.Close()
					return failure
				}
			}
			_ = stream.Close()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if retry == nil || errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidEvent) || errors.Is(err, ErrEventTooLarge) {
			return err
		}
		delay, ok := retry(err, attempt)
		if !ok {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}
