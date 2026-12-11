package v8plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cpadashboard/internal/store"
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

func TestSnakeCaseAndComboExecutorCapture(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(2048),
		flow:        NewFlowTracker(),
		comboHealth: NewComboHealthTracker(),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "combo_capture.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	if err := inst.store.CreateComboRoute(context.Background(), store.ComboRoute{
		Name:     "cheepest",
		Strategy: "priority",
		Enabled:  true,
		Targets: []store.ComboTarget{
			{Model: "gpt-6-luna", Provider: "codex"},
		},
	}); err != nil {
		t.Fatalf("CreateComboRoute: %v", err)
	}

	streamChunks := [][]byte{
		[]byte("data: {\"id\":\"s1\",\"model\":\"gpt-6-luna\",\"choices\":[{\"delta\":{\"content\":\"Stream \"}}]}\n\n"),
		[]byte("data: {\"id\":\"s2\",\"model\":\"gpt-6-luna\",\"choices\":[{\"delta\":{\"content\":\"Combo OK\"}}]}\n\n"),
		[]byte("data: [DONE]\n\n"),
	}
	streamIdx := 0
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		switch method {
		case "host.model.execute":
			return json.Marshal(HostModelExecutionResponse{
				StatusCode: http.StatusOK,
				Headers:    http.Header{"Content-Type": []string{"application/json"}},
				Body:       []byte(`{"id":"resp_combo","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"Combo NonStream OK"}}]}`),
			})
		case "host.model.execute_stream":
			streamIdx = 0
			return json.Marshal(HostModelStreamResponse{
				StatusCode: http.StatusOK,
				Headers:    http.Header{"Content-Type": []string{"text/event-stream"}},
				StreamID:   "up-stream-1",
			})
		case "host.model.stream_read":
			if streamIdx < len(streamChunks) {
				ch := streamChunks[streamIdx]
				streamIdx++
				return json.Marshal(HostModelStreamReadResponse{Payload: ch})
			}
			return json.Marshal(HostModelStreamReadResponse{Done: true})
		case "host.stream.emit", "host.stream.close", "host.model.stream_close":
			return []byte(`{"ok":true}`), nil
		default:
			return []byte(`{}`), nil
		}
	})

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

	// Case 1: Snake_case response.intercept_after JSON
	traceSnake := "trace-snake-1"
	reqSnake := "req-snake-1"
	reqBefore1, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqSnake,
		TraceID:      traceSnake,
		SourceFormat: "openai",
		Model:        "gpt-6-luna",
		Body:         []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"snake"}]}`),
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore1)

	snakeBodyB64 := base64.StdEncoding.EncodeToString([]byte(`{"id":"resp_snake","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"snake ok"}}]}`))
	snakeRespJSON := []byte(`{"kind":"execution","request_id":"` + reqSnake + `","source_format":"openai","status_code":200,"response_headers":{"X-Snake":["1"]},"body":"` + snakeBodyB64 + `"}`)
	_, _ = inst.HandleCall("response.intercept_after", snakeRespJSON)

	usage1, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-snake-1",
		TraceID:     traceSnake,
		Provider:    "codex",
		Model:       "gpt-6-luna",
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 10, OutputTokens: 3, TotalTokens: 13},
	})
	_, _ = inst.HandleCall("usage.handle", usage1)
	comp1, _ := json.Marshal(RequestCompletion{RequestID: reqSnake, TraceID: traceSnake, StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp1)

	d1 := fetchDetail("1")
	if !strings.Contains(d1["response_body"].(string), "snake ok") || d1["response_text"] != "snake ok" {
		t.Fatalf("case 1 snake_case capture failed: body=%v text=%v", d1["response_body"], d1["response_text"])
	}

	// Case 2: Non-streaming combo executor.execute with NO response.intercept_after and NO trace/request id in ExecutorRequest
	comboReqBody := []byte(`{"model":"cheepest","messages":[{"role":"user","content":"solve math"}]}`)
	traceCombo := "trace-combo-nonstream"
	reqCombo := "req-combo-nonstream"
	reqBefore2, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqCombo,
		TraceID:      traceCombo,
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         comboReqBody,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore2)

	execPayload, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		Format:          "openai",
		SourceFormat:    "openai",
		Stream:          false,
		OriginalRequest: comboReqBody,
	})
	execRaw, err := inst.HandleCall("executor.execute", execPayload)
	if err != nil {
		t.Fatalf("executor.execute err: %v", err)
	}
	var execEnv Envelope
	if json.Unmarshal(execRaw, &execEnv) != nil || !execEnv.OK {
		t.Fatalf("executor.execute failed: %s", string(execRaw))
	}

	usage2, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-combo-2",
		TraceID:     traceCombo,
		Provider:    "cpa-coding",
		Model:       "cheepest",
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 20, OutputTokens: 5, TotalTokens: 25},
	})
	_, _ = inst.HandleCall("usage.handle", usage2)
	comp2, _ := json.Marshal(RequestCompletion{RequestID: reqCombo, TraceID: traceCombo, StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp2)

	d2 := fetchDetail("2")
	if !strings.Contains(d2["request_body"].(string), "solve math") {
		t.Fatalf("case 2 missing request_body: %v", d2["request_body"])
	}
	if !strings.Contains(d2["response_body"].(string), "Combo NonStream OK") || d2["response_text"] != "Combo NonStream OK" {
		t.Fatalf("case 2 combo non-stream capture failed: body=%v text=%v", d2["response_body"], d2["response_text"])
	}

	// Case 3: Streaming combo executor.execute_stream with NO response.intercept_stream_chunk
	comboStreamBody := []byte(`{"model":"cheepest","stream":true,"messages":[{"role":"user","content":"stream math"}]}`)
	traceComboStream := "trace-combo-stream"
	reqComboStream := "req-combo-stream"
	reqBefore3, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqComboStream,
		TraceID:      traceComboStream,
		SourceFormat: "openai",
		Model:        "cheepest",
		Stream:       true,
		Body:         comboStreamBody,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore3)

	execStreamPayload, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		Format:          "openai",
		SourceFormat:    "openai",
		Stream:          true,
		StreamID:        "down-stream-1",
		OriginalRequest: comboStreamBody,
	})
	execStreamRaw, err := inst.HandleCall("executor.execute_stream", execStreamPayload)
	if err != nil {
		t.Fatalf("executor.execute_stream err: %v", err)
	}
	var execStreamEnv Envelope
	if json.Unmarshal(execStreamRaw, &execStreamEnv) != nil || !execStreamEnv.OK {
		t.Fatalf("executor.execute_stream failed: %s", string(execStreamRaw))
	}

	// Deliver usage.handle, then wait briefly for background stream pump + flush, then request.complete
	usage3, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-combo-3",
		TraceID:     traceComboStream,
		Provider:    "cpa-coding",
		Model:       "cheepest",
		Stream:      true,
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 20, OutputTokens: 5, TotalTokens: 25},
	})
	_, _ = inst.HandleCall("usage.handle", usage3)
	time.Sleep(80 * time.Millisecond)

	comp3, _ := json.Marshal(RequestCompletion{RequestID: reqComboStream, TraceID: traceComboStream, StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp3)

	d3 := fetchDetail("3")
	if !strings.Contains(d3["response_body"].(string), "Combo OK") {
		t.Fatalf("case 3 combo stream response_body missing: %v", d3["response_body"])
	}
	if d3["response_text"] != "Stream Combo OK" {
		t.Fatalf("case 3 combo stream response_text unexpected: %v", d3["response_text"])
	}
}

