package parser

import (
	"encoding/json"
	"strings"
)

func extractGeminiModelFromPath(path string) string {
	idx := strings.Index(path, "/models/")
	if idx < 0 {
		return ""
	}
	rest := path[idx+len("/models/"):]
	if colon := strings.Index(rest, ":"); colon >= 0 {
		rest = rest[:colon]
	}
	if q := strings.Index(rest, "?"); q >= 0 {
		rest = rest[:q]
	}
	return strings.TrimSpace(rest)
}

type geminiUsageMetadata struct {
	PromptTokenCount        int64 `json:"promptTokenCount"`
	CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
	CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
	ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
	TotalTokenCount         int64 `json:"totalTokenCount"`
}

func applyGeminiUsage(u geminiUsageMetadata, out *ParsedResponse) {
	uncached := u.PromptTokenCount - u.CachedContentTokenCount
	if uncached < 0 {
		uncached = 0
	}
	out.InputTokens = uncached
	out.CacheReadTokens = u.CachedContentTokenCount
	out.OutputTokens = u.CandidatesTokenCount
	out.ReasoningTokens = u.ThoughtsTokenCount
	if u.TotalTokenCount > 0 {
		out.TotalTokens = u.TotalTokenCount
	}
	finalizeTotals(out)
}

type geminiResponseChunk struct {
	ModelVersion string `json:"modelVersion"`
	Candidates   []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata *geminiUsageMetadata `json:"usageMetadata"`
	Error         *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseGeminiJSON(body []byte) ParsedResponse {
	var resp geminiResponseChunk
	var out ParsedResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return out
	}
	if resp.ModelVersion != "" {
		out.Model = resp.ModelVersion
	}
	if resp.Error != nil && resp.Error.Message != "" {
		out.ErrorMessage = resp.Error.Message
	}
	var sb strings.Builder
	for _, c := range resp.Candidates {
		for _, pt := range c.Content.Parts {
			sb.WriteString(pt.Text)
		}
	}
	out.ResponseText = sb.String()
	if resp.UsageMetadata != nil {
		applyGeminiUsage(*resp.UsageMetadata, &out)
	}
	return out
}

type geminiStreamParser struct {
	res  ParsedResponse
	text streamText
}

func (p *geminiStreamParser) FeedLine(line []byte) {
	payload, ok := extractSSEData(line)
	if !ok {
		return
	}
	var chunk geminiResponseChunk
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return
	}
	if chunk.ModelVersion != "" {
		p.res.Model = chunk.ModelVersion
	}
	if chunk.Error != nil && chunk.Error.Message != "" {
		p.res.ErrorMessage = chunk.Error.Message
	}
	for _, c := range chunk.Candidates {
		for _, pt := range c.Content.Parts {
			if pt.Text != "" {
				p.text.WriteString(pt.Text)
			}
		}
	}
	if chunk.UsageMetadata != nil {
		applyGeminiUsage(*chunk.UsageMetadata, &p.res)
	}
}

func (p *geminiStreamParser) Finish() ParsedResponse {
	p.res.ResponseText = p.text.String()
	finalizeTotals(&p.res)
	return p.res
}
