// Command slacktomatgo watches for Slack messages from hardcoded manager user IDs,
// has Claude classify them, and carries out the resulting action (thread reply,
// DM, log) via Socket Mode.
package main

import (
	"context"
	"log"
	"os"

	"github.com/joho/godotenv"
	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
)

func main() {
	_ = godotenv.Load()

	botToken := os.Getenv("SLACK_BOT_TOKEN")
	appToken := os.Getenv("SLACK_APP_TOKEN")
	if botToken == "" || appToken == "" {
		log.Fatal("SLACK_BOT_TOKEN and SLACK_APP_TOKEN must be set")
	}

	api := slack.New(botToken, slack.OptionAppLevelToken(appToken))
	client := socketmode.New(api)

	if clientID, clientSecret, redirectURL := os.Getenv("SLACK_CLIENT_ID"), os.Getenv("SLACK_CLIENT_SECRET"), os.Getenv("SLACK_OAUTH_REDIRECT_URL"); clientID != "" && clientSecret != "" && redirectURL != "" {
		addr := os.Getenv("PORT")
		if addr == "" {
			addr = "8080"
		}
		go startOAuthServer(":"+addr, clientID, clientSecret, redirectURL)

		if tokens := loadUserTokens(); len(tokens) > 0 {
			for userID := range tokens {
				log.Printf("user token on file for %s", userID)
			}
		}
	}

	go handleEvents(client, api)

	if err := client.Run(); err != nil {
		log.Fatal(err)
	}
}

func handleEvents(client *socketmode.Client, api *slack.Client) {
	for evt := range client.Events {
		switch evt.Type {
		case socketmode.EventTypeConnecting:
			log.Println("connecting to Slack...")
		case socketmode.EventTypeConnectionError:
			log.Println("connection error, retrying...")
		case socketmode.EventTypeConnected:
			log.Println("connected to Slack")
		case socketmode.EventTypeEventsAPI:
			eventsAPIEvent, ok := evt.Data.(slackevents.EventsAPIEvent)
			if !ok {
				continue
			}
			client.Ack(*evt.Request)
			handleEventsAPI(api, eventsAPIEvent)
		}
	}
}

func handleEventsAPI(api *slack.Client, event slackevents.EventsAPIEvent) {
	log.Printf("received event: %+v", event)
	if event.Type != slackevents.CallbackEvent {
		return
	}
	switch ev := event.InnerEvent.Data.(type) {
	case *slackevents.MessageEvent:
		handleMessage(api, ev)
	}
}

func handleMessage(api *slack.Client, ev *slackevents.MessageEvent) {
	// Ignore edits, deletes, bot echoes, etc. - only plain user messages.
	if ev.SubType != "" {
		return
	}
	if !IsManager(ev.User) {
		return
	}
	if ev.Text == "" {
		return
	}

	decision, err := AnalyzeMessage(context.Background(), ev.Text)
	if err != nil {
		log.Printf("failed to analyze message from %s: %v", ev.User, err)
		return
	}

	threadTS := ev.ThreadTimeStamp
	if threadTS == "" {
		threadTS = ev.TimeStamp
	}

	ApplyDecision(api, ev.Channel, threadTS, ev.User, ev.Text, decision)
}
