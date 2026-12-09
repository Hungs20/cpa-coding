package parser

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Protocol identifies the upstream LLM wire protocol.
type Protocol string

const (
	ProtocolOpenAIChat      Protocol = "openai-chat"
	ProtocolOpenAIResponses Protocol = "openai-responses"
	ProtocolAnthropic       Protocol = "anthropic"
	ProtocolGemini          Protocol = "gemini"
	ProtocolOther           Protocol = "other"
)

// ParsedResponse holds normalized token counts, model name, extracted text, and error info.
type ParsedResponse struct {
	Model            string
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	TotalTokens      int64
	ResponseText     string
	ErrorMessage     string
}

// StreamParser incrementally parses SSE lines without buffering the entire response in memory.
type StreamParser interface {
	FeedLine(line []byte)
	Finish() ParsedResponse
}

// DetectProtocol determines the wire protocol from the request URL path.
func DetectProtocol(path string) Protocol {
	p := strings.ToLower(path)
	switch {
	case strings.Contains(p, "/messages") && !strings.Contains(p, "/threads"):
		return ProtocolAnthropic
	case strings.Contains(p, "/responses"):
		return ProtocolOpenAIResponses
	case strings.Contains(p, "/chat/completions"):
		return ProtocolOpenAIChat
	case strings.Contains(p, "/models/") && (strings.Contains(p, ":generatecontent") || strings.Contains(p, ":streamgeneratecontent")):
		return ProtocolGemini
	default:
		return ProtocolOther
	}
}

// ExtractRequestMeta extracts the requested model name and whether streaming is requested.
func ExtractRequestMeta(protocol Protocol, path string, reqBody []byte) (model string, isStream bool) {
	if protocol == ProtocolGemini {
		model = extractGeminiModelFromPath(path)
		if strings.Contains(strings.ToLower(path), ":streamgeneratecontent") {
			isStream = true
		}
	}

	if len(bytes.TrimSpace(reqBody)) == 0 {
		return model, isStream
	}

	var meta struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if err := json.Unmarshal(reqBody, &meta); err == nil {
		if meta.Model != "" {
			model = meta.Model
		}
		if meta.Stream {
			isStream = true
		}
	}
	return model, isStream
}

// NewStreamParser returns an incremental SSE parser for the given protocol.
func NewStreamParser(protocol Protocol) StreamParser {
	return NewBoundedStreamParser(protocol, 2*1024*1024)
}

// NewBoundedStreamParser limits captured text while continuing to parse usage events.
func NewBoundedStreamParser(protocol Protocol, limit int) StreamParser {
	text := streamText{limit: limit}
	switch protocol {
	case ProtocolAnthropic:
		return &anthropicStreamParser{text: text}
	case ProtocolOpenAIChat:
		return &openAIChatStreamParser{text: text}
	case ProtocolOpenAIResponses:
		return &openAIResponsesStreamParser{text: text}
	case ProtocolGemini:
		return &geminiStreamParser{text: text}
	default:
		return &noopStreamParser{}
	}
}

type streamText struct {
	strings.Builder
	limit int
}

func (t *streamText) WriteString(value string) {
	remaining := t.limit - t.Len()
	if remaining <= 0 {
		return
	}
	if len(value) > remaining {
		value = value[:remaining]
	}
	t.Builder.WriteString(value)
}

// ParseNonStreaming parses a complete JSON response body for the given protocol.
func ParseNonStreaming(protocol Protocol, body []byte) ParsedResponse {
	switch protocol {
	case ProtocolAnthropic:
		return parseAnthropicJSON(body)
	case ProtocolOpenAIChat:
		return parseOpenAIChatJSON(body)
	case ProtocolOpenAIResponses:
		return parseOpenAIResponsesJSON(body)
	case ProtocolGemini:
		return parseGeminiJSON(body)
	default:
		return ParsedResponse{}
	}
}

type noopStreamParser struct{}

func (n *noopStreamParser) FeedLine([]byte) {}
func (n *noopStreamParser) Finish() ParsedResponse {
	return ParsedResponse{}
}

func extractSSEData(line []byte) ([]byte, bool) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return nil, false
	}
	if bytes.HasPrefix(trimmed, []byte("{")) {
		return trimmed, true
	}
	if !bytes.HasPrefix(trimmed, []byte("data:")) {
		return nil, false
	}
	payload := bytes.TrimSpace(trimmed[len("data:"):])
	if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
		return nil, false
	}
	return payload, true
}

func finalizeTotals(r *ParsedResponse) {
	computed := r.InputTokens + r.CacheReadTokens + r.CacheWriteTokens + r.OutputTokens
	if computed > 0 {
		r.TotalTokens = computed
	}
}
