package v8plugin

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"cpadashboard/internal/parser"
	"cpadashboard/internal/pricing"
	"cpadashboard/internal/store"
)

// Version is injected at build time: -ldflags "-X cpadashboard/internal/v8plugin.Version=0.1.0".
var Version = "0.1.0"

// rpcSchema 6 matches CLIProxyAPI v8 and preserves unescaped JSON in management responses.
const rpcSchema uint32 = 6

// Instance is the singleton plugin instance managed across the C ABI boundary.
type Instance struct {
	mu          sync.RWMutex
	cfg         PluginConfig
	store       *store.Store
	cache       *PayloadCache
	flow        *FlowTracker
	comboHealth *ComboHealthTracker
	hostCaller  HostCaller
	htmlContent []byte

	syncMu       sync.RWMutex
	syncing      bool
	lastSyncAt   string
	lastSyncErr  string
	syncedModels int
	syncStopCh   chan struct{}
}

var (
	singleton *Instance
	once      sync.Once
)

// GetInstance returns the singleton plugin instance.
func GetInstance() *Instance {
	once.Do(func() {
		singleton = &Instance{
			cfg:         DefaultConfig(),
			cache:       NewPayloadCache(DefaultConfig().MaxBodyKB),
			flow:        NewFlowTracker(),
			comboHealth: NewComboHealthTracker(),
		}
	})
	return singleton
}

// SetEmbeddedHTML sets the single-file dashboard HTML embedded via //go:embed.
func (p *Instance) SetEmbeddedHTML(html []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.htmlContent = html
}

// SetHostCaller registers the C-ABI callback bridge used by Combo Router to invoke CLIProxyAPI host methods.
func (p *Instance) SetHostCaller(caller HostCaller) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hostCaller = caller
}

// HandleCall routes incoming CLIProxyAPI v8 C-ABI RPC methods.
func (p *Instance) HandleCall(method string, payload []byte) ([]byte, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		return p.handleRegister(payload)
	case "plugin.quiesce":
		p.stopPricingSync()
		return okEnvelope(struct{}{})
	case "plugin.shutdown":
		p.handleShutdown()
		return okEnvelope(struct{}{})
	case "model.register":
		return p.handleModelRegister()
	case "model.route":
		return p.handleModelRoute(payload)
	case "executor.identifier":
		return p.handleExecutorIdentifier()
	case "executor.execute":
		return p.handleExecutorExecute(payload)
	case "executor.execute_stream":
		return p.handleExecutorExecuteStream(payload)
	case "request.intercept_before":
		return p.handleRequestIntercept(payload, true)
	case "request.intercept_after":
		return p.handleRequestIntercept(payload, false)
	case "request.complete":
		return p.handleRequestComplete(payload)
	case "response.intercept_after":
		return p.handleResponseIntercept(payload)
	case "response.intercept_stream_chunk":
		return p.handleStreamChunkIntercept(payload)
	case "usage.handle":
		return p.handleUsage(payload)
	case "management.register":
		return p.handleManagementRegister()
	case "management.handle":
		return p.handleManagementHandle(payload)
	default:
		return errorEnvelope("unknown_method", "unknown method: "+method), nil
	}
}

type registerRequest struct {
	ConfigYAML    []byte `json:"config_yaml"`
	SchemaVersion uint32 `json:"schema_version"`
}

type registerResponse struct {
	SchemaVersion uint32               `json:"schema_version"`
	Metadata      metadataResponse     `json:"metadata"`
	Capabilities  capabilitiesResponse `json:"capabilities"`
}

type capabilitiesResponse struct {
	ModelRegistrar         bool     `json:"model_registrar"`
	ModelRouter            bool     `json:"model_router"`
	Executor               bool     `json:"executor"`
	ExecutorModelScope     string   `json:"executor_model_scope,omitempty"`
	ExecutorInputFormats   []string `json:"executor_input_formats,omitempty"`
	ExecutorOutputFormats  []string `json:"executor_output_formats,omitempty"`
	RequestInterceptor     bool     `json:"request_interceptor"`
	RequestLifecyclePlugin bool     `json:"request_lifecycle_plugin"`
	ResponseInterceptor    bool     `json:"response_interceptor"`
	StreamChunkInterceptor bool     `json:"response_stream_interceptor"`
	UsagePlugin            bool     `json:"usage_plugin"`
	ManagementAPI          bool     `json:"management_api"`
}

