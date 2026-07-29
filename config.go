package main

// ClaudeModel is the model used to classify manager messages.
const ClaudeModel = "claude-opus-4-8"

// ZAIModel is the Z.AI (Zhipu GLM) model used for simple messages when ZAI_API_KEY is set.
const ZAIModel = "glm-4.7-flash"

// ZAIMaxSimpleMessageLen is the routing heuristic: messages at or under this length are
// considered "simple" and sent to the cheaper Z.AI model instead of Claude. Tune based on
// how well GLM's triage quality holds up in practice.
const ZAIMaxSimpleMessageLen = 280

// LogFile is where every triaged message + decision gets appended as a JSON line.
const LogFile = "activity_log.jsonl"

// ManagerUserIDs are the Slack user IDs (not usernames) whose messages trigger the bot.
// Find a user's ID via their Slack profile -> "Copy member ID".
var ManagerUserIDs = map[string]bool{
	// "U0123456789": true,
	"U0BJ29S9J0H": true, //vaz manager
	"U0BHU48F38T": true, //vaz normal
}

// TeamMembers maps a display name -> Slack user ID, used when the agent decides to DM someone.
var TeamMembers = map[string]string{
	// "Alice": "U0123456790",
}

func IsManager(userID string) bool {
	return ManagerUserIDs[userID]
}

func TeamMemberNames() []string {
	names := make([]string, 0, len(TeamMembers))
	for name := range TeamMembers {
		names = append(names, name)
	}
	return names
}
