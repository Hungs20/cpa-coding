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

func TestNonStreamingResponseCorrelationAndLateFlush(t *testing.T) {
	inst := &Instance{
		cfg:   DefaultConfig(),
		cache: NewPayloadCache(2048),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "nonstream.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	fetchDetail := func(id string) map[string]any {
		req, _ := json.Marshal(ManagementRequest{
			Method: http.MethodGet,
			Path:   APIBasePath + "/request",
			Query:  url.Values{"id": {id}},
		})
		raw, err := inst.HandleCall("management.handle", req)
		if err != nil {
			t.Fatalf("management.handle err: %v", err)
		}
		var env Envelope
		var resp ManagementResponse
		if json.Unmarshal(raw, &env) != nil || json.Unmarshal(env.Result, &resp) != nil {
			t.Fatalf("unmarshal detail envelope failed: %s", string(raw))
		}
		var body map[string]any
		if err := json.Unmarshal(resp.Body, &body); err != nil {
			t.Fatalf("unmarshal detail body failed: %v (%s)", err, string(resp.Body))
		}
		return body
	}

	// Case 1: response.intercept_after arrives BEFORE usage.handle with ONLY RequestID (no TraceID/Metadata)
	trace1 := "trace-nonstream-1"
	reqID1 := "req-nonstream-1"
	reqBefore1, _ := json.Marshal(RequestInterceptRequest{
		RequestID:      reqID1,
		TraceID:        trace1,
		SourceFormat:   "openai",
		Model:          "gpt-6-luna",
		RequestedModel: "gpt-6-luna",
		Stream:         false,
		Body:           []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"hello 1"}]}`),
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore1)

	respAfter1, _ := json.Marshal(ResponseInterceptRequest{
		Kind:         "execution",
		RequestID:    reqID1,
		SourceFormat: "openai",
		StatusCode:   200,
		Body:         []byte(`{"id":"resp_1","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"world 1"}}]}`),
	})
	_, _ = inst.HandleCall("response.intercept_after", respAfter1)

	usage1, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-uuid-1",
		TraceID:     trace1,
		Provider:    "codex",
		Model:       "gpt-6-luna",
		Stream:      false,
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 10, OutputTokens: 5, TotalTokens: 15},
	})
	_, _ = inst.HandleCall("usage.handle", usage1)

	comp1, _ := json.Marshal(RequestCompletion{RequestID: reqID1, TraceID: trace1, StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp1)

	d1 := fetchDetail("1")
	if !strings.Contains(d1["request_body"].(string), "hello 1") {
		t.Fatalf("case 1 missing request_body: %v", d1["request_body"])
	}
	if !strings.Contains(d1["response_body"].(string), "world 1") {
		t.Fatalf("case 1 missing response_body: %v", d1["response_body"])
	}
	if d1["response_text"] != "world 1" {
		t.Fatalf("case 1 unexpected response_text: %v", d1["response_text"])
	}

	// Case 2: response.intercept_after arrives AFTER usage.handle with ONLY RequestID
	trace2 := "trace-nonstream-2"
	reqID2 := "req-nonstream-2"
	reqBefore2, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqID2,
		TraceID:      trace2,
		SourceFormat: "openai",
		Model:        "gpt-6-luna",
		Stream:       false,
		Body:         []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"hello 2"}]}`),
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore2)

	usage2, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-uuid-2",
		TraceID:     trace2,
		Provider:    "codex",
		Model:       "gpt-6-luna",
		Stream:      false,
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 12, OutputTokens: 6, TotalTokens: 18},
	})
	_, _ = inst.HandleCall("usage.handle", usage2)

	respAfter2, _ := json.Marshal(ResponseInterceptRequest{
		Kind:         "execution",
		RequestID:    reqID2,
		SourceFormat: "openai",
		StatusCode:   200,
		Body:         []byte(`{"id":"resp_2","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"late flush ok"}}]}`),
	})
	_, _ = inst.HandleCall("response.intercept_after", respAfter2)

	comp2, _ := json.Marshal(RequestCompletion{RequestID: reqID2, TraceID: trace2, StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp2)

	d2 := fetchDetail("2")
	if !strings.Contains(d2["response_body"].(string), "late flush ok") {
		t.Fatalf("case 2 missing late-flushed response_body: %v", d2["response_body"])
	}
	if d2["response_text"] != "late flush ok" {
		t.Fatalf("case 2 unexpected response_text: %v", d2["response_text"])
	}

	// Case 3: non-"execution" Kind still captures response_body when none was captured yet
	trace3 := "trace-nonstream-3"
	reqID3 := "req-nonstream-3"
	reqBefore3, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqID3,
		TraceID:      trace3,
		SourceFormat: "openai",
		Model:        "gpt-6-luna",
		Stream:       false,
		Body:         []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"hello 3"}]}`),
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore3)

	respAfter3, _ := json.Marshal(ResponseInterceptRequest{
		Kind:         "client",
		RequestID:    reqID3,
		SourceFormat: "openai",
		StatusCode:   200,
		Body:         []byte(`{"id":"resp_3","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"client kind ok"}}]}`),
	})
	_, _ = inst.HandleCall("response.intercept_after", respAfter3)

	usage3, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-uuid-3",
		TraceID:     trace3,
		Provider:    "codex",
		Model:       "gpt-6-luna",
		Stream:      false,
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 10, OutputTokens: 4, TotalTokens: 14},
	})
	_, _ = inst.HandleCall("usage.handle", usage3)

	d3 := fetchDetail("3")
	if !strings.Contains(d3["response_body"].(string), "client kind ok") {
		t.Fatalf("case 3 missing response_body for non-execution kind: %v", d3["response_body"])
	}
	if d3["response_text"] != "client kind ok" {
		t.Fatalf("case 3 unexpected response_text: %v", d3["response_text"])
	}
}