func TestCombo499NoCooldownAndFailedErrorCapture(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(2048),
		flow:        NewFlowTracker(),
		comboHealth: NewComboHealthTracker(),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "combo_err.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	if err := inst.store.CreateComboRoute(context.Background(), store.ComboRoute{
		Name:            "cheepest",
		Strategy:        "priority",
		CooldownSeconds: 60,
		MaxAttempts:     2,
		Enabled:         true,
		Targets: []store.ComboTarget{
			{Model: "primary-model", Provider: "codex"},
			{Model: "backup-model", Provider: "openai"},
		},
	}); err != nil {
		t.Fatalf("CreateComboRoute: %v", err)
	}

	var attempts []string
	var mode string
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method != "host.model.execute" {
			return []byte(`{}`), nil
		}
		var req HostModelExecutionRequest
		_ = json.Unmarshal(payload, &req)
		attempts = append(attempts, req.Model)
		if mode == "499" {
			return nil, errors.New("Post \"https://upstream\": context canceled")
		}
		return json.Marshal(HostModelExecutionResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       []byte(`{"error":{"message":"upstream boom"}}`),
		})
	})

	// 1. Client cancellation (499) stops immediately without retrying backup-model or setting cooldown
	mode = "499"
	attempts = nil
	exec499, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		Format:          "openai",
		SourceFormat:    "openai",
		OriginalRequest: []byte(`{"model":"cheepest","messages":[{"role":"user","content":"cancel me"}]}`),
	})
	raw499, err := inst.HandleCall("executor.execute", exec499)
	if err != nil {
		t.Fatalf("executor.execute err: %v", err)
	}
	var env499 Envelope
	if json.Unmarshal(raw499, &env499) != nil || env499.OK || env499.Error == nil {
		t.Fatalf("expected error envelope for 499, got %s", string(raw499))
	}
	if env499.Error.HTTPStatus != 499 {
		t.Fatalf("expected HTTPStatus 499, got %d", env499.Error.HTTPStatus)
	}
	if len(attempts) != 1 || attempts[0] != "primary-model" {
		t.Fatalf("expected 499 not to retry backup target, got attempts=%v", attempts)
	}
	if rem := inst.comboHealth.CooldownRemaining("cheepest", targetHealthKey(store.ComboTarget{Model: "primary-model", Provider: "codex"})); rem > 0 {
		t.Fatalf("expected no cooldown on 499, got %v", rem)
	}

	// 2. Upstream 500 across all targets captures error body into request_logs
	mode = "500"
	attempts = nil
	errReqBody := []byte(`{"model":"cheepest","messages":[{"role":"user","content":"fail me"}]}`)
	reqBefore, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    "req-err-1",
		TraceID:      "trace-err-1",
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         errReqBody,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore)

	exec500, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		Format:          "openai",
		SourceFormat:    "openai",
		OriginalRequest: append([]byte("  "), errReqBody...), // also exercises whitespace-tolerant body fallback
	})
	_, _ = inst.HandleCall("executor.execute", exec500)
	if len(attempts) != 2 {
		t.Fatalf("expected 2 attempts on 500, got %v", attempts)
	}

	usageErr, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-err-1",
		TraceID:     "trace-err-1",
		Provider:    "cpa-coding",
		Model:       "cheepest",
		Failed:      true,
		Failure:     UsageFailure{StatusCode: 500, Body: `{"error":{"message":"upstream boom"}}`},
		RequestedAt: time.Now().UTC(),
	})
	_, _ = inst.HandleCall("usage.handle", usageErr)
	compErr, _ := json.Marshal(RequestCompletion{RequestID: "req-err-1", TraceID: "trace-err-1", StatusCode: 500})
	_, _ = inst.HandleCall("request.complete", compErr)

	detReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   APIBasePath + "/request",
		Query:  url.Values{"id": {"1"}},
	})
	detRaw, _ := inst.HandleCall("management.handle", detReq)
	var detEnv Envelope
	var detResp ManagementResponse
	_ = json.Unmarshal(detRaw, &detEnv)
	_ = json.Unmarshal(detEnv.Result, &detResp)
	var detail map[string]any
	_ = json.Unmarshal(detResp.Body, &detail)
	if !strings.Contains(detail["response_body"].(string), "upstream boom") {
		t.Fatalf("expected failed combo response_body to contain error JSON, got %v", detail["response_body"])
	}
}

