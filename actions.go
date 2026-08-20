package main

import (
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/slack-go/slack"
)

type logEntry struct {
	Timestamp int64    `json:"ts"`
	ManagerID string   `json:"manager_id"`
	Message   string   `json:"message"`
	Decision  Decision `json:"decision"`
}

func LogEvent(managerID, text string, decision Decision) {
	entry := logEntry{
		Timestamp: time.Now().Unix(),
		ManagerID: managerID,
		Message:   text,
		Decision:  decision,
	}

	data, err := json.Marshal(entry)
	if err != nil {
		log.Printf("failed to marshal log entry: %v", err)
		return
	}

	f, err := os.OpenFile(LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Printf("failed to open log file: %v", err)
		return
	}
	defer f.Close()

	if _, err := f.Write(append(data, '\n')); err != nil {
		log.Printf("failed to write log entry: %v", err)
	}
}

func ReplyInThread(api *slack.Client, channel, threadTS, text string) {
	_, _, err := api.PostMessage(channel, slack.MsgOptionText(text, false), slack.MsgOptionTS(threadTS))
	if err != nil {
		log.Printf("failed to reply in thread: %v", err)
	}
}

// Maybe This type of OpenConversation, we could try to use OpenDialog.
// It's not a stable function we can try it.
func DMTeamMembers(api *slack.Client, names []string, text string) {
	for _, name := range names {
		userID, ok := TeamMembers[name]
		if !ok {
			log.Printf("skipping DM to unknown team member: %q", name)
			continue
		}
		channel, _, _, err := api.OpenConversation(&slack.OpenConversationParameters{
			Users: []string{userID},
		})
		if err != nil {
			log.Printf("failed to open DM with %s: %v", name, err)
			continue
		}
		if _, _, err := api.PostMessage(channel.ID, slack.MsgOptionText(text, false)); err != nil {
			log.Printf("failed to DM %s: %v", name, err)
		}
	}
}

func ApplyDecision(api *slack.Client, channel, threadTS, managerID, text string, decision *Decision) {
	if decision.Reply != nil && *decision.Reply != "" {
		ReplyInThread(api, channel, threadTS, *decision.Reply)
	}

	// error is here
	if len(decision.DMRecipients) > 0 && decision.DMText != nil && *decision.DMText != "" {
		DMTeamMembers(api, decision.DMRecipients, *decision.DMText)
	}

	LogEvent(managerID, text, *decision)
}
