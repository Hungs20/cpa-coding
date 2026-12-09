package parser

import (
	"encoding/json"
	"strings"
)

type anthropicUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
}

func applyAnthropicUsage(u anthropicUsage, out *ParsedResponse) {
	// Anthropic's input_tokens already excludes cache_read_input_tokens and cache_creation_input_tokens.
	if u.InputTokens > 0 {
		out.InputTokens = u.InputTokens
	}
	if u.OutputTokens > 0 {
		out.OutputTokens = u.OutputTokens
	}
	if u.CacheReadInputTokens > 0 {
		out.CacheReadTokens = u.CacheReadInputTokens
	}
	if u.CacheCreationInputTokens > 0 {
		out.CacheWriteTokens = u.CacheCreationInputTokens
	}
	finalizeTotals(out)
}

func parseAnthropicJSON(body []byte) ParsedResponse {
	var resp struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage *anthropicUsage `json:"usage"`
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
	for _, c := range resp.Content {
		if c.Type == "text" && c.Text != "" {
			sb.WriteString(c.Text)
		}
	}
	out.ResponseText = sb.String()
	if resp.Usage != nil {
		applyAnthropicUsage(*resp.Usage, &out)
	}
	return out
}

type anthropicStreamParser struct {
	res  ParsedResponse
	text streamText
}

func (p *anthropicStreamParser) FeedLine(line []byte) {
	payload, ok := extractSSEData(line)
	if !ok {
		return
	}
	var ev struct {
		Type    string `json:"type"`
		Message *struct {
			Model string          `json:"model"`
			Usage *anthropicUsage `json:"usage"`
		} `json:"message"`
		Delta *struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
		Usage *anthropicUsage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil {
		return
	}
	switch ev.Type {
	case "message_start":
		if ev.Message != nil {
			if ev.Message.Model != "" {
				p.res.Model = ev.Message.Model
			}
			if ev.Message.Usage != nil {
				applyAnthropicUsage(*ev.Message.Usage, &p.res)
			}
		}
	case "content_block_delta":
		if ev.Delta != nil && ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
			p.text.WriteString(ev.Delta.Text)
		}
	case "message_delta":
		if ev.Usage != nil {
			applyAnthropicUsage(*ev.Usage, &p.res)
		}
	case "error":
		if ev.Error != nil && ev.Error.Message != "" {
			p.res.ErrorMessage = ev.Error.Message
		}
	}
}

func (p *anthropicStreamParser) Finish() ParsedResponse {
	p.res.ResponseText = p.text.String()
	finalizeTotals(&p.res)
	return p.res
}
