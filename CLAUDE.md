# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Go port of `slacktomat` (the Python original lives at `../slacktomat`): a Slack bot that watches for messages from hardcoded manager user IDs, has Claude classify the message (check-in / delegation / status request / urgent issue / other) and decide on a response, then carries out that response: reply in the Slack thread, DM relevant team members, and log the event. Uses `slack-go/slack` (Socket Mode) and `anthropic-sdk-go`.

## Commands

```
go build ./...          # compile
go run .                # run the bot
go vet ./...            # static checks
```

There are no tests yet.

## Setup

```
go mod tidy
```

Copy `.env.example` to `.env` and fill in `SLACK_BOT_TOKEN`, `SLACK_APP_TOKEN` (Socket Mode requires `connections:write` scope), and `ANTHROPIC_API_KEY`. `.env` is loaded automatically at startup via `godotenv`.

## Configuration

Edit `config.go` before running:

- `ManagerUserIDs` — Slack user IDs (not usernames) whose messages trigger the bot.
- `TeamMembers` — display name → Slack user ID map. The agent can only DM names present here; it's also given this list so it knows who it's allowed to address.

## Architecture

Four files, one responsibility each:

- `main.go` — `slack-go/slack/socketmode` client. Reads `EventTypeEventsAPI` events, filters `MessageEvent`s to `ManagerUserIDs`, hands the text to `agent.go`, then passes the result to `actions.go`.
- `agent.go` — Sends the message to `claude-opus-4-8` via `anthropic-sdk-go` with a JSON-schema-constrained response (`OutputConfig.Format`, a `JSONOutputFormatParam`) so the model always returns a typed `Decision` struct (`MessageType`, `Urgency`, `Reply`, `DMRecipients`, `DMText`) rather than free text that needs parsing.
- `actions.go` — Executes the decision: `chat.postMessage` in-thread if `Reply` is set, DMs to `DMRecipients` if `DMText` is set, and always appends a JSON line to `activity_log.jsonl` for audit history.
- `config.go` — the only place with static config (manager IDs, team roster, model name).
- `oauth.go` — optional, only active if `SLACK_CLIENT_ID`/`SLACK_CLIENT_SECRET`/`SLACK_OAUTH_REDIRECT_URL` are set. Serves `/slack/install` (redirects to Slack's OAuth authorize URL requesting the `im:history`/`im:read` user scopes) and `/slack/oauth/callback` (exchanges the code, stores the resulting per-user `xoxp-` token in `user_tokens.json`). This exists so the bot can see a manager's DMs to a specific team member directly, not just messages sent to the bot itself — Slack only delivers `message.im` events for conversations the bot or an authorizing user is actually a party to, and there's no scope that grants visibility into a DM neither party authorized.

There's no persistence beyond the append-only log file — the bot is stateless between messages (each message is classified independently, with no conversation memory across turns). Same shape as the Python version, so changes made to one should usually be mirrored in the other.

- Claude comments after creation

Ported the bot to Go at ../slacktomatgo (/Users/vsmbatyan/Repositories/claude/slacktomatgo), same four-file structure:

┌────────────┬─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐
│    File    │                                                                            Role                                                                             │
├────────────┼─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┤
│ config.go  │ ManagerUserIDs, TeamMembers, model const                                                                                                                    │
├────────────┼─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┤
│ agent.go   │ Calls Claude (claude-opus-4-8, adaptive thinking) via anthropic-sdk-go, constrained to a JSON schema (OutputConfig.Format = JSONOutputFormatParam{...})     │
│            │ that unmarshals straight into a Decision struct                                                                                                             │
├────────────┼─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┤
│ actions.go │ Thread reply, DM(s), append to activity_log.jsonl                                                                                                           │
├────────────┼─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┤
│ main.go    │ slack-go/slack/socketmode client — Socket Mode, same event-filter logic as the Python version                                                               │
└────────────┴─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┘

Dependencies: github.com/slack-go/slack, github.com/anthropics/anthropic-sdk-go, github.com/joho/godotenv. go build ./..., go vet ./..., and gofmt -l . all pass clean — I hit one compile error (OutputConfig.Format isn't a union type in this SDK version, just a bare JSONOutputFormatParam) and fixed it from the compiler's own error rather than guessing further.

Also added .env.example, .gitignore (ignores the built binary, .env, log file), and a CLAUDE.md describing the Go-specific build commands and architecture.

Before running: fill in ManagerUserIDs/TeamMembers in config.go, copy .env.example to .env, then go run ..
