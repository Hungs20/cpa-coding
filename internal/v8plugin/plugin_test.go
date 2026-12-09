package v8plugin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestV8PluginFullRPCLifecycleAndModelsDevSync(t *testing.T) {
	mockModelsDev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"openai": {
				"id": "openai",
				"models": {
					"gpt-6.1-sol": {
						"id": "gpt-6.1-sol",
						"name": "GPT 6.1 Sol",
						"cost": {"input": 2.0, "output": 8.0, "cache_read": 0.5}
					}
				}
			}
		}`))
	}))
	defer mockModelsDev.Close()

	inst := &Instance{
		cfg:   DefaultConfig(),
		cache: NewPayloadCache(2048),
	}
	inst.SetEmbeddedHTML([]byte("<html><title>CPACoding</title></html>"))

	dbPath := filepath.Join(t.TempDir(), "plugin_test.db")
	cfgYAML := "db_path: " + dbPath + "\npricing_url: " + mockModelsDev.URL + "\n"
	regPayload, _ := json.Marshal(registerRequest{
		ConfigYAML:    []byte(cfgYAML),
		SchemaVersion: 12,
	})

	regRaw, err := inst.HandleCall("plugin.register", regPayload)
	if err != nil {
		t.Fatalf("plugin.register err: %v", err)
	}
	defer func() {
		_, _ = inst.HandleCall("plugin.shutdown", nil)
	}()

	var regEnv Envelope
	if err := json.Unmarshal(regRaw, &regEnv); err != nil || !regEnv.OK {
		t.Fatalf("plugin.register failed: %s", string(regRaw))
	}

	// Wait briefly for initial async models.dev sync
	time.Sleep(100 * time.Millisecond)

	// 1. Intercept request.intercept_before with TraceID and a lifecycle RequestID
	traceID := "abcd1234"
	interceptReqID := "lifecycle-req-1"
	reqBefore, _ := json.Marshal(RequestInterceptRequest{
		RequestID:      interceptReqID,
		TraceID:        traceID,
		SourceFormat:   "openai",
		Model:          "gpt-6.1-sol",
		RequestedModel: "gpt-6.1-sol",
		Stream:         true,
		Headers:        http.Header{"Authorization": []string{"Bearer sk-secret-12345678"}},
		Body:           []byte(`{"model":"gpt-6.1-sol","messages":[{"role":"user","content":"ping"}]}`),
	})
	if _, err := inst.HandleCall("request.intercept_before", reqBefore); err != nil {
		t.Fatalf("request.intercept_before: %v", err)
	}

	// 2. Intercept streaming header + first chunk (with Metadata["trace_id"])
	hdrChunk, _ := json.Marshal(StreamChunkInterceptRequest{
		RequestID:       interceptReqID,
		SourceFormat:    "openai",
		ChunkIndex:      -1,
		ResponseHeaders: http.Header{"Content-Type": []string{"text/event-stream"}},
		Metadata:        map[string]any{"trace_id": traceID},
	})
	_, _ = inst.HandleCall("response.intercept_stream_chunk", hdrChunk)

	bodyChunk1, _ := json.Marshal(StreamChunkInterceptRequest{
		RequestID:    interceptReqID,
		SourceFormat: "openai",
		ChunkIndex:   0,
		Body:         []byte("data: {\"model\":\"gpt-6.1-sol\",\"choices\":[{\"delta\":{\"content\":\"Po\"}}]}\n\n"),
		Metadata:     map[string]any{"trace_id": traceID},
	})
	_, _ = inst.HandleCall("response.intercept_stream_chunk", bodyChunk1)

	// 3. Deliver usage.handle with a DIFFERENT RequestID (as CLIProxyAPI UsageReporter does), correlated via TraceID
	usagePayload, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-reporter-uuid-999",
		TraceID:     traceID,
		Provider:    "codex",
		Model:       "gpt-6.1-sol",
		APIKey:      "sk-secret-12345678",
		AuthID:      "codex-auth-1.json",
		Stream:      true,
		RequestedAt: time.Now().UTC(),
		Latency:     900 * time.Millisecond,
		TTFT:        250 * time.Millisecond,
		Detail: UsageDetail{
			InputTokens:  1000,
			CachedTokens: 400, // subset of InputTokens for codex/openai -> uncached = 600
			OutputTokens: 100,
			TotalTokens:  1100,
		},
	})
	if _, err := inst.HandleCall("usage.handle", usagePayload); err != nil {
		t.Fatalf("usage.handle: %v", err)
	}

	// 4. Trailing stream chunk + request.complete arrive AFTER usage.handle
	bodyChunk2, _ := json.Marshal(StreamChunkInterceptRequest{
		RequestID:    interceptReqID,
		SourceFormat: "openai",
		ChunkIndex:   1,
		Body:         []byte("data: {\"model\":\"gpt-6.1-sol\",\"choices\":[{\"delta\":{\"content\":\"ng\"}}]}\n\n"),
		Metadata:     map[string]any{"trace_id": traceID},
	})
	_, _ = inst.HandleCall("response.intercept_stream_chunk", bodyChunk2)

	compPayload, _ := json.Marshal(RequestCompletion{
		RequestID:  interceptReqID,
		TraceID:    traceID,
		StatusCode: 200,
	})
	if _, err := inst.HandleCall("request.complete", compPayload); err != nil {
		t.Fatalf("request.complete: %v", err)
	}

	// 4. Query management.handle -> /requests & /request?id=1
	mgmtListReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   APIBasePath + "/requests",
		Query:  url.Values{"limit": {"10"}},
	})
	mgmtListRaw, _ := inst.HandleCall("management.handle", mgmtListReq)
	var listEnv Envelope
	_ = json.Unmarshal(mgmtListRaw, &listEnv)
	var listResp ManagementResponse
	_ = json.Unmarshal(listEnv.Result, &listResp)

	var listBody struct {
		Total int `json:"total"`
		Items []struct {
			ID              int64   `json:"id"`
			Provider        string  `json:"provider"`
			AuthID          string  `json:"auth_id"`
			InputTokens     int64   `json:"input_tokens"`
			CacheReadTokens int64   `json:"cache_read_tokens"`
			OutputTokens    int64   `json:"output_tokens"`
			CostUSD         float64 `json:"cost_usd"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listResp.Body, &listBody); err != nil || listBody.Total != 1 {
		t.Fatalf("unexpected requests list: %s", string(listResp.Body))
	}
	item := listBody.Items[0]
	if item.Provider != "codex" || item.AuthID != "codex-auth-1.json" {
		t.Fatalf("unexpected provider/auth: %+v", item)
	}
	if item.InputTokens != 600 || item.CacheReadTokens != 400 || item.OutputTokens != 100 {
		t.Fatalf("unexpected normalized tokens: %+v", item)
	}
	if item.CostUSD <= 0 {
		t.Fatalf("expected positive cost from models.dev sync, got %v", item.CostUSD)
	}

	// Verify /request?id=1 has captured body & response text
	mgmtDetReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   APIBasePath + "/request",
		Query:  url.Values{"id": {"1"}},
	})
	mgmtDetRaw, _ := inst.HandleCall("management.handle", mgmtDetReq)
	var detEnv Envelope
	_ = json.Unmarshal(mgmtDetRaw, &detEnv)
	var detResp ManagementResponse
	_ = json.Unmarshal(detEnv.Result, &detResp)
	if !strings.Contains(string(detResp.Body), "Pong") || !strings.Contains(string(detResp.Body), "ping") {
		t.Fatalf("expected captured request/response text in detail: %s", string(detResp.Body))
	}

	// Verify resource HTML route returns embedded HTML
	htmlReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   "/v0/resource/plugins/cpa-coding/dashboard",
	})
	htmlRaw, _ := inst.HandleCall("management.handle", htmlReq)
	var htmlEnv Envelope
	_ = json.Unmarshal(htmlRaw, &htmlEnv)
	var htmlResp ManagementResponse
	_ = json.Unmarshal(htmlEnv.Result, &htmlResp)
	if !strings.Contains(string(htmlResp.Body), "CPACoding") {
		t.Fatalf("expected embedded HTML, got %s", string(htmlResp.Body))
	}
}

func TestFailedReconfigurationKeepsOpenStore(t *testing.T) {
	inst := &Instance{}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "current.db")
	deleteURL := cfg.PricingURL
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()
	original := inst.store
	broken := cfg
	broken.PricingURL = deleteURL
	broken.DBPath = filepath.Join(cfg.DBPath, "child.db")
	if err := inst.apply(broken); err == nil {
		t.Fatal("expected opening a database within a regular file to fail")
	}
	if inst.store != original || inst.cfg.DBPath != cfg.DBPath {
		t.Fatal("failed reconfiguration discarded existing store or config")
	}
	req, _ := json.Marshal(ManagementRequest{Method: http.MethodGet, Path: APIBasePath + "/health"})
	raw, err := inst.HandleCall("management.handle", req)
	if err != nil {
		t.Fatal(err)
	}
	var env Envelope
	var response ManagementResponse
	if json.Unmarshal(raw, &env) != nil || json.Unmarshal(env.Result, &response) != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("old database is no longer usable: %s", raw)
	}
}
