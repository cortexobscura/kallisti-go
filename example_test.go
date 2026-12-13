package kallisti_test

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	kallisti "github.com/cortexobscura/kallisti-go"
)

func ExampleClient_Subscribe() {
	client, err := kallisti.New("https://chat.example.org", kallisti.WithToken(os.Getenv("KALLISTI_TOKEN")))
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err = client.Subscribe(ctx, func(event kallisti.Event) error {
		switch e := event.(type) {
		case *kallisti.Ready:
			fmt.Println("connected")
		case *kallisti.MessageCreated:
			if e.Message.ChannelID == 12 && !e.Message.Bot && e.Message.Webhook == 0 {
				fmt.Println("new message", e.Message.ID)
			}
		}
		return nil
	}, func(err error, attempt int) (time.Duration, bool) {
		log.Printf("stream interrupted: %v", err)
		return time.Duration(attempt) * time.Second, attempt <= 3
	})
	if err != nil {
		log.Print(err)
	}
}
