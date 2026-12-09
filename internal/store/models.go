package store

import "strings"

import "time"

// RequestLog represents a complete proxied request and response record stored in SQLite.
type RequestLog struct {
	ID               int64   `json:"id"`
	CreatedAt        string  `json:"created_at"`
	Method           string  `json:"method"`
	Path             string  `json:"path"`
	Protocol         string  `json:"protocol"`
	Provider         string  `json:"provider"`
	AuthID           string  `json:"auth_id"`
	Model            string  `json:"model"`
	APIKeyMasked     string  `json:"api_key_masked"`
	StatusCode       int     `json:"status_code"`
	IsStream         bool    `json:"is_stream"`
	LatencyMs        int64   `json:"latency_ms"`
	TTFTMs           int64   `json:"ttft_ms"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd"`
	RequestHeaders   string  `json:"request_headers"`
	RequestBody      string  `json:"request_body"`
	ResponseHeaders  string  `json:"response_headers"`
	ResponseBody     string  `json:"response_body"`
	ResponseText     string  `json:"response_text"`
	ErrorMessage     string  `json:"error_message"`
}

// RequestLogListItem is a lightweight projection of RequestLog without raw headers/bodies.
type RequestLogListItem struct {
	ID               int64   `json:"id"`
	CreatedAt        string  `json:"created_at"`
	Method           string  `json:"method"`
	Path             string  `json:"path"`
	Protocol         string  `json:"protocol"`
	Provider         string  `json:"provider"`
	AuthID           string  `json:"auth_id"`
	Model            string  `json:"model"`
	APIKeyMasked     string  `json:"api_key_masked"`
	StatusCode       int     `json:"status_code"`
	IsStream         bool    `json:"is_stream"`
	LatencyMs        int64   `json:"latency_ms"`
	TTFTMs           int64   `json:"ttft_ms"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd"`
	ErrorMessage     string  `json:"error_message"`
}

// OverviewStats aggregates metrics across a time window.
type OverviewStats struct {
	TotalRequests         int64   `json:"total_requests"`
	ErrorCount            int64   `json:"error_count"`
	TotalInputTokens      int64   `json:"total_input_tokens"`
	TotalOutputTokens     int64   `json:"total_output_tokens"`
	TotalCacheReadTokens  int64   `json:"total_cache_read_tokens"`
	TotalCacheWriteTokens int64   `json:"total_cache_write_tokens"`
	TotalReasoningTokens  int64   `json:"total_reasoning_tokens"`
	TotalTokens           int64   `json:"total_tokens"`
	TotalCostUSD          float64 `json:"total_cost_usd"`
	TotalCacheSavingsUSD  float64 `json:"total_cache_savings_usd"`
	CacheHitRate          float64 `json:"cache_hit_rate"`
	AvgLatencyMs          float64 `json:"avg_latency_ms"`
	AvgTTFTMs             float64 `json:"avg_ttft_ms"`
}

// TimeSeriesPoint represents aggregated tokens, cost, and request counts for a time bucket.
type TimeSeriesPoint struct {
	Bucket           string  `json:"bucket"`
	Requests         int64   `json:"requests"`
	Errors           int64   `json:"errors"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd"`
}

// ModelBreakdown summarizes usage and cost per model.
type ModelBreakdown struct {
	Model            string  `json:"model"`
	Requests         int64   `json:"requests"`
	Errors           int64   `json:"errors"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd"`
	CacheHitRate     float64 `json:"cache_hit_rate"`
	AvgLatencyMs     float64 `json:"avg_latency_ms"`
}

// ProviderBreakdown summarizes usage and cost per upstream provider.
type ProviderBreakdown struct {
	Provider         string  `json:"provider"`
	ModelsCount      int64   `json:"models_count"`
	Requests         int64   `json:"requests"`
	Errors           int64   `json:"errors"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd"`
	CacheHitRate     float64 `json:"cache_hit_rate"`
	AvgLatencyMs     float64 `json:"avg_latency_ms"`
}

// QueryFilter specifies filter and pagination parameters for listing request logs.
type QueryFilter struct {
	Query       string
	Model       string
	Provider    string
	Protocol    string
	StatusGroup string // "", "2xx", "4xx", "5xx", "err"
	Since       *time.Time
	Until       *time.Time
	Limit       int
	Offset      int
}

// ComboTarget represents one fallback hop inside a combo router chain.
type ComboTarget struct {
	Model    string `json:"model" yaml:"model"`
	Weight   int    `json:"weight" yaml:"weight,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"`
	Protocol string `json:"protocol,omitempty" yaml:"protocol,omitempty"`
}

// IsEnabled reports whether this target is active (nil defaults to true).
func (t ComboTarget) IsEnabled() bool {
	return t.Enabled == nil || *t.Enabled
}

// ComboRoute defines a virtual model alias backed by an ordered fallback chain of targets.
type ComboRoute struct {
	Name            string        `json:"name"`
	Description     string        `json:"description"`
	Strategy        string        `json:"strategy"`
	Targets         []ComboTarget `json:"targets"`
	MaxAttempts     int           `json:"max_attempts"`
	RetryStatuses   []int         `json:"retry_statuses"`
	CooldownSeconds int           `json:"cooldown_seconds"`
	Enabled         bool          `json:"enabled"`
	UpdatedAt       string        `json:"updated_at"`
}

// HasEnabledTargets reports whether the route has a usable target.
func (r ComboRoute) HasEnabledTargets() bool {
	for _, target := range r.Targets {
		if target.IsEnabled() && strings.TrimSpace(target.Model) != "" {
			return true
		}
	}
	return false
}

// VisionConfig configures automatic routing of image/vision requests to vision-capable models.
type VisionConfig struct {
	Enabled         bool          `json:"enabled" yaml:"enabled"`
	Strategy        string        `json:"strategy" yaml:"strategy"`
	Targets         []ComboTarget `json:"targets" yaml:"targets"`
	BypassModels    []string      `json:"bypass_models" yaml:"bypass_models"`
	MaxAttempts     int           `json:"max_attempts" yaml:"max_attempts"`
	RetryStatuses   []int         `json:"retry_statuses" yaml:"retry_statuses"`
	CooldownSeconds int           `json:"cooldown_seconds" yaml:"cooldown_seconds"`
	UpdatedAt       string        `json:"updated_at"`
}
