package parser

import (
	"encoding/json"
	"strings"
)

type openAIChatUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	TotalTokens         int64 `json:"total_tokens"`
	PromptTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func normalizeOpenAIChatUsage(u openAIChatUsage, out *ParsedResponse) {
	uncached := u.PromptTokens - u.PromptTokensDetails.CachedTokens
	if uncached < 0 {
		uncached = 0
	}
	out.InputTokens = uncached
	out.CacheReadTokens = u.PromptTokensDetails.CachedTokens
	out.OutputTokens = u.CompletionTokens
	out.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	if u.TotalTokens > 0 {
		out.TotalTokens = u.TotalTokens
	}
	finalizeTotals(out)
}

func parseOpenAIChatJSON(body []byte) ParsedResponse {
	var resp struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage *openAIChatUsage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	var out ParsedResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return out
	}
	out.Model = resp.Model
	if resp.Error != nil && resp.Error.Message != "" {
		out.ErrorMessage = resp.Error.Message
	}
	var sb strings.Builder
	for _, c := range resp.Choices {
		sb.WriteString(c.Message.Content)
	}
	out.ResponseText = sb.String()
	if resp.Usage != nil {
		normalizeOpenAIChatUsage(*resp.Usage, &out)
	}
	return out
}

type openAIChatStreamParser struct {
	res  ParsedResponse
	text streamText
}

func (p *openAIChatStreamParser) FeedLine(line []byte) {
	payload, ok := extractSSEData(line)
	if !ok {
		return
	}
	var chunk struct {
		Model   string `json:"model"`
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
		Usage *openAIChatUsage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return
	}
	if chunk.Model != "" {
		p.res.Model = chunk.Model
	}
	if chunk.Error != nil && chunk.Error.Message != "" {
		p.res.ErrorMessage = chunk.Error.Message
	}
	for _, c := range chunk.Choices {
		if c.Delta.Content != "" {
			p.text.WriteString(c.Delta.Content)
		}
	}
	if chunk.Usage != nil {
		normalizeOpenAIChatUsage(*chunk.Usage, &p.res)
	}
}

func (p *openAIChatStreamParser) Finish() ParsedResponse {
	p.res.ResponseText = p.text.String()
	finalizeTotals(&p.res)
	return p.res
}

// OpenAI Responses API (/v1/responses)

type openAIResponsesUsage struct {
	InputTokens        int64 `json:"input_tokens"`
	OutputTokens       int64 `json:"output_tokens"`
	TotalTokens        int64 `json:"total_tokens"`
	InputTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokensDetails struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

func normalizeOpenAIResponsesUsage(u openAIResponsesUsage, out *ParsedResponse) {
	uncached := u.InputTokens - u.InputTokensDetails.CachedTokens
	if uncached < 0 {
		uncached = 0
	}
	out.InputTokens = uncached
	out.CacheReadTokens = u.InputTokensDetails.CachedTokens
	out.OutputTokens = u.OutputTokens
	out.ReasoningTokens = u.OutputTokensDetails.ReasoningTokens
	if u.TotalTokens > 0 {
		out.TotalTokens = u.TotalTokens
	}
	finalizeTotals(out)
}

func parseOpenAIResponsesJSON(body []byte) ParsedResponse {
	var resp struct {
		Model  string `json:"model"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage *openAIResponsesUsage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	var out ParsedResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return out
	}
	out.Model = resp.Model
	if resp.Error != nil && resp.Error.Message != "" {
		out.ErrorMessage = resp.Error.Message
	}
	var sb strings.Builder
	for _, item := range resp.Output {
		for _, c := range item.Content {
			if c.Text != "" {
				sb.WriteString(c.Text)
			}
		}
	}
	out.ResponseText = sb.String()
	if resp.Usage != nil {
		normalizeOpenAIResponsesUsage(*resp.Usage, &out)
	}
	return out
}

type openAIResponsesStreamParser struct {
	res  ParsedResponse
	text streamText
}

func (p *openAIResponsesStreamParser) FeedLine(line []byte) {
	payload, ok := extractSSEData(line)
	if !ok {
		return
	}
	var ev struct {
		Type     string `json:"type"`
		Delta    string `json:"delta"`
		Message  string `json:"message"`
		Response *struct {
			Model string                `json:"model"`
			Usage *openAIResponsesUsage `json:"usage"`
		} `json:"response"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil {
		return
	}
	if ev.Type == "response.output_text.delta" && ev.Delta != "" {
		p.text.WriteString(ev.Delta)
	}
	if ev.Response != nil {
		if ev.Response.Model != "" {
			p.res.Model = ev.Response.Model
		}
		if ev.Response.Usage != nil {
			normalizeOpenAIResponsesUsage(*ev.Response.Usage, &p.res)
		}
	}
	if ev.Error != nil && ev.Error.Message != "" {
		p.res.ErrorMessage = ev.Error.Message
	} else if ev.Type == "error" && ev.Message != "" {
		p.res.ErrorMessage = ev.Message
	}
}

func (p *openAIResponsesStreamParser) Finish() ParsedResponse {
	p.res.ResponseText = p.text.String()
	finalizeTotals(&p.res)
	return p.res
}