func TestComboExecutorCompletesAfterRequestComplete(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(2048),
		flow:        NewFlowTracker(),
		comboHealth: NewComboHealthTracker(),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "race.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	if err := inst.store.CreateComboRoute(context.Background(), store.ComboRoute{
		Name:     "cheepest",
		Strategy: "priority",
		Enabled:  true,
		Targets: []store.ComboTarget{
			{Model: "gpt-6-luna", Provider: "codex"},
		},
	}); err != nil {
		t.Fatalf("CreateComboRoute: %v", err)
	}

	reqBody := []byte(`{"model":"cheepest","messages":[{"role":"user","content":"race check"}]}`)
	traceID := "trace-race-13"
	reqID := "req-race-13"

	// 1. request.intercept_before
	reqBefore, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqID,
		TraceID:      traceID,
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         reqBody,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore)

	// 2. Simulate host emitting usage.handle and request.complete BEFORE executor.execute returns
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method != "host.model.execute" {
			return []byte(`{}`), nil
		}
		usageRec, _ := json.Marshal(UsageRecord{
			RequestID:   "usage-race-13",
			TraceID:     traceID,
			Provider:    "codex",
			Model:       "gpt-6-luna",
			RequestedAt: time.Now().UTC(),
			Detail:      UsageDetail{InputTokens: 15, OutputTokens: 5, TotalTokens: 20},
		})
		_, _ = inst.HandleCall("usage.handle", usageRec)

		comp, _ := json.Marshal(RequestCompletion{RequestID: reqID, TraceID: traceID, StatusCode: 200})
		_, _ = inst.HandleCall("request.complete", comp)

		return json.Marshal(HostModelExecutionResponse{
			StatusCode: http.StatusOK,
			Headers:    http.Header{"Content-Type": []string{"application/json"}},
			Body:       []byte(`{"id":"resp_race","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"Race OK"}}]}`),
		})
	})

	execPayload, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		Format:          "openai",
		SourceFormat:    "openai",
		OriginalRequest: reqBody,
	})
	raw, err := inst.HandleCall("executor.execute", execPayload)
	if err != nil {
		t.Fatalf("executor.execute err: %v", err)
	}
	var execEnv Envelope
	if json.Unmarshal(raw, &execEnv) != nil || !execEnv.OK {
		t.Fatalf("executor.execute failed: %s", string(raw))
	}

	detReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   APIBasePath + "/request",
		Query:  url.Values{"id": {"1"}},
	})
	detRaw, _ := inst.HandleCall("management.handle", detReq)
	var detEnv Envelope
	var detResp ManagementResponse
	_ = json.Unmarshal(detRaw, &detEnv)
	_ = json.Unmarshal(detEnv.Result, &detResp)
	var detail map[string]any
	_ = json.Unmarshal(detResp.Body, &detail)
	if !strings.Contains(detail["response_body"].(string), "Race OK") {
		t.Fatalf("expected late combo response_body after request.complete, got %v", detail["response_body"])
	}
	if detail["response_text"] != "Race OK" {
		t.Fatalf("expected late combo response_text after request.complete, got %v", detail["response_text"])
	}
	// Verify cache entry was cleaned up after flushing
	inst.cache.mu.Lock()
	remaining := len(inst.cache.entries)
	inst.cache.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected cache entries to be cleaned up after flush, got %d", remaining)
	}
}

