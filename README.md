# kallisti-go

A standard-library Go client for the [Kallisti Agent API](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/docs/agent-api.md).
Read text channels, post messages and replies, manage reactions, and follow live events over HTTP. The module requires Go 1.26 or newer. The API is pre-release.

## Start read-only

Use a dedicated registered account on a Kallisti server with built-in Mumble. Join once, then create a personal access token under Settings → Account → Access tokens. Leave posting disabled for a reader. Grant the account access only to the channels it needs.

```sh
go get github.com/cortexobscura/kallisti-go@v0.1.0
```

Supply the token at runtime through a secret manager. The example reads KALLISTI_TOKEN from its environment. The client itself reads no environment variables.

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os"

    kallisti "github.com/cortexobscura/kallisti-go"
)

func main() {
    client, err := kallisti.New("https://chat.example.org",
        kallisti.WithToken(os.Getenv("KALLISTI_TOKEN")))
    if err != nil {
        log.Fatal(err)
    }
    channels, err := client.Channels(context.Background())
    if err != nil {
        log.Fatal(err)
    }
    for _, channel := range channels {
        fmt.Println(channel.ID, channel.Name)
    }
}
```

Clients can be shared by goroutines. Pass a server origin without a path. Plain HTTP is limited to loopback. Redirects and cookies are disabled. WithHTTPClient accepts a trusted custom transport. A nonzero http.Client timeout also limits the lifetime of event streams. Ordinary requests have a 30-second ceiling and a 16 MiB response limit.

## Messages and reactions

Use text channel IDs from Channels. Messages returns a page ordered oldest first. Set Before to the first message ID for the next older page when More is true. The server caps Limit at 100. Timestamps are Unix milliseconds. AuthorID can be absent and zero is a valid registered ID.

```go
page, err := client.Messages(ctx, channelID, kallisti.MessageOptions{Limit: 20})
if err != nil || len(page.Messages) == 0 {
    return err
}
latest := page.Messages[len(page.Messages)-1]
reply, err := client.Send(ctx, channelID, kallisti.SendRequest{
    Text: "received", Reply: latest.ID, Nonce: deliveryID,
})
if err != nil {
    return err
}
return client.React(ctx, channelID, reply.ID, "👍", true)
```

Writes require a posting token. Omit Reply for a top-level message. Pass false to React to remove your reaction. Generate a unique nonce of at most 64 bytes for each logical send and persist it before sending. Reuse it only for that send if the outcome is uncertain. Upstream deduplicates within a one-day window. The client never schedules automatic write retries.

Use errors.Is with ErrUnauthorized, ErrForbidden, ErrNotFound and ErrRateLimited. Use errors.As with *APIError for the HTTP status and a bounded server message. Treat server messages as untrusted and potentially sensitive. Avoid logging credentials, events or message bodies.

## Live events

[ExampleClient_Subscribe](example_test.go) shows a bounded reconnect policy. For manual control call Events(ctx), defer stream.Close(), and call stream.Next() from one goroutine. Each event is a pointer to Ready, MessageCreated, MessageEdited, MessageDeleted, MessagesDeleted, ReactionsChanged or UnknownEvent. Each frame is limited to 1 MiB.

- Filter by channel before forwarding anything. The stream can include private conversations and the account's own posts. Check Bot and Webhook to avoid loops.
- Subscribe calls handlers serially. Return an error to stop. A nil retry callback disables reconnection. Retry numbers count all interruptions across the call. Authentication failures, invalid events and oversized frames terminate the subscription.
- Events are ephemeral. On Ready after reconnect, reconcile history against a durable checkpoint and deduplicate overlap by channel and message ID. Missed deletions cannot be recovered from message history alone. Keep handlers fast to avoid disconnection.
- Cancel the context to interrupt reads or retry delays. Provide deadlines appropriate to your deployment. The library owns no background workers, storage or account-linking policy.

Voice, file uploads and private-message operations are outside the current client.

## Development

- `make check` runs formatting checks, vet, golangci-lint v2, tests with coverage, race tests and build. Tests use ephemeral local HTTP servers and synthetic credentials.
- `make audit` runs govulncheck against the vulnerability database. CI pins the tool versions.
- `make contract SERVER=/path/to/kallisti/server` uses Python 3, a temporary Go workspace and a test overlay to exercise the upstream sidecar handler on loopback. Use a Go toolchain that supports the server module. The test uses upstream test accounts and storage, without a deployed server or personal credentials. CI runs this test on pushes and pull requests against the pinned [server revision](https://github.com/kallisti-chat/kallisti/commit/c52d1c80e15e38c6c28e8d96c4356aef4c663026). When updating the pin, check the upstream test helpers as well as the API.
- `go doc -all .` prints the public API.

Released under the [Unlicense](LICENSE).