type metadataResponse struct {
	Name             string            `json:"Name"`
	Version          string            `json:"Version"`
	Author           string            `json:"Author"`
	GitHubRepository string            `json:"GitHubRepository"`
	Logo             string            `json:"Logo"`
	ConfigFields     []configFieldInfo `json:"ConfigFields"`
}

type configFieldInfo struct {
	Name        string `json:"Name"`
	Type        string `json:"Type"`
	Default     any    `json:"Default,omitempty"`
	Description string `json:"Description"`
}

var configFields = []configFieldInfo{
	{Name: "db_path", Type: "string", Default: "plugins/cpa-coding/dashboard.db", Description: "SQLite database file path"},
	{Name: "max_body_kb", Type: "integer", Default: 2048, Description: "Max request/response body size in KB stored per request"},
	{Name: "retention_days", Type: "integer", Default: 90, Description: "Auto-prune logs older than N days (0 disables pruning)"},
	{Name: "dashboard_path", Type: "string", Default: "/dashboard", Description: "Management resource mount path"},
	{Name: "dashboard_title", Type: "string", Default: "CPACoding", Description: "Menu title in Management Center"},
	{Name: "pricing_url", Type: "string", Default: pricing.DefaultModelsDevURL, Description: "Dynamic model pricing JSON endpoint (models.dev)"},
	{Name: "pricing_sync_hours", Type: "integer", Default: 24, Description: "Auto-refresh interval in hours for models.dev pricing"},
	{Name: "redact_headers", Type: "boolean", Default: true, Description: "Mask sensitive Authorization/API-Key headers in stored logs"},
	{Name: "max_attempts", Type: "integer", Default: 3, Description: "Default max fallback attempts per combo router chain"},
	{Name: "retry_statuses", Type: "array", Default: []int{403, 429, 500, 502, 503}, Description: "HTTP statuses triggering fallback to the next target"},
	{Name: "model_chains", Type: "object", Default: map[string]any{}, Description: "Combo router fallback chains keyed by virtual model alias"},
}

func (p *Instance) handleRegister(payload []byte) ([]byte, error) {
	var req registerRequest
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			return errorEnvelope("invalid_request", err.Error()), nil
		}
	}
	cfg, err := ParsePluginConfig(req.ConfigYAML)
	if err != nil {
		return errorEnvelope("invalid_config", err.Error()), nil
	}
	if err := p.apply(cfg); err != nil {
		log.Printf("[cpa-coding] open storage %s failed: %v", cfg.DBPath, err)
		return errorEnvelope("storage_unavailable", err.Error()), nil
	}

	return okEnvelope(registerResponse{
		SchemaVersion: rpcSchema,
		Metadata: metadataResponse{
			Name:             "cpa-coding",
			Version:          Version,
			Author:           "Hungs20",
			GitHubRepository: "https://github.com/Hungs20/cpa-coding",
			ConfigFields:     configFields,
		},
		Capabilities: capabilitiesResponse{
			ModelRegistrar:         true,
			ModelRouter:            true,
			Executor:               true,
			ExecutorModelScope:     "static",
			ExecutorInputFormats:   []string{"openai", "openai-response", "claude", "gemini"},
			ExecutorOutputFormats:  []string{"openai", "openai-response", "claude", "gemini"},
			RequestInterceptor:     true,
			RequestLifecyclePlugin: true,
			ResponseInterceptor:    true,
			StreamChunkInterceptor: true,
			UsagePlugin:            true,
			ManagementAPI:          true,
		},
	})
}

