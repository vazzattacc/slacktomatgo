package main

import (
	"math/rand"
	"regexp"
	"strings"
)

// Canned acknowledgment replies for simple, low-stakes directives - picked at random so
// the bot doesn't sound scripted. Used instead of a Z.AI/Claude call entirely.
var cannedAcks = []string{
	"Ok, on it",
	"Sure, on it",
	"Got it, on my way",
	"Will do",
	"On it",
	"Noted, checking now",
}

// simpleDirectivePattern matches short instructions telling the bot to go check/follow up
// with someone, e.g. "check with the content creator number 5", "ping Alice", "follow up
// with the design team". These don't need real triage - just an acknowledgment.
var simpleDirectivePattern = regexp.MustCompile(`(?i)^(check( in| up)? (with|on)|follow up (with|on)|ping|sync (with|up)|touch base( with)?|reach out to|confirm with|circle back with)\b`)

// urgentKeywords rule a message out of the canned path even if it otherwise matches the
// directive pattern - urgent issues always deserve a real (LLM) decision.
var urgentKeywords = []string{"urgent", "asap", "immediately", "critical", "emergency", "blocker", "down", "broken", "outage", "escalate"}

// cannedMaxMessageLen keeps the canned path limited to short one-liners; anything longer
// likely has nuance (multiple asks, context) worth a real triage call.
const cannedMaxMessageLen = 90

// tryCannedResponse returns a hardcoded acknowledgment Decision for short, simple
// directives, skipping the Z.AI/Claude call entirely to save tokens. It deliberately
// excludes messages naming a known team member (see config.go's TeamMembers) - those
// still need a real DM drafted, so they fall through to actual triage. Returns nil when
// the message doesn't clearly match, so the caller falls back to Z.AI/Claude.
func tryCannedResponse(text string) *Decision {
	trimmed := strings.TrimSpace(text)
	urgency := 1

	if trimmed == "" || len(trimmed) > cannedMaxMessageLen {
		return nil
	}
	if strings.Contains(trimmed, "?") {
		return nil
	}
	if !simpleDirectivePattern.MatchString(trimmed) {
		return nil
	}

	lower := strings.ToLower(trimmed)
	for _, kw := range urgentKeywords {
		if strings.Contains(lower, kw) {
			urgency = 3
			return nil
		}
	}
	for name := range TeamMembers {
		if strings.Contains(lower, strings.ToLower(name)) {
			return nil
		}
	}

	reply := cannedAcks[rand.Intn(len(cannedAcks))]
	return &Decision{
		MessageType: "delegation",
		Urgency:     urgency,
		Reasoning:   "matched simple-directive pattern; canned acknowledgment used instead of an LLM call",
		Reply:       &reply,
	}
}
