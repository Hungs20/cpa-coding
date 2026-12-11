package v8plugin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"cpadashboard/internal/pricing"
	"cpadashboard/internal/store"
	"gopkg.in/yaml.v3"
)

// Envelope is the C-ABI RPC response wrapper expected by CLIProxyAPI v8.
type Envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *EnvelopeError  `json:"error,omitempty"`
}

// EnvelopeError describes an RPC error returned across the C ABI.
type EnvelopeError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Retryable  bool   `json:"retryable,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

func (e *EnvelopeError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

// HostCaller invokes a CLIProxyAPI host callback method across the C ABI.
type HostCaller func(method string, payload []byte) ([]byte, error)

// PluginConfig holds plugin-owned settings from `plugins.configs.cpa-coding`.
type PluginConfig struct {
	DBPath           string                         `yaml:"db_path" json:"db_path"`
	MaxBodyKB        int                            `yaml:"max_body_kb" json:"max_body_kb"`
	RetentionDays    int                            `yaml:"retention_days" json:"retention_days"`
	DashboardPath    string                         `yaml:"dashboard_path" json:"dashboard_path"`
	DashboardTitle   string                         `yaml:"dashboard_title" json:"dashboard_title"`
	PricingURL       string                         `yaml:"pricing_url" json:"pricing_url"`
	PricingSyncHours int                            `yaml:"pricing_sync_hours" json:"pricing_sync_hours"`
	RedactHeaders    bool                           `yaml:"redact_headers" json:"redact_headers"`
	MaxAttempts      int                            `yaml:"max_attempts" json:"max_attempts"`
	RetryStatuses    []int                          `yaml:"retry_statuses" json:"retry_statuses"`
	ModelChains      map[string][]store.ComboTarget `yaml:"model_chains" json:"model_chains"`
	Vision           *store.VisionConfig            `yaml:"vision" json:"vision"`
}

// DefaultConfig returns sensible defaults for running inside CLIProxyAPI v8.
func DefaultConfig() PluginConfig {
	return PluginConfig{
		DBPath:           "plugins/cpa-coding/dashboard.db",
		MaxBodyKB:        2048,
		RetentionDays:    90,
		DashboardPath:    "/dashboard",
		DashboardTitle:   "CPACoding",
		PricingURL:       pricing.DefaultModelsDevURL,
		PricingSyncHours: 24,
		RedactHeaders:    true,
		MaxAttempts:      3,
		RetryStatuses:    []int{403, 429, 500, 502, 503},
	}
}

// ParsePluginConfig parses `config_yaml` bytes sent by CLIProxyAPI during plugin.register.
func ParsePluginConfig(raw []byte) (PluginConfig, error) {
	cfg := DefaultConfig()
	if len(raw) > 0 {
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return cfg, err
		}
	}
	if cfg.DBPath == "" {
		cfg.DBPath = DefaultConfig().DBPath
	}
	if cfg.MaxBodyKB <= 0 {
		cfg.MaxBodyKB = DefaultConfig().MaxBodyKB
	}
	if cfg.DashboardPath == "" {
		cfg.DashboardPath = DefaultConfig().DashboardPath
	}
	if cfg.DashboardTitle == "" {
		cfg.DashboardTitle = DefaultConfig().DashboardTitle
	}
	if cfg.PricingURL == "" {
		cfg.PricingURL = DefaultConfig().PricingURL
	}
	if cfg.PricingSyncHours <= 0 {
		cfg.PricingSyncHours = DefaultConfig().PricingSyncHours
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultConfig().MaxAttempts
	}
	if len(cfg.RetryStatuses) == 0 {
		cfg.RetryStatuses = DefaultConfig().RetryStatuses
	}
	return cfg, nil
}

// ComboRoutesFromConfig converts YAML model_chains into store.ComboRoute records.
func (c PluginConfig) ComboRoutesFromConfig() []store.ComboRoute {
	if len(c.ModelChains) == 0 {
		return nil
	}
	out := make([]store.ComboRoute, 0, len(c.ModelChains))
	for name, targets := range c.ModelChains {
		if len(targets) == 0 {
			continue
		}
		out = append(out, store.ComboRoute{
			Name:          name,
			Targets:       targets,
			MaxAttempts:   c.MaxAttempts,
			RetryStatuses: c.RetryStatuses,
			Enabled:       true,
		})
	}
	return out
}

// EnsureDBDir creates the parent directory for cfg.DBPath if it is a filesystem path.
func (c PluginConfig) EnsureDBDir() error {
	if c.DBPath == "" || c.DBPath == ":memory:" {
		return nil
	}
	dir := filepath.Dir(c.DBPath)
	if dir == "" || dir == "." {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}

// RequestInterceptRequest mirrors CLIProxyAPI pluginapi.RequestInterceptRequest.
type RequestInterceptRequest struct {
	RequestID      string         `json:"RequestID"`
	TraceID        string         `json:"TraceID"`
	SourceFormat   string         `json:"SourceFormat"`
	ToFormat       string         `json:"ToFormat"`
	Model          string         `json:"Model"`
	RequestedModel string         `json:"RequestedModel"`
	Stream         bool           `json:"Stream"`
	Headers        http.Header    `json:"Headers"`
	Body           []byte         `json:"Body"`
	Metadata       map[string]any `json:"Metadata"`
}

// ResponseInterceptRequest mirrors CLIProxyAPI pluginapi.ResponseInterceptRequest.
type ResponseInterceptRequest struct {
	Kind            string         `json:"Kind"`
	RequestID       string         `json:"RequestID"`
	TraceID         string         `json:"TraceID"`
	SourceFormat    string         `json:"SourceFormat"`
	Model           string         `json:"Model"`
	RequestedModel  string         `json:"RequestedModel"`
	Stream          bool           `json:"Stream"`
	RequestHeaders  http.Header    `json:"RequestHeaders"`
	ResponseHeaders http.Header    `json:"ResponseHeaders"`
	OriginalRequest []byte         `json:"OriginalRequest"`
	RequestBody     []byte         `json:"RequestBody"`
	Body            []byte         `json:"Body"`
	Payload         []byte         `json:"Payload"`
	StatusCode      int            `json:"StatusCode"`
	Metadata        map[string]any `json:"Metadata"`
}

// StreamChunkInterceptRequest mirrors CLIProxyAPI pluginapi.StreamChunkInterceptRequest.
type StreamChunkInterceptRequest struct {
	RequestID       string         `json:"RequestID"`
	TraceID         string         `json:"TraceID"`
	SourceFormat    string         `json:"SourceFormat"`
	Model           string         `json:"Model"`
	RequestedModel  string         `json:"RequestedModel"`
	RequestHeaders  http.Header    `json:"RequestHeaders"`
	ResponseHeaders http.Header    `json:"ResponseHeaders"`
	OriginalRequest []byte         `json:"OriginalRequest"`
	Body            []byte         `json:"Body"`
	ChunkIndex      int            `json:"ChunkIndex"`
	Metadata        map[string]any `json:"Metadata"`
}

// RequestCompletion mirrors CLIProxyAPI pluginapi.RequestCompletion delivered via request.complete.
type RequestCompletion struct {
	RequestID  string         `json:"RequestID"`
	TraceID    string         `json:"TraceID"`
	StatusCode int            `json:"StatusCode"`
	Metadata   map[string]any `json:"Metadata"`
}

// UsageRecord mirrors CLIProxyAPI pluginapi.UsageRecord.
type UsageRecord struct {
	RequestID       string        `json:"RequestID"`
	TraceID         string        `json:"TraceID"`
	Provider        string        `json:"Provider"`
	Model           string        `json:"Model"`
	Alias           string        `json:"Alias"`
	ResponseModel   string        `json:"ResponseModel"`
	APIKey          string        `json:"APIKey"`
	AuthID          string        `json:"AuthID"`
	Source          string        `json:"Source"`
	Stream          bool          `json:"Stream"`
	RequestedAt     time.Time     `json:"RequestedAt"`
	Latency         time.Duration `json:"Latency"`
	TTFT            time.Duration `json:"TTFT"`
	Failed          bool          `json:"Failed"`
	Failure         UsageFailure  `json:"Failure"`
	Detail          UsageDetail   `json:"Detail"`
	ResponseHeaders http.Header   `json:"ResponseHeaders"`
}

// UsageFailure mirrors CLIProxyAPI pluginapi.UsageFailure.
type UsageFailure struct {
	StatusCode int    `json:"StatusCode"`
	Body       string `json:"Body"`
}

// UsageDetail mirrors CLIProxyAPI pluginapi.UsageDetail.
type UsageDetail struct {
	InputTokens         int64 `json:"InputTokens"`
	OutputTokens        int64 `json:"OutputTokens"`
	ReasoningTokens     int64 `json:"ReasoningTokens"`
	CachedTokens        int64 `json:"CachedTokens"`
	CacheReadTokens     int64 `json:"CacheReadTokens"`
	CacheCreationTokens int64 `json:"CacheCreationTokens"`
	TotalTokens         int64 `json:"TotalTokens"`
}

// ManagementRequest mirrors CLIProxyAPI pluginapi.ManagementRequest.
type ManagementRequest struct {
	Method  string      `json:"Method"`
	Path    string      `json:"Path"`
	Headers http.Header `json:"Headers"`
	Query   url.Values  `json:"Query"`
	Body    []byte      `json:"Body"`
}

// ManagementResponse mirrors CLIProxyAPI pluginapi.ManagementResponse.
type ManagementResponse struct {
	StatusCode int         `json:"StatusCode"`
	Headers    http.Header `json:"Headers"`
	Body       []byte      `json:"Body"`
}

// ManagementRegistration mirrors CLIProxyAPI pluginapi.ManagementRegistration.
type ManagementRegistration struct {
	Routes    []ManagementRoute `json:"Routes"`
	Resources []ResourceRoute   `json:"Resources"`
}

// ManagementRoute mirrors CLIProxyAPI pluginapi.ManagementRoute.
type ManagementRoute struct {
	Method      string `json:"Method"`
	Path        string `json:"Path"`
	Description string `json:"Description,omitempty"`
}

// ResourceRoute mirrors CLIProxyAPI pluginapi.ResourceRoute.
type ResourceRoute struct {
	Path        string `json:"Path"`
	Menu        string `json:"Menu"`
	Description string `json:"Description,omitempty"`
}

// ModelInfo mirrors CLIProxyAPI pluginapi.ModelInfo.
type ModelInfo struct {
	ID          string `json:"ID"`
	Object      string `json:"Object"`
	Created     int64  `json:"Created"`
	OwnedBy     string `json:"OwnedBy"`
	Type        string `json:"Type"`
	DisplayName string `json:"DisplayName"`
	Name        string `json:"Name"`
	UserDefined bool   `json:"UserDefined"`
}

// ModelRegistrationResponse mirrors CLIProxyAPI pluginapi.ModelRegistrationResponse.
type ModelRegistrationResponse struct {
	Provider string      `json:"Provider"`
	Models   []ModelInfo `json:"Models"`
}

// ModelRouteRequest mirrors CLIProxyAPI pluginapi.ModelRouteRequest.
type ModelRouteRequest struct {
	PluginID           string         `json:"PluginID"`
	SourceFormat       string         `json:"SourceFormat"`
	RequestedModel     string         `json:"RequestedModel"`
	Stream             bool           `json:"Stream"`
	Alt                string         `json:"Alt"`
	Headers            http.Header    `json:"Headers"`
	Query              url.Values     `json:"Query"`
	Body               []byte         `json:"Body"`
	Metadata           map[string]any `json:"Metadata"`
	AvailableProviders []string       `json:"AvailableProviders"`
}

// ModelRouteResponse mirrors CLIProxyAPI pluginapi.ModelRouteResponse.
type ModelRouteResponse struct {
	Handled     bool   `json:"Handled"`
	TargetKind  string `json:"TargetKind"`
	Target      string `json:"Target"`
	TargetModel string `json:"TargetModel"`
	Reason      string `json:"Reason"`
}

// ExecutorRequest mirrors CLIProxyAPI rpcExecutorRequest.
type ExecutorRequest struct {
	AuthID          string         `json:"AuthID"`
	AuthProvider    string         `json:"AuthProvider"`
	Model           string         `json:"Model"`
	Format          string         `json:"Format"`
	Stream          bool           `json:"Stream"`
	Alt             string         `json:"Alt"`
	Headers         http.Header    `json:"Headers"`
	Query           url.Values     `json:"Query"`
	OriginalRequest []byte         `json:"OriginalRequest"`
	SourceFormat    string         `json:"SourceFormat"`
	Payload         []byte         `json:"Payload"`
	Metadata        map[string]any `json:"Metadata"`
	StreamID        string         `json:"stream_id,omitempty"`
	HostCallbackID  string         `json:"host_callback_id,omitempty"`
}

// ExecutorResponse mirrors CLIProxyAPI pluginapi.ExecutorResponse.
type ExecutorResponse struct {
	Payload  []byte         `json:"Payload"`
	Headers  http.Header    `json:"Headers"`
	Metadata map[string]any `json:"Metadata"`
}

// ExecutorStreamChunk mirrors CLIProxyAPI pluginapi.ExecutorStreamChunk.
type ExecutorStreamChunk struct {
	Payload []byte `json:"Payload"`
}

// ExecutorStreamResponse mirrors CLIProxyAPI rpcExecutorStreamResponse.
type ExecutorStreamResponse struct {
	Headers http.Header           `json:"headers,omitempty"`
	Chunks  []ExecutorStreamChunk `json:"chunks,omitempty"`
}

// HostModelExecutionRequest mirrors CLIProxyAPI rpcHostModelExecutionRequest.
type HostModelExecutionRequest struct {
	EntryProtocol  string      `json:"entry_protocol"`
	ExitProtocol   string      `json:"exit_protocol"`
	Model          string      `json:"model"`
	Stream         bool        `json:"stream"`
	Body           []byte      `json:"body"`
	Headers        http.Header `json:"headers"`
	Query          url.Values  `json:"query"`
	Alt            string      `json:"alt"`
	ForcedProvider string      `json:"forced_provider,omitempty"`
	CallerScope    string      `json:"caller_scope,omitempty"`
	HostCallbackID string      `json:"host_callback_id,omitempty"`
}

// HostModelExecutionResponse mirrors CLIProxyAPI pluginapi.HostModelExecutionResponse.
type HostModelExecutionResponse struct {
	StatusCode int         `json:"status_code"`
	Headers    http.Header `json:"headers"`
	Body       []byte      `json:"body"`
}

// HostModelStreamResponse mirrors CLIProxyAPI pluginapi.HostModelStreamResponse.
type HostModelStreamResponse struct {
	StatusCode int         `json:"status_code"`
	Headers    http.Header `json:"headers"`
	StreamID   string      `json:"stream_id"`
}

// HostModelStreamReadRequest mirrors CLIProxyAPI pluginapi.HostModelStreamReadRequest.
type HostModelStreamReadRequest struct {
	StreamID string `json:"stream_id"`
}

// HostModelStreamReadResponse mirrors CLIProxyAPI pluginapi.HostModelStreamReadResponse.
type HostModelStreamReadResponse struct {
	Payload []byte `json:"payload"`
	Error   string `json:"error"`
	Done    bool   `json:"done"`
}

// HostModelStreamCloseRequest mirrors CLIProxyAPI pluginapi.HostModelStreamCloseRequest.
type HostModelStreamCloseRequest struct {
	StreamID string `json:"stream_id"`
}

// HostStreamEmitRequest mirrors CLIProxyAPI rpcStreamEmitRequest.
type HostStreamEmitRequest struct {
	StreamID    string         `json:"stream_id"`
	Payload     []byte         `json:"payload,omitempty"`
	Error       string         `json:"error,omitempty"`
	ErrorDetail *EnvelopeError `json:"error_detail,omitempty"`
}

// HostStreamCloseRequest mirrors CLIProxyAPI rpcStreamCloseRequest.
type HostStreamCloseRequest struct {
	StreamID    string         `json:"stream_id"`
	Error       string         `json:"error,omitempty"`
	ErrorDetail *EnvelopeError `json:"error_detail,omitempty"`
}

// HostAuthModelsResponse mirrors CLIProxyAPI pluginapi.HostAuthModelsResponse.
type HostAuthModelsResponse struct {
	Credentials []HostAuthModels `json:"credentials"`
}

// HostAuthModels mirrors CLIProxyAPI pluginapi.HostAuthModels.
type HostAuthModels struct {
	ID        string   `json:"id"`
	AuthIndex string   `json:"auth_index"`
	Provider  string   `json:"provider"`
	Models    []string `json:"models"`
}

// AvailableModel represents a deduplicated live model discovered from CLIProxyAPI credentials.
type AvailableModel struct {
	Model     string   `json:"model"`
	Providers []string `json:"providers"`
}

// TargetHealth tracks runtime success/failure counts and active cooldown for a combo target.
type TargetHealth struct {
	Model                string `json:"model"`
	SuccessCount         int64  `json:"success_count"`
	FailureCount         int64  `json:"failure_count"`
	LastStatus           int    `json:"last_status,omitempty"`
	LastError            string `json:"last_error,omitempty"`
	CooldownUntil        string `json:"cooldown_until,omitempty"`
	CooldownRemainingSec int64  `json:"cooldown_remaining_sec"`
}

func formatRetryError(status int, body []byte) *EnvelopeError {
	msg := fmt.Sprintf("combo router target failed with HTTP %d", status)
	if len(body) > 0 {
		msg = string(body)
	}
	return &EnvelopeError{
		Code:       "combo_target_failed",
		Message:    msg,
		HTTPStatus: status,
	}
}