func (p *Instance) apply(cfg PluginConfig) error {
	p.mu.Lock()
	resetCapture := p.store == nil || cfg.DBPath != p.cfg.DBPath || cfg.MaxBodyKB != p.cfg.MaxBodyKB
	if p.store == nil || cfg.DBPath != p.cfg.DBPath {
		if err := cfg.EnsureDBDir(); err != nil {
			p.mu.Unlock()
			return err
		}
		st, err := store.Open(cfg.DBPath)
		if err != nil {
			p.mu.Unlock()
			return err
		}
		if p.store != nil {
			_ = p.store.Close()
		}
		p.store = st
		log.Printf("[cpa-coding] SQLite opened at %s", cfg.DBPath)
	}
	p.stopPricingSync()
	if cfg.DBPath != p.cfg.DBPath || cfg.PricingURL != p.cfg.PricingURL {
		p.syncMu.Lock()
		p.lastSyncAt, p.lastSyncErr, p.syncedModels = "", "", 0
		p.syncMu.Unlock()
	}
	p.cfg = cfg
	if resetCapture || p.cache == nil {
		p.cache = NewPayloadCache(cfg.MaxBodyKB)
	}
	if p.comboHealth == nil {
		p.comboHealth = NewComboHealthTracker()
	}
	if routes := cfg.ComboRoutesFromConfig(); len(routes) > 0 && p.store != nil {
		seedCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = p.store.SeedComboRoutesFromConfig(seedCtx, routes)
		cancel()
	}
	if cfg.Vision != nil && len(cfg.Vision.Targets) > 0 && p.store != nil {
		seedCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = p.store.SeedVisionConfigFromYAML(seedCtx, *cfg.Vision)
		cancel()
	}
	p.mu.Unlock()

	p.startPricingSync(cfg)
	return nil
}

func (p *Instance) startPricingSync(cfg PluginConfig) {
	stopCh := make(chan struct{})
	p.syncMu.Lock()
	p.syncStopCh = stopCh
	p.syncMu.Unlock()

	interval := time.Duration(cfg.PricingSyncHours) * time.Hour
	if interval <= 0 {
		interval = 24 * time.Hour
	}

	go func() {
		// Initial async sync (skip if another sync is active or completed within 5 minutes)
		p.syncMu.RLock()
		inFlight := p.syncing
		recentSync := false
		if p.lastSyncAt != "" {
			if t, err := time.Parse(time.RFC3339, p.lastSyncAt); err == nil && time.Since(t) < 5*time.Minute {
				recentSync = true
			}
		}
		p.syncMu.RUnlock()

		if !inFlight && !recentSync {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			_, _, _, _ = p.syncModelsDevNow(ctx)
			cancel()
		}

		pruneCtx, pruneCancel := context.WithTimeout(context.Background(), 5*time.Second)
		p.pruneExpiredLogs(pruneCtx)
		pruneCancel()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				_, _, _, _ = p.syncModelsDevNow(ctx)
				cancel()

				pCtx, pCancel := context.WithTimeout(context.Background(), 5*time.Second)
				p.pruneExpiredLogs(pCtx)
				pCancel()
			}
		}
	}()
}

func (p *Instance) stopPricingSync() {
	p.syncMu.Lock()
	if p.syncStopCh != nil {
		close(p.syncStopCh)
		p.syncStopCh = nil
	}
	p.syncMu.Unlock()
}