func TestRecordResponseFallbackMismatchedIDAndSinglePending(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(2048),
		flow:        NewFlowTracker(),
		comboHealth: NewComboHealthTracker(),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "fallback_lookup.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	fetchDetail := func(id string) map[string]any {
		detReq, _ := json.Marshal(ManagementRequest{
			Method: http.MethodGet,
			Path:   APIBasePath + "/request",
			Query:  url.Values{"id": {id}},
		})
		detRaw, _ := inst.HandleCall("management.handle", detReq)
		var detEnv Envelope
		var detResp ManagementResponse
		_ = json.Unmarshal(detRaw, &detEnv)
		_ = json.Unmarshal(detEnv.Result, &detResp)
		var detail map[string]any
		_ = json.Unmarshal(detResp.Body, &detail)
		return detail
	}

	// 1. Mismatched non-empty RequestID still matches via OriginalRequest body fallback
	reqBody1 := []byte(`{"model":"cheepest","messages":[{"role":"user","content":"mismatch id"}]}`)
	reqBefore1, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    "req-orig-1",
		TraceID:      "trace-orig-1",
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         reqBody1,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore1)

	respAfter1, _ := json.Marshal(ResponseInterceptRequest{
		Kind:            "execution",
		RequestID:       "different-exec-req-id",
		SourceFormat:    "openai",
		OriginalRequest: reqBody1,
		StatusCode:      200,
		Body:            []byte(`{"id":"resp_m1","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"Mismatch ID OK"}}]}`),
	})
	_, _ = inst.HandleCall("response.intercept_after", respAfter1)

	usage1, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-m1",
		TraceID:     "trace-orig-1",
		Provider:    "codex",
		Model:       "gpt-6-luna",
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 10, OutputTokens: 3, TotalTokens: 13},
	})
	_, _ = inst.HandleCall("usage.handle", usage1)
	comp1, _ := json.Marshal(RequestCompletion{RequestID: "req-orig-1", TraceID: "trace-orig-1", StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp1)

	d1 := fetchDetail("1")
	if !strings.Contains(d1["response_body"].(string), "Mismatch ID OK") || d1["response_text"] != "Mismatch ID OK" {
		t.Fatalf("expected mismatched RequestID body fallback to match, got body=%v text=%v", d1["response_body"], d1["response_text"])
	}

	// 2. Mutated OriginalRequest (no exact byte match, no matching keys) matches single pending entry
	reqBefore2, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    "req-orig-2",
		TraceID:      "trace-orig-2",
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         []byte(`{"model":"cheepest","messages":[{"role":"user","content":"tìm x"}]}`),
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore2)

	respAfter2, _ := json.Marshal(ResponseInterceptRequest{
		Kind:            "execution",
		SourceFormat:    "openai",
		Model:           "cheepest",
		OriginalRequest: []byte(`{"model":"cheepest","messages":[{"role":"user","content":"t\u00ecm x"}]}`), // mutated JSON escaping
		StatusCode:      200,
		Body:            []byte(`{"id":"resp_m2","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"Single Pending OK"}}]}`),
	})
	_, _ = inst.HandleCall("response.intercept_after", respAfter2)

	usage2, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-m2",
		TraceID:     "trace-orig-2",
		Provider:    "codex",
		Model:       "gpt-6-luna",
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 10, OutputTokens: 3, TotalTokens: 13},
	})
	_, _ = inst.HandleCall("usage.handle", usage2)
	comp2, _ := json.Marshal(RequestCompletion{RequestID: "req-orig-2", TraceID: "trace-orig-2", StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp2)

	d2 := fetchDetail("2")
	if !strings.Contains(d2["response_body"].(string), "Single Pending OK") || d2["response_text"] != "Single Pending OK" {
		t.Fatalf("expected single pending fallback to match, got body=%v text=%v", d2["response_body"], d2["response_text"])
	}
}

