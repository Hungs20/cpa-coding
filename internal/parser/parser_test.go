package parser

import (
	"strings"
	"testing"
)

func TestDetectProtocolAndMeta(t *testing.T) {
	if got := DetectProtocol("/v1/messages"); got != ProtocolAnthropic {
		t.Fatalf("got %v", got)
	}
	if got := DetectProtocol("/v1/chat/completions"); got != ProtocolOpenAIChat {
		t.Fatalf("got %v", got)
	}
	if got := DetectProtocol("/v1/responses"); got != ProtocolOpenAIResponses {
		t.Fatalf("got %v", got)
	}
	if got := DetectProtocol("/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse"); got != ProtocolGemini {
		t.Fatalf("got %v", got)
	}

	model, stream := ExtractRequestMeta(ProtocolGemini, "/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", []byte(`{}`))
	if model != "gemini-2.5-pro" || !stream {
		t.Fatalf("gemini meta model=%q stream=%v", model, stream)
	}
}

func TestAnthropicJSONAndSSE(t *testing.T) {
	jsonBody := []byte(`{
		"model": "claude-sonnet-4-6",
		"content": [{"type": "text", "text": "Hello from Claude"}],
		"usage": {
			"input_tokens": 120,
			"output_tokens": 45,
			"cache_read_input_tokens": 1000,
			"cache_creation_input_tokens": 250
		}
	}`)
	r := ParseNonStreaming(ProtocolAnthropic, jsonBody)
	if r.Model != "claude-sonnet-4-6" || r.InputTokens != 120 || r.OutputTokens != 45 || r.CacheReadTokens != 1000 || r.CacheWriteTokens != 250 || r.TotalTokens != 1415 {
		t.Fatalf("unexpected anthropic json parse: %+v", r)
	}
	if r.ResponseText != "Hello from Claude" {
		t.Fatalf("ResponseText = %q", r.ResponseText)
	}

	sse := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"model":"claude-sonnet-4-6","usage":{"input_tokens":50,"cache_read_input_tokens":400,"cache_creation_input_tokens":100,"output_tokens":1}}}`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"lo!"}}`,
		`event: message_delta`,
		`data: {"type":"message_delta","usage":{"output_tokens":32}}`,
	}, "\n")

	sp := NewStreamParser(ProtocolAnthropic)
	for _, line := range strings.Split(sse, "\n") {
		sp.FeedLine([]byte(line))
	}
	sr := sp.Finish()
	if sr.InputTokens != 50 || sr.CacheReadTokens != 400 || sr.CacheWriteTokens != 100 || sr.OutputTokens != 32 || sr.TotalTokens != 582 {
		t.Fatalf("unexpected anthropic sse parse: %+v", sr)
	}
	if sr.ResponseText != "Hello!" {
		t.Fatalf("sse ResponseText = %q", sr.ResponseText)
	}
}

func TestOpenAIChatAndResponses(t *testing.T) {
	// OpenAI Chat SSE with cached tokens and reasoning tokens
	chatSSE := strings.Join([]string{
		`data: {"model":"gpt-4o","choices":[{"delta":{"content":"Hi "}}]}`,
		`data: {"model":"gpt-4o","choices":[{"delta":{"content":"there"}}]}`,
		`data: {"model":"gpt-4o","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":80,"total_tokens":1080,"prompt_tokens_details":{"cached_tokens":700},"completion_tokens_details":{"reasoning_tokens":20}}}`,
		`data: [DONE]`,
	}, "\n")
	sp := NewStreamParser(ProtocolOpenAIChat)
	for _, line := range strings.Split(chatSSE, "\n") {
		sp.FeedLine([]byte(line))
	}
	cr := sp.Finish()
	if cr.InputTokens != 300 || cr.CacheReadTokens != 700 || cr.OutputTokens != 80 || cr.ReasoningTokens != 20 || cr.TotalTokens != 1080 {
		t.Fatalf("unexpected openai chat sse: %+v", cr)
	}
	if cr.ResponseText != "Hi there" {
		t.Fatalf("chat ResponseText = %q", cr.ResponseText)
	}

	// OpenAI Responses SSE
	respSSE := strings.Join([]string{
		`data: {"type":"response.created","response":{"model":"gpt-5"}}`,
		`data: {"type":"response.output_text.delta","delta":"Done"}`,
		`data: {"type":"response.completed","response":{"model":"gpt-5","usage":{"input_tokens":500,"output_tokens":50,"total_tokens":550,"input_tokens_details":{"cached_tokens":300},"output_tokens_details":{"reasoning_tokens":10}}}}`,
	}, "\n")
	sp2 := NewStreamParser(ProtocolOpenAIResponses)
	for _, line := range strings.Split(respSSE, "\n") {
		sp2.FeedLine([]byte(line))
	}
	rr := sp2.Finish()
	if rr.Model != "gpt-5" || rr.InputTokens != 200 || rr.CacheReadTokens != 300 || rr.OutputTokens != 50 || rr.ReasoningTokens != 10 {
		t.Fatalf("unexpected openai responses sse: %+v", rr)
	}
	if rr.ResponseText != "Done" {
		t.Fatalf("responses ResponseText = %q", rr.ResponseText)
	}
}

func TestGeminiJSONAndSSE(t *testing.T) {
	body := []byte(`{
		"modelVersion": "gemini-2.5-pro",
		"candidates": [{"content": {"parts": [{"text": "Gemini reply"}]}}],
		"usageMetadata": {
			"promptTokenCount": 1000,
			"cachedContentTokenCount": 600,
			"candidatesTokenCount": 90,
			"thoughtsTokenCount": 40,
			"totalTokenCount": 1090
		}
	}`)
	r := ParseNonStreaming(ProtocolGemini, body)
	if r.Model != "gemini-2.5-pro" || r.InputTokens != 400 || r.CacheReadTokens != 600 || r.OutputTokens != 90 || r.ReasoningTokens != 40 || r.TotalTokens != 1090 {
		t.Fatalf("unexpected gemini json: %+v", r)
	}
	if r.ResponseText != "Gemini reply" {
		t.Fatalf("ResponseText = %q", r.ResponseText)
	}
}

func TestBoundedStreamParserRetainsFinalUsage(t *testing.T) {
	p := NewBoundedStreamParser(ProtocolOpenAIChat, 5)
	p.FeedLine([]byte(`data: {"choices":[{"delta":{"content":"abcdefgh"}}]}`))
	p.FeedLine([]byte(`data: {"usage":{"prompt_tokens":20,"completion_tokens":8,"total_tokens":28}}`))
	result := p.Finish()
	if result.ResponseText != "abcde" || result.OutputTokens != 8 || result.TotalTokens != 28 {
		t.Fatalf("unexpected capped stream: %+v", result)
	}
}