func (p *Instance) pruneExpiredLogs(ctx context.Context) {
	p.mu.RLock()
	st := p.store
	days := p.cfg.RetentionDays
	p.mu.RUnlock()
	if st == nil || days <= 0 {
		return
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	if deleted, err := st.ClearRequests(ctx, &cutoff); err == nil && deleted > 0 {
		log.Printf("[cpa-coding] pruned %d request logs older than %d days", deleted, days)
	}
}

func (p *Instance) syncModelsDevNow(ctx context.Context) (int, int, int64, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.syncModelsDevLocked(ctx)
}

// syncModelsDevLocked requires the caller to hold p.mu for reading.
func (p *Instance) syncModelsDevLocked(ctx context.Context) (fetched int, synced int, recalculated int64, err error) {
	p.syncMu.Lock()
	if p.syncing {
		p.syncMu.Unlock()
		return 0, 0, 0, nil
	}
	p.syncing = true
	p.syncMu.Unlock()
	defer func() {
		p.syncMu.Lock()
		p.syncing = false
		p.syncMu.Unlock()
	}()

	st := p.store
	pricingURL := p.cfg.PricingURL
	if st == nil {
		return 0, 0, 0, nil
	}

	entries, err := pricing.FetchModelsDev(ctx, pricingURL)
	if err != nil {
		p.syncMu.Lock()
		p.lastSyncErr = err.Error()
		p.syncMu.Unlock()
		log.Printf("[cpa-coding] models.dev sync failed: %v", err)
		return 0, 0, 0, err
	}

	synced, err = st.SyncModelsDevPricing(ctx, entries)
	if err != nil {
		p.syncMu.Lock()
		p.lastSyncErr = err.Error()
		p.syncMu.Unlock()
		return len(entries), 0, 0, err
	}

	recalculated, _ = st.RecalculateCosts(ctx)

	p.syncMu.Lock()
	p.lastSyncAt = time.Now().UTC().Format(time.RFC3339)
	p.lastSyncErr = ""
	p.syncedModels = len(entries)
	p.syncMu.Unlock()

	log.Printf("[cpa-coding] synced %d models from models.dev (%d updated/inserted, %d logs recalculated)", len(entries), synced, recalculated)
	return len(entries), synced, recalculated, nil
}

// syncStatusLocked requires the caller to hold p.mu for reading.
func (p *Instance) syncStatusLocked() SyncStatus {
	p.syncMu.RLock()
	defer p.syncMu.RUnlock()
	return SyncStatus{
		PricingURL:   p.cfg.PricingURL,
		LastSyncAt:   p.lastSyncAt,
		LastSyncErr:  p.lastSyncErr,
		SyncedModels: p.syncedModels,
	}
}

func (p *Instance) handleRequestIntercept(payload []byte, isBefore bool) ([]byte, error) {
	var req RequestInterceptRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return okEnvelope(struct{}{})
	}
	p.mu.RLock()
	cache := p.cache
	flow := p.flow
	p.mu.RUnlock()
	if cache != nil {
		cache.RecordRequest(req, isBefore)
	}
	if flow != nil {
		if key := correlationKey(req.TraceID, req.RequestID, req.Metadata); key != "" {
			modelHint := strings.TrimSpace(req.Model)
			if modelHint == "" {
				modelHint = strings.TrimSpace(req.RequestedModel)
			}
			providerHint := strings.TrimSpace(req.ToFormat)
			if req.Metadata != nil {
				if pv, ok := req.Metadata["provider"].(string); ok && strings.TrimSpace(pv) != "" {
					providerHint = strings.TrimSpace(pv)
				}
			}
			proto := protocolFromFormat(req.SourceFormat)
			if proto == parser.ProtocolOther {
				proto = protocolFromFormat(req.ToFormat)
			}
			flow.Start(key, modelHint, providerHint, string(proto))
		}
	}
	return okEnvelope(struct{}{})
}