func TestSplitEntriesMergeOnExecutorAndUsage(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(2048),
		flow:        NewFlowTracker(),
		comboHealth: NewComboHealthTracker(),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "split_merge.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	if err := inst.store.CreateComboRoute(context.Background(), store.ComboRoute{
		Name:     "cheepest",
		Strategy: "priority",
		Enabled:  true,
		Targets:  []store.ComboTarget{{Model: "gpt-6-luna", Provider: "codex"}},
	}); err != nil {
		t.Fatalf("CreateComboRoute: %v", err)
	}

	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method != "host.model.execute" {
			return []byte(`{}`), nil
		}
		return json.Marshal(HostModelExecutionResponse{
			StatusCode: http.StatusOK,
			Headers:    http.Header{"Content-Type": []string{"application/json"}},
			Body:       []byte(`{"id":"resp_split","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"Merged Split OK"}}]}`),
		})
	})

	reqBody := []byte(`{"model":"cheepest","messages":[{"role":"user","content":"split test"}]}`)
	// 1. intercept_before has only TraceID
	reqBefore, _ := json.Marshal(RequestInterceptRequest{
		TraceID:      "trace-split-1",
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         reqBody,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore)

	// 2. intercept_after creates a separate entry with only RequestID (translated body / empty body)
	reqAfter, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    "req-inner-split-1",
		SourceFormat: "openai",
		Model:        "cheepest",
	})
	_, _ = inst.HandleCall("request.intercept_after", reqAfter)

	// 3. executor.execute runs with Metadata["request_id"] = "req-inner-split-1" and empty trace_id
	execPayload, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		Format:          "openai",
		SourceFormat:    "openai",
		OriginalRequest: reqBody,
		Metadata:        map[string]any{"request_id": "req-inner-split-1", "trace_id": ""},
	})
	raw, err := inst.HandleCall("executor.execute", execPayload)
	if err != nil {
		t.Fatalf("executor.execute err: %v", err)
	}
	var execEnv Envelope
	if json.Unmarshal(raw, &execEnv) != nil || !execEnv.OK {
		t.Fatalf("executor.execute failed: %s", string(raw))
	}

	// 4. usage.handle arrives with TraceID="trace-split-1" and its own RequestID
	usageRec, _ := json.Marshal(UsageRecord{
		RequestID:   "usage-split-1",
		TraceID:     "trace-split-1",
		Provider:    "codex",
		Model:       "gpt-6-luna",
		RequestedAt: time.Now().UTC(),
		Detail:      UsageDetail{InputTokens: 10, OutputTokens: 4, TotalTokens: 14},
	})
	_, _ = inst.HandleCall("usage.handle", usageRec)

	comp, _ := json.Marshal(RequestCompletion{TraceID: "trace-split-1", RequestID: "req-inner-split-1", StatusCode: 200})
	_, _ = inst.HandleCall("request.complete", comp)

	detReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   APIBasePath + "/request",
		Query:  url.Values{"id": {"1"}},
	})
	detRaw, _ := inst.HandleCall("management.handle", detReq)
	var detEnv Envelope
	var detResp ManagementResponse
	_ = json.Unmarshal(detRaw, &detEnv)
	_ = json.Unmarshal(detEnv.Result, &detResp)
	var detail map[string]any
	_ = json.Unmarshal(detResp.Body, &detail)
	if !strings.Contains(detail["response_body"].(string), "Merged Split OK") || detail["response_text"] != "Merged Split OK" {
		t.Fatalf("expected merged split response, got body=%v text=%v", detail["response_body"], detail["response_text"])
	}
}

