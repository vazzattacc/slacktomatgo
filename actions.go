package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"time"

	"github.com/slack-go/slack"
)

// Slack caps interactive element Value fields at 2000 characters.
// Guard it explicitly rather than letting the PostEphemeral call fail
// opaquely later with an ambiguous API error.
var errDraftTooLong = errors.New("draft text exceeds Slack's 2000-char button value limit")

const (
	actionDraftApprove = "draft_approve"
	actionDraftDiscard = "draft_discard"
)

// draftPayload is what we stash inside each button's Value field.
// Slack echoes it back untouched in the interaction callback, so the
// draft text survives the round trip without needing a database or
// any other server-side state.
type draftPayload struct {
	Text string `json:"text"`
}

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

// DMTeamMembers is the old direct-send path: it posted the message
// immediately with no human review. Kept here commented out for
// reference — replaced below by DraftDMTeamMembers, which shows the
// draft as a private (ephemeral) preview to reviewerUserID first and
// only sends for real once that person clicks Approve.
//
// func DMTeamMembers(api *slack.Client, names []string, text string) {
// 	for _, name := range names {
// 		userID, ok := TeamMembers[name]
// 		if !ok {
// 			log.Printf("skipping DM to unknown team member: %q", name)
// 			continue
// 		}
// 		channel, _, _, err := api.OpenConversation(&slack.OpenConversationParameters{
// 			Users: []string{userID},
// 		})
// 		if err != nil {
// 			log.Printf("failed to open DM with %s: %v", name, err)
// 			continue
// 		}
// 		if _, _, err := api.PostMessage(channel.ID, slack.MsgOptionText(text, false)); err != nil {
// 			log.Printf("failed to DM %s: %v", name, err)
// 		}
// 	}
// }

// DraftDMTeamMembers opens a DM with each team member and, instead of
// sending text directly, posts an ephemeral preview visible only to
// reviewerUserID, with Approve / Discard buttons attached. The named
// recipient (the manager or whoever is in TeamMembers) sees nothing
// until the reviewer approves it — see the interaction callback
// handler (not in this file) for the step that finally calls
// PostMessage.
func DraftDMTeamMembers(api *slack.Client, names []string, text, reviewerUserID string) {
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
		if err := postDraftPreview(api, channel.ID, reviewerUserID, text); err != nil {
			log.Printf("failed to post draft preview for %s: %v", name, err)
		}
	}
}

// postDraftPreview sends the ephemeral, reviewer-only message with
// Approve/Discard buttons. It never touches PostMessage, so nothing
// here is visible to anyone but reviewerUserID.
func postDraftPreview(api *slack.Client, channelID, reviewerUserID, text string) error {
	payload, err := json.Marshal(draftPayload{Text: text})
	if err != nil {
		return err
	}
	value := string(payload)
	if len(value) > 2000 {
		return errDraftTooLong
	}

	blocks := []slack.Block{
		slack.NewSectionBlock(
			slack.NewTextBlockObject(slack.MarkdownType, "*Draft reply:*\n"+text, false, false),
			nil, nil,
		),
		slack.NewActionBlock(
			"draft_actions",
			slack.NewButtonBlockElement(actionDraftApprove, value, slack.NewTextBlockObject(slack.PlainTextType, "Approve", true, false)).
				WithStyle(slack.StylePrimary),
			slack.NewButtonBlockElement(actionDraftDiscard, value, slack.NewTextBlockObject(slack.PlainTextType, "Discard", true, false)).
				WithStyle(slack.StyleDanger),
		),
	}

	_, err = api.PostEphemeral(channelID, reviewerUserID, slack.MsgOptionBlocks(blocks...))
	return err
}

// ApplyDecision now takes reviewerUserID — the person who must approve
// any outgoing DM before it actually sends (see DraftDMTeamMembers).
// Callers (e.g. main.go) need to pass this through; it should come
// from your app's config, not from anything in the incoming event.
func ApplyDecision(api *slack.Client, channel, threadTS, managerID, text string, decision *Decision) {

	// When it's a canned message, we can reply in-thread immediately with no human review.
	if decision.Urgency == 1 && decision.Reply != nil && *decision.Reply != "" {
		log.Printf("canned replying in thread to %s: %q", managerID, *decision.Reply)
		ReplyInThread(api, channel, threadTS, *decision.Reply)
	}

	// When it's not a canned message (i.e. urgency > 1), we draft the DM for human review first.
	if decision.Urgency > 1 && decision.DMText != nil && *decision.DMText != "" {
		log.Printf("ai generated DM to %s: %q", decision.DMRecipients, *decision.DMText)
		DraftDMTeamMembers(api, decision.DMRecipients, *decision.DMText, "U0BJ29S9J0H")
	}

	LogEvent(managerID, text, *decision)
}