func flushCapturedPayloads(st *store.Store, cfg PluginConfig, logID int64, captured *CapturedPayload, wireParsed parser.ParsedResponse) {
	if logID <= 0 || st == nil || captured == nil {
		return
	}
	reqHeaders := serializeHeaders(captured.RequestHeaders, cfg.RedactHeaders)
	reqBody := string(captured.RequestBody)
	respHeaders := serializeHeaders(captured.ResponseHeaders, cfg.RedactHeaders)
	respBody := captured.ResponseBuf.String()
	if captured.RespTruncated {
		respBody += "\n... [truncated]"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := st.UpdateRequestPayloads(ctx, logID, reqHeaders, reqBody, respHeaders, respBody, wireParsed.ResponseText); err != nil {
		log.Printf("[cpa-coding] update request payloads id=%d failed: %v", logID, err)
	}
	cancel()
}

func (p *Instance) handleResponseIntercept(payload []byte) ([]byte, error) {
	var resp ResponseInterceptRequest
	if err := json.Unmarshal(payload, &resp); err != nil {
		return okEnvelope(struct{}{})
	}
	p.mu.RLock()
	st := p.store
	cache := p.cache
	cfg := p.cfg
	p.mu.RUnlock()
	if cache != nil {
		logID, captured, wireParsed := cache.RecordResponse(resp)
		flushCapturedPayloads(st, cfg, logID, captured, wireParsed)
	}
	return okEnvelope(struct{}{})
}

func (p *Instance) handleStreamChunkIntercept(payload []byte) ([]byte, error) {
	var chunk StreamChunkInterceptRequest
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return okEnvelope(struct{}{})
	}
	p.mu.RLock()
	cache := p.cache
	p.mu.RUnlock()
	if cache != nil {
		cache.RecordStreamChunk(chunk)
	}
	return okEnvelope(struct{}{})
}

func (p *Instance) handleRequestComplete(payload []byte) ([]byte, error) {
	var comp RequestCompletion
	if err := json.Unmarshal(payload, &comp); err != nil {
		return okEnvelope(struct{}{})
	}
	p.mu.RLock()
	st := p.store
	cache := p.cache
	flow := p.flow
	cfg := p.cfg
	p.mu.RUnlock()

	if flow != nil {
		flow.End(
			correlationKey(comp.TraceID, comp.RequestID, comp.Metadata),
			"r:"+strings.TrimSpace(comp.RequestID),
		)
	}
	if cache == nil {
		return okEnvelope(struct{}{})
	}
	logID, captured, wireParsed := cache.Complete(comp.TraceID, comp.RequestID, comp.Metadata)
	flushCapturedPayloads(st, cfg, logID, captured, wireParsed)
	return okEnvelope(struct{}{})
}

