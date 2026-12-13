package kallisti

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// visible text channel. slow mode is measured in seconds.
type Channel struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Mumble   uint32 `json:"mumble,omitempty"`
	Topic    string `json:"topic,omitempty"`
	SlowMode int64  `json:"slowMode,omitempty"`
	Category int64  `json:"category,omitempty"`
}

// channel post. timestamps are unix milliseconds. a nil author id is unknown, while zero is valid.
type Message struct {
	ID         int64      `json:"id"`
	ChannelID  int64      `json:"channel"`
	Author     string     `json:"author"`
	Text       string     `json:"text"`
	At         int64      `json:"at"`
	Verified   bool       `json:"verified"`
	AuthorID   *uint32    `json:"authorId,omitempty"`
	Uploads    []Upload   `json:"uploads,omitempty"`
	Upload     *Upload    `json:"upload,omitempty"`
	Sticker    *Sticker   `json:"sticker,omitempty"`
	Edited     int64      `json:"edited,omitempty"`
	Pinned     int64      `json:"pinned,omitempty"`
	Reply      *Quote     `json:"reply,omitempty"`
	Reactions  []Reaction `json:"reactions,omitempty"`
	MentionAll string     `json:"mentionAll,omitempty"`
	NoPing     bool       `json:"noPing,omitempty"`
	Webhook    int64      `json:"webhook,omitempty"`
	Bot        bool       `json:"bot,omitempty"`
	Thread     *Thread    `json:"thread,omitempty"`
	Poll       *Poll      `json:"poll,omitempty"`
}

// sticker reference.
type Sticker struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// reply or thread excerpt. the author may be empty after deletion.
type Quote struct {
	ID      int64  `json:"id"`
	Author  string `json:"author"`
	Text    string `json:"text"`
	Webhook bool   `json:"webhook,omitempty"`
	Image   string `json:"image,omitempty"`
}

// file metadata with server-relative urls and duration in milliseconds.
type Upload struct {
	URL         string `json:"url"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Size        int64  `json:"size"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Duration    int64  `json:"duration,omitempty"`
	Preview     string `json:"preview,omitempty"`
	PreviewType string `json:"previewType,omitempty"`
	Description string `json:"description,omitempty"`
	Title       string `json:"title,omitempty"`
	Artist      string `json:"artist,omitempty"`
}

// emoji and its users, with ids in matching order.
type Reaction struct {
	Emoji string   `json:"emoji"`
	Users []string `json:"users"`
	IDs   []uint32 `json:"ids"`
}

// discussion started from a channel message.
type Thread struct {
	ID        int64   `json:"id"`
	ChannelID int64   `json:"channel"`
	Start     int64   `json:"start"`
	Name      string  `json:"name"`
	Author    string  `json:"author"`
	AuthorID  *uint32 `json:"authorId,omitempty"`
	At        int64   `json:"at"`
	Last      int64   `json:"last"`
	Replies   int     `json:"replies"`
	Archived  bool    `json:"archived,omitempty"`
	Quote     *Quote  `json:"quote,omitempty"`
}

// poll state as visible to the requesting account.
type Poll struct {
	Question  string       `json:"question"`
	Answers   []PollAnswer `json:"answers"`
	Multiple  bool         `json:"multiple,omitempty"`
	Anonymous bool         `json:"anonymous,omitempty"`
	Ends      int64        `json:"ends"`
	Ended     int64        `json:"ended,omitempty"`
	Voters    int          `json:"voters"`
	Mine      *[]int       `json:"mine,omitempty"`
}

// answer and vote count. anonymous polls omit voter names.
type PollAnswer struct {
	Text   string   `json:"text"`
	Emoji  string   `json:"emoji,omitempty"`
	Votes  int      `json:"votes"`
	Voters []string `json:"voters,omitempty"`
}

// message options select an exclusive upper bound and a page size (zero uses server defaults).
type MessageOptions struct {
	Before int64
	Limit  int
}

// a message page is ordered oldest first. more indicates that older messages exist.
type MessagePage struct {
	Messages []Message `json:"messages"`
	More     bool      `json:"more"`
}

// supply the same nonce for retries of a single logical send.
type SendRequest struct {
	Text  string `json:"text"`
	Reply int64  `json:"reply,omitempty"`
	Nonce string `json:"nonce,omitempty"`
}

// channels returns the text channels visible to this account.
func (c *Client) Channels(ctx context.Context) ([]Channel, error) {
	var result struct {
		Channels []Channel `json:"channels"`
	}
	if err := c.do(ctx, http.MethodGet, "channels", nil, http.StatusOK, &result); err != nil {
		return nil, err
	}
	return result.Channels, nil
}

// messages reads one page. pass the oldest message id as before to read the previous page.
func (c *Client) Messages(ctx context.Context, channelID int64, opts MessageOptions) (MessagePage, error) {
	q := url.Values{}
	if opts.Before != 0 {
		q.Set("before", strconv.FormatInt(opts.Before, 10))
	}
	if opts.Limit != 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	path := fmt.Sprintf("channels/%d/messages", channelID)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var page MessagePage
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &page); err != nil {
		return MessagePage{}, err
	}
	return page, nil
}

// send posts text or a reply and returns the stored message.
func (c *Client) Send(ctx context.Context, channelID int64, req SendRequest) (Message, error) {
	var result struct {
		Message Message `json:"message"`
	}
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("channels/%d/messages", channelID), req, http.StatusCreated, &result); err != nil {
		return Message{}, err
	}
	if result.Message.ID <= 0 || result.Message.ChannelID != channelID {
		return Message{}, fmt.Errorf("kallisti: invalid send acknowledgement for channel %d", channelID)
	}
	return result.Message, nil
}

// react adds an emoji when on is true and removes it when false.
func (c *Client) React(ctx context.Context, channelID, messageID int64, emoji string, on bool) error {
	body := struct {
		Emoji string `json:"emoji"`
		On    bool   `json:"on"`
	}{emoji, on}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("channels/%d/messages/%d/reactions", channelID, messageID), body, http.StatusNoContent, nil)
}
