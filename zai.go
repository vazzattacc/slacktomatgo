package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Z.AI (Zhipu's GLM models) as a cheaper/free alternative to Claude for simple messages.
// Confirmed against https://docs.z.ai/api-reference/llm/chat-completion on 2026-07-22.

const zaiDefaultBaseURL = "https://api.z.ai/api/paas/v4/chat/completions"

type zaiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type zaiThinking struct {
	Type string `json:"type"` // "enabled" or "disabled"
}

type zaiChatRequest struct {
	Model       string       `json:"model"`
	Messages    []zaiMessage `json:"messages"`
	Thinking    *zaiThinking `json:"thinking,omitempty"`
	MaxTokens   int          `json:"max_tokens"`
	Temperature float64      `json:"temperature"`
}

type zaiChatResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

var zaiHTTPClient = &http.Client{Timeout: 60 * time.Second}

// analyzeWithZAI sends text to Z.AI's GLM model, instructed to reply with JSON matching
// the same shape Claude is constrained to via responseSchema. Z.AI has no equivalent of
// Anthropic's output_config.format, so the JSON contract is enforced by prompt only and
// extractJSONObject cleans up whatever wrapping the model adds around it.
func analyzeWithZAI(ctx context.Context, system, text string) (*Decision, error) {
	apiKey := os.Getenv("ZAI_API_KEY")
	if apiKey == "" {
		return nil, fmt.Errorf("ZAI_API_KEY not set")
	}

	baseURL := os.Getenv("ZAI_BASE_URL")
	if baseURL == "" {
		baseURL = zaiDefaultBaseURL
	}

	schemaJSON, err := json.MarshalIndent(responseSchema, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal response schema: %w", err)
	}
	jsonOnlySystem := system + "\n\nRespond with a single JSON object matching this schema, and nothing else - no prose, no markdown code fences:\n" + string(schemaJSON)

	reqBody := zaiChatRequest{
		Model: ZAIModel,
		Messages: []zaiMessage{
			{Role: "system", Content: jsonOnlySystem},
			{Role: "user", Content: text},
		},
		Thinking:    &zaiThinking{Type: "disabled"},
		MaxTokens:   1024,
		Temperature: 1.0,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal z.ai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to build z.ai request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := zaiHTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("z.ai request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read z.ai response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("z.ai returned %s: %s", resp.Status, body)
	}

	var chatResp zaiChatResponse
	if err := json.Unmarshal(body, &chatResp); err != nil {
		return nil, fmt.Errorf("failed to parse z.ai response: %w", err)
	}
	if chatResp.Error != nil {
		return nil, fmt.Errorf("z.ai error %s: %s", chatResp.Error.Code, chatResp.Error.Message)
	}
	if len(chatResp.Choices) == 0 {
		return nil, fmt.Errorf("z.ai returned no choices")
	}

	content := extractJSONObject(chatResp.Choices[0].Message.Content)

	var decision = Decision{
		Urgency: 2,
	}

	if err := json.Unmarshal([]byte(content), &decision); err != nil {
		return nil, fmt.Errorf("failed to parse decision JSON from z.ai: %w (content: %s)", err, content)
	}
	return &decision, nil
}

// extractJSONObject strips markdown code fences and any leading/trailing prose a
// non-structured-output model might wrap around the JSON object.
func extractJSONObject(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)

	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start == -1 || end == -1 || end < start {
		return s
	}
	return s[start : end+1]
}