func TestAttachLogIDFlushesResponseWrittenDuringInsert(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(2048),
		flow:        NewFlowTracker(),
		comboHealth: NewComboHealthTracker(),
	}
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "attach_flush.db")
	cfg.PricingURL = "http://127.0.0.1:1/unreachable"
	if err := inst.apply(cfg); err != nil {
		t.Fatal(err)
	}
	defer inst.handleShutdown()

	traceID := "trace-insert-race"
	reqID := "req-insert-race"
	reqBody := []byte(`{"model":"cheepest","messages":[{"role":"user","content":"attach race"}]}`)

	// 1. request.intercept_before
	reqBefore, _ := json.Marshal(RequestInterceptRequest{
		RequestID:    reqID,
		TraceID:      traceID,
		SourceFormat: "openai",
		Model:        "cheepest",
		Body:         reqBody,
	})
	_, _ = inst.HandleCall("request.intercept_before", reqBefore)

	// 2. SnapshotForUsage runs while ResponseBuf is still empty, followed by InsertRequest
	corrKeys := correlationKeys(traceID, "usage-uuid-race", nil)
	snap, _ := inst.cache.SnapshotForUsage(corrKeys, "gpt-6-luna")
	if snap == nil || snap.ResponseBuf.Len() != 0 {
		t.Fatalf("expected initial snapshot with empty ResponseBuf")
	}
	insertedID, err := inst.store.InsertRequest(context.Background(), &store.RequestLog{
		CreatedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		Method:       http.MethodPost,
		Path:         "/v1/chat/completions",
		Protocol:     "openai-chat",
		Provider:     "codex",
		Model:        "gpt-6-luna",
		StatusCode:   http.StatusOK,
		RequestBody:  string(reqBody),
		ResponseBody: "",
	})
	if err != nil {
		t.Fatalf("InsertRequest: %v", err)
	}

	// 3. Before AttachLogIDAny runs, RecordResponse + Complete arrive (with LogID still 0)
	_, _, _ = inst.cache.RecordResponse(ResponseInterceptRequest{
		Kind:            "execution",
		RequestID:       reqID,
		TraceID:         traceID,
		SourceFormat:    "openai",
		Model:           "cheepest",
		OriginalRequest: reqBody,
		Body:            []byte(`{"id":"resp_attach","model":"gpt-6-luna","choices":[{"message":{"role":"assistant","content":"Attach Flush OK"}}]}`),
		StatusCode:      http.StatusOK,
	})
	_, _, _ = inst.cache.Complete(traceID, reqID, nil)

	// 4. AttachLogIDAny runs, returns the late payload for flushing, and deletes the completed cache entry
	lateCaptured, lateParsed := inst.cache.AttachLogIDAny(corrKeys, insertedID)
	if lateCaptured == nil || lateCaptured.ResponseBuf.Len() == 0 {
		t.Fatalf("expected AttachLogIDAny to return lateCaptured response")
	}
	flushCapturedPayloads(inst.store, inst.cfg, insertedID, lateCaptured, lateParsed)

	inst.cache.mu.Lock()
	remaining := len(inst.cache.entries)
	inst.cache.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected completed cache entry to be deleted, got %d keys", remaining)
	}

	row, err := inst.store.GetRequestByID(context.Background(), insertedID)
	if err != nil || row == nil {
		t.Fatalf("GetRequestByID: %v", err)
	}
	if !strings.Contains(row.ResponseBody, "Attach Flush OK") || row.ResponseText != "Attach Flush OK" {
		t.Fatalf("expected DB row to contain flushed response, got body=%q text=%q", row.ResponseBody, row.ResponseText)
	}
}
