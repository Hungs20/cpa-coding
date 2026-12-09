package pricing

import (
	"strings"
	"time"
)

// ModelPricing defines per-million-token pricing in USD for a model or prefix pattern.
type ModelPricing struct {
	ModelPattern    string  `json:"model_pattern"`
	DisplayName     string  `json:"display_name"`
	Provider        string  `json:"provider"`
	Source          string  `json:"source"`
	InputPer1M      float64 `json:"input_per_1m"`
	OutputPer1M     float64 `json:"output_per_1m"`
	CacheReadPer1M  float64 `json:"cache_read_per_1m"`
	CacheWritePer1M float64 `json:"cache_write_per_1m"`
	UpdatedAt       string  `json:"updated_at"`
}

// TokenUsage represents normalized token counts for cost calculation.
type TokenUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
}

// DefaultPricing returns default USD per 1M token rates for common LLM models routed through CLIProxyAPI.
func DefaultPricing() []ModelPricing {
	now := time.Now().UTC().Format(time.RFC3339)
	list := []ModelPricing{
		// Anthropic
		{ModelPattern: "claude-opus-4-6", DisplayName: "Claude Opus 4.6", Provider: "anthropic", InputPer1M: 5.00, OutputPer1M: 25.00, CacheReadPer1M: 0.50, CacheWritePer1M: 6.25, UpdatedAt: now},
		{ModelPattern: "claude-opus-4-5", DisplayName: "Claude Opus 4.5", Provider: "anthropic", InputPer1M: 5.00, OutputPer1M: 25.00, CacheReadPer1M: 0.50, CacheWritePer1M: 6.25, UpdatedAt: now},
		{ModelPattern: "claude-opus-4", DisplayName: "Claude Opus 4", Provider: "anthropic", InputPer1M: 15.00, OutputPer1M: 75.00, CacheReadPer1M: 1.50, CacheWritePer1M: 18.75, UpdatedAt: now},
		{ModelPattern: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Provider: "anthropic", InputPer1M: 3.00, OutputPer1M: 15.00, CacheReadPer1M: 0.30, CacheWritePer1M: 3.75, UpdatedAt: now},
		{ModelPattern: "claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5", Provider: "anthropic", InputPer1M: 3.00, OutputPer1M: 15.00, CacheReadPer1M: 0.30, CacheWritePer1M: 3.75, UpdatedAt: now},
		{ModelPattern: "claude-sonnet-4", DisplayName: "Claude Sonnet 4", Provider: "anthropic", InputPer1M: 3.00, OutputPer1M: 15.00, CacheReadPer1M: 0.30, CacheWritePer1M: 3.75, UpdatedAt: now},
		{ModelPattern: "claude-3-7-sonnet", DisplayName: "Claude 3.7 Sonnet", Provider: "anthropic", InputPer1M: 3.00, OutputPer1M: 15.00, CacheReadPer1M: 0.30, CacheWritePer1M: 3.75, UpdatedAt: now},
		{ModelPattern: "claude-3-5-sonnet", DisplayName: "Claude 3.5 Sonnet", Provider: "anthropic", InputPer1M: 3.00, OutputPer1M: 15.00, CacheReadPer1M: 0.30, CacheWritePer1M: 3.75, UpdatedAt: now},
		{ModelPattern: "claude-haiku-4-5", DisplayName: "Claude Haiku 4.5", Provider: "anthropic", InputPer1M: 1.00, OutputPer1M: 5.00, CacheReadPer1M: 0.10, CacheWritePer1M: 1.25, UpdatedAt: now},
		{ModelPattern: "claude-3-5-haiku", DisplayName: "Claude 3.5 Haiku", Provider: "anthropic", InputPer1M: 0.80, OutputPer1M: 4.00, CacheReadPer1M: 0.08, CacheWritePer1M: 1.00, UpdatedAt: now},

		// OpenAI / Codex
		{ModelPattern: "gpt-5-mini", DisplayName: "GPT-5 Mini", Provider: "openai", InputPer1M: 0.25, OutputPer1M: 2.00, CacheReadPer1M: 0.025, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gpt-5", DisplayName: "GPT-5", Provider: "openai", InputPer1M: 1.25, OutputPer1M: 10.00, CacheReadPer1M: 0.125, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gpt-4.1-mini", DisplayName: "GPT-4.1 Mini", Provider: "openai", InputPer1M: 0.40, OutputPer1M: 1.60, CacheReadPer1M: 0.10, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gpt-4.1", DisplayName: "GPT-4.1", Provider: "openai", InputPer1M: 2.00, OutputPer1M: 8.00, CacheReadPer1M: 0.50, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gpt-4o-mini", DisplayName: "GPT-4o Mini", Provider: "openai", InputPer1M: 0.15, OutputPer1M: 0.60, CacheReadPer1M: 0.075, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gpt-4o", DisplayName: "GPT-4o", Provider: "openai", InputPer1M: 2.50, OutputPer1M: 10.00, CacheReadPer1M: 1.25, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "o4-mini", DisplayName: "o4-mini", Provider: "openai", InputPer1M: 1.10, OutputPer1M: 4.40, CacheReadPer1M: 0.275, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "o3", DisplayName: "o3", Provider: "openai", InputPer1M: 2.00, OutputPer1M: 8.00, CacheReadPer1M: 0.50, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "codex-mini", DisplayName: "Codex Mini", Provider: "openai", InputPer1M: 1.50, OutputPer1M: 6.00, CacheReadPer1M: 0.375, CacheWritePer1M: 0.00, UpdatedAt: now},

		// Gemini
		{ModelPattern: "gemini-2.5-pro", DisplayName: "Gemini 2.5 Pro", Provider: "gemini", InputPer1M: 1.25, OutputPer1M: 10.00, CacheReadPer1M: 0.3125, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gemini-2.5-flash", DisplayName: "Gemini 2.5 Flash", Provider: "gemini", InputPer1M: 0.30, OutputPer1M: 2.50, CacheReadPer1M: 0.075, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "gemini-2.0-flash", DisplayName: "Gemini 2.0 Flash", Provider: "gemini", InputPer1M: 0.10, OutputPer1M: 0.40, CacheReadPer1M: 0.025, CacheWritePer1M: 0.00, UpdatedAt: now},

		// DeepSeek
		{ModelPattern: "deepseek-chat", DisplayName: "DeepSeek Chat", Provider: "deepseek", InputPer1M: 0.27, OutputPer1M: 1.10, CacheReadPer1M: 0.07, CacheWritePer1M: 0.00, UpdatedAt: now},
		{ModelPattern: "deepseek-reasoner", DisplayName: "DeepSeek Reasoner", Provider: "deepseek", InputPer1M: 0.55, OutputPer1M: 2.19, CacheReadPer1M: 0.14, CacheWritePer1M: 0.00, UpdatedAt: now},
	}
	for i := range list {
		list[i].Source = "default"
	}
	return list
}

// NormalizeModel normalizes a model string by lowercasing, trimming whitespace,
// and stripping an optional provider prefix such as "anthropic/" or "models/".
func NormalizeModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if idx := strings.LastIndex(m, "/"); idx >= 0 && idx+1 < len(m) {
		m = m[idx+1:]
	}
	return m
}

// Match finds the best pricing entry for a model name using exact match first,
// then longest prefix match.
func Match(model string, catalog []ModelPricing) (ModelPricing, bool) {
	norm := NormalizeModel(model)
	if norm == "" {
		return ModelPricing{}, false
	}

	var bestPrefix ModelPricing
	bestLen := 0

	for _, entry := range catalog {
		pat := NormalizeModel(entry.ModelPattern)
		if pat == "" {
			continue
		}
		if norm == pat {
			return entry, true
		}
		if strings.HasPrefix(norm, pat) && len(pat) > bestLen {
			bestPrefix = entry
			bestLen = len(pat)
		}
	}

	if bestLen > 0 {
		return bestPrefix, true
	}
	return ModelPricing{}, false
}

// CalculateCost computes total USD cost and USD saved from cache hits.
func CalculateCost(u TokenUsage, p ModelPricing) (costUSD float64, cacheSavingsUSD float64) {
	const oneMillion = 1_000_000.0
	costUSD = (float64(u.InputTokens)*p.InputPer1M +
		float64(u.OutputTokens)*p.OutputPer1M +
		float64(u.CacheReadTokens)*p.CacheReadPer1M +
		float64(u.CacheWriteTokens)*p.CacheWritePer1M) / oneMillion

	diff := p.InputPer1M - p.CacheReadPer1M
	if diff > 0 && u.CacheReadTokens > 0 {
		cacheSavingsUSD = (float64(u.CacheReadTokens) * diff) / oneMillion
	}
	return costUSD, cacheSavingsUSD
}