func (p *Instance) handleUsage(payload []byte) ([]byte, error) {
	var rec UsageRecord
	if err := json.Unmarshal(payload, &rec); err != nil {
		return errorEnvelope("invalid_usage_record", err.Error()), nil
	}

	p.mu.RLock()
	st := p.store
	cache := p.cache
	flow := p.flow
	cfg := p.cfg
	p.mu.RUnlock()

	if st == nil {
		return okEnvelope(struct{}{})
	}

	var captured *CapturedPayload
	var wireParsed parser.ParsedResponse
	corrKeys := correlationKeys(rec.TraceID, rec.RequestID, nil)
	corrKey := ""
	if len(corrKeys) > 0 {
		corrKey = corrKeys[0]
	}
	if cache != nil && len(corrKeys) > 0 {
		captured, wireParsed = cache.SnapshotForUsage(corrKeys, strings.TrimSpace(rec.Model))
	}

	model := strings.TrimSpace(rec.ResponseModel)
	if model == "" {
		model = strings.TrimSpace(rec.Alias)
	}
	if model == "" {
		model = strings.TrimSpace(rec.Model)
	}
	if model == "" && captured != nil {
		model = strings.TrimSpace(captured.RequestedModel)
	}
	if model == "" {
		model = strings.TrimSpace(wireParsed.Model)
	}

	protocol := parser.ProtocolOther
	if captured != nil && captured.Protocol != "" && captured.Protocol != parser.ProtocolOther {
		protocol = captured.Protocol
	} else {
		protocol = protocolFromProviderOrModel(rec.Provider, model)
	}

	cacheRead := rec.Detail.CacheReadTokens
	if rec.Detail.CachedTokens > cacheRead {
		cacheRead = rec.Detail.CachedTokens
	}
	cacheWrite := rec.Detail.CacheCreationTokens

	var uncachedInput int64
	if isIndependentInputProvider(rec.Provider, protocol) {
		uncachedInput = rec.Detail.InputTokens
	} else {
		uncachedInput = rec.Detail.InputTokens - cacheRead - cacheWrite
		if uncachedInput < 0 {
			uncachedInput = 0
		}
	}

	outputTokens := rec.Detail.OutputTokens
	reasoningTokens := rec.Detail.ReasoningTokens
	totalTokens := uncachedInput + cacheRead + cacheWrite + outputTokens

	// Fallback to wire-parsed counts if CLIProxyAPI UsageDetail was zero
	if totalTokens == 0 && wireParsed.TotalTokens > 0 {
		uncachedInput = wireParsed.InputTokens
		cacheRead = wireParsed.CacheReadTokens
		cacheWrite = wireParsed.CacheWriteTokens
		outputTokens = wireParsed.OutputTokens
		reasoningTokens = wireParsed.ReasoningTokens
		totalTokens = wireParsed.TotalTokens
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var costUSD, savingsUSD float64
	if model != "" {
		if catalog, err := st.ListPricing(ctx); err == nil {
			if matched, ok := pricing.Match(model, catalog); ok {
				costUSD, savingsUSD = pricing.CalculateCost(pricing.TokenUsage{
					InputTokens:      uncachedInput,
					OutputTokens:     outputTokens,
					CacheReadTokens:  cacheRead,
					CacheWriteTokens: cacheWrite,
				}, matched)
			}
		}
	}

	statusCode := http.StatusOK
	if rec.Failed {
		if rec.Failure.StatusCode > 0 {
			statusCode = rec.Failure.StatusCode
		} else {
			statusCode = http.StatusBadGateway
		}
	} else if captured != nil && captured.StatusCode > 0 {
		statusCode = captured.StatusCode
	}

	errMsg := strings.TrimSpace(rec.Failure.Body)
	if errMsg == "" {
		errMsg = wireParsed.ErrorMessage
	}

	reqHeaders := "{}"
	reqBody := ""
	respHeaders := "{}"
	respBody := ""
	if captured != nil {
		reqHeaders = serializeHeaders(captured.RequestHeaders, cfg.RedactHeaders)
		reqBody = string(captured.RequestBody)
		if len(captured.ResponseHeaders) > 0 {
			respHeaders = serializeHeaders(captured.ResponseHeaders, cfg.RedactHeaders)
		} else if len(rec.ResponseHeaders) > 0 {
			respHeaders = serializeHeaders(rec.ResponseHeaders, cfg.RedactHeaders)
		}
		respBody = captured.ResponseBuf.String()
		if captured.RespTruncated {
			respBody += "\n... [truncated]"
		}
	} else if len(rec.ResponseHeaders) > 0 {
		respHeaders = serializeHeaders(rec.ResponseHeaders, cfg.RedactHeaders)
	}

	authID := strings.TrimSpace(rec.Source)
	if authID == "" {
		authID = strings.TrimSpace(rec.AuthID)
	}

	createdAt := rec.RequestedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	insertedID, err := st.InsertRequest(ctx, &store.RequestLog{
		CreatedAt:        createdAt.UTC().Format(time.RFC3339Nano),
		Method:           http.MethodPost,
		Path:             protocolPath(protocol),
		Protocol:         string(protocol),
		Provider:         strings.TrimSpace(rec.Provider),
		AuthID:           authID,
		Model:            model,
		APIKeyMasked:     maskSecret(rec.APIKey),
		StatusCode:       statusCode,
		IsStream:         rec.Stream,
		LatencyMs:        rec.Latency.Milliseconds(),
		TTFTMs:           rec.TTFT.Milliseconds(),
		InputTokens:      uncachedInput,
		OutputTokens:     outputTokens,
		CacheReadTokens:  cacheRead,
		CacheWriteTokens: cacheWrite,
		ReasoningTokens:  reasoningTokens,
		TotalTokens:      totalTokens,
		CostUSD:          costUSD,
		CacheSavingsUSD:  savingsUSD,
		RequestHeaders:   reqHeaders,
		RequestBody:      reqBody,
		ResponseHeaders:  respHeaders,
		ResponseBody:     respBody,
		ResponseText:     wireParsed.ResponseText,
		ErrorMessage:     errMsg,
	})
	if err != nil {
		log.Printf("[cpa-coding] insert request log failed: %v", err)
	} else {
		if cache != nil && len(corrKeys) > 0 {
			lateCaptured, lateParsed := cache.AttachLogIDAny(corrKeys, insertedID)
			if lateCaptured != nil && lateCaptured.ResponseBuf.Len() > len(respBody) {
				flushCapturedPayloads(st, cfg, insertedID, lateCaptured, lateParsed)
				respBody = lateCaptured.ResponseBuf.String()
			}
		}
		if !rec.Failed && respBody == "" {
			log.Printf("[cpa-coding] usage empty 2xx id=%d model=%q trace=%q req=%q captured=%v reqBodyLen=%d cacheLen=%d cache=%s", insertedID, model, rec.TraceID, rec.RequestID, captured != nil, len(reqBody), cache.Len(), cache.DebugSummary())
		}
	}

	if flow != nil {
		flowKeys := []string{corrKey}
		if rID := strings.TrimSpace(rec.RequestID); rID != "" {
			flowKeys = append(flowKeys, "r:"+rID)
		}
		if tID := strings.TrimSpace(rec.TraceID); tID != "" {
			flowKeys = append(flowKeys, "t:"+tID)
		}
		flow.Complete(flowKeys, RecentFlow{
			Model:       model,
			Provider:    strings.TrimSpace(rec.Provider),
			Protocol:    string(protocol),
			StatusCode:  statusCode,
			LatencyMs:   rec.Latency.Milliseconds(),
			TotalTokens: totalTokens,
			CostUSD:     costUSD,
			IsStream:    rec.Stream,
			Timestamp:   time.Now().UTC().Format(time.RFC3339),
		})
	}

	return okEnvelope(struct{}{})
}

func (p *Instance) handleManagementRegister() ([]byte, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	return okEnvelope(ManagementRegistration{
		Resources: []ResourceRoute{{
			Path:        cfg.DashboardPath,
			Menu:        cfg.DashboardTitle,
			Description: "Tokens, prompt cache, USD spend & request/response inspector",
		}},
		Routes: managementRoutes(),
	})
}

func (p *Instance) handleManagementHandle(payload []byte) ([]byte, error) {
	var req ManagementRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return errorEnvelope("invalid_management_request", err.Error()), nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return okEnvelope(p.handleManagementLocked(req))
}

func (p *Instance) handleShutdown() {
	p.stopPricingSync()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.store != nil {
		_ = p.store.Close()
		p.store = nil
	}
	log.Printf("[cpa-coding] shutdown completed")
}

func isIndependentInputProvider(provider string, proto parser.Protocol) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	if strings.Contains(p, "claude") || strings.Contains(p, "anthropic") {
		return true
	}
	return proto == parser.ProtocolAnthropic
}

func protocolFromProviderOrModel(provider, model string) parser.Protocol {
	p := strings.ToLower(provider)
	m := strings.ToLower(model)
	switch {
	case strings.Contains(p, "claude") || strings.Contains(p, "anthropic") || strings.Contains(m, "claude"):
		return parser.ProtocolAnthropic
	case strings.Contains(p, "gemini") || strings.Contains(p, "antigravity") || strings.Contains(p, "vertex") || strings.Contains(m, "gemini"):
		return parser.ProtocolGemini
	default:
		return parser.ProtocolOpenAIChat
	}
}

func okEnvelope(result any) ([]byte, error) {
	resBytes, err := json.Marshal(result)
	if err != nil {
		return errorEnvelope("marshal_error", err.Error()), nil
	}
	return json.Marshal(Envelope{OK: true, Result: resBytes})
}

func errorEnvelope(code, message string) []byte {
	raw, _ := json.Marshal(Envelope{
		OK:    false,
		Error: &EnvelopeError{Code: code, Message: message},
	})
	return raw
}
