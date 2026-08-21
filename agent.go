package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
)

// Decision is Claude's structured triage output for one manager message.
type Decision struct {
	MessageType  string   `json:"message_type"`
	Urgency      int      `json:"urgency"`
	Reasoning    string   `json:"reasoning"`
	Reply        *string  `json:"reply"`
	DMRecipients []string `json:"dm_recipients"`
	DMText       *string  `json:"dm_text"`
}

var responseSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"message_type": map[string]any{
			"type": "string",
			"enum": []string{"check_in", "delegation", "status_request", "urgent_issue", "other"},
		},
		"urgency": map[string]any{
			"type": "integer",
			"enum": []int{1, 2, 3},
		},
		"reasoning": map[string]any{
			"type":        "string",
			"description": "One sentence on why this classification and these actions",
		},
		"reply": map[string]any{
			"anyOf": []map[string]any{
				{"type": "string"},
				{"type": "null"},
			},
			"description": "Text to post as a threaded reply to the manager's message, or null to skip replying",
		},
		"dm_recipients": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Team member names to DM (must match a name from the known team list); empty if no DM is needed",
		},
		"dm_text": map[string]any{
			"anyOf": []map[string]any{
				{"type": "string"},
				{"type": "null"},
			},
			"description": "Text to send to each of dm_recipients, or null if dm_recipients is empty",
		},
	},
	"required":             []string{"message_type", "urgency", "reasoning", "reply", "dm_recipients", "dm_text"},
	"additionalProperties": false,
}

const systemPromptTemplate = `You triage messages a manager posts in Slack and decide what the bot should do next.

Known team members you can DM: %s

Classify the message and decide on actions:
- check_in: manager wants a status update from the team -> usually DM the relevant people asking for an update, and/or reply acknowledging in-thread.
- delegation: manager is assigning work -> DM the assignee(s) with a clear restatement of the task; reply in-thread confirming it was routed.
- status_request: manager is asking a direct question about progress -> reply in-thread if you can answer from context, otherwise DM the person who'd know.
- urgent_issue: time-sensitive problem -> DM relevant people immediately, reply in-thread acknowledging.
- other: doesn't fit the above -> usually no action (reply and dm_text can be null, dm_recipients empty).

Only name people from the known team members list in dm_recipients. If the message doesn't clearly reference a specific person or team, leave dm_recipients empty rather than guessing.
Keep reply and dm_text short and natural, like a real Slack message.`

var anthropicClient = anthropic.NewClient()

// AnalyzeMessage returns a structured triage decision for a manager's message. Three
// tiers, cheapest first: short simple directives that don't need real triage get a
// hardcoded canned reply with no LLM call at all (tryCannedResponse); short/simple
// messages that don't match that get routed to Z.AI's GLM model when ZAI_API_KEY is set
// (see useZAI); everything else - and any Z.AI failure - goes to Claude.
func AnalyzeMessage(ctx context.Context, text string) (*Decision, error) {
	if decision := tryCannedResponse(text); decision != nil {
		return decision, nil
	}

	names := TeamMemberNames()
	namesStr := "(none configured)"
	if len(names) > 0 {
		namesStr = strings.Join(names, ", ")
	}
	system := fmt.Sprintf(systemPromptTemplate, namesStr)

	if useZAI(text) {
		decision, err := analyzeWithZAI(ctx, system, text)
		if err == nil {
			return decision, nil
		}
		log.Printf("z.ai request failed, falling back to Claude: %v", err)
	}

	return analyzeWithAnthropic(ctx, system, text)
}

// useZAI decides whether a message is simple enough to hand to the cheaper/free Z.AI
// model rather than Claude. Only routes there if ZAI_API_KEY is actually configured.
func useZAI(text string) bool {
	if os.Getenv("ZAI_API_KEY") == "" {
		return false
	}
	return len(text) <= ZAIMaxSimpleMessageLen
}

func analyzeWithAnthropic(ctx context.Context, system, text string) (*Decision, error) {
	resp, err := anthropicClient.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     ClaudeModel,
		MaxTokens: 1024,
		Thinking:  anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}},
		System:    []anthropic.TextBlockParam{{Text: system}},
		OutputConfig: anthropic.OutputConfigParam{
			Format: anthropic.JSONOutputFormatParam{Schema: responseSchema},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(text)),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("anthropic request failed: %w", err)
	}

	for _, block := range resp.Content {
		if tb, ok := block.AsAny().(anthropic.TextBlock); ok {
			var decision = Decision{
				Urgency: 2,
			}
			if err := json.Unmarshal([]byte(tb.Text), &decision); err != nil {
				return nil, fmt.Errorf("failed to parse decision JSON: %w", err)
			}
			return &decision, nil
		}
	}
	return nil, fmt.Errorf("no text block in response")
}
