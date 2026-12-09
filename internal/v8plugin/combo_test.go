package v8plugin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cpadashboard/internal/store"
)

func TestComboRouterFallbackExecuteAndStream(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(1024),
		comboHealth: NewComboHealthTracker(),
	}

	dbPath := filepath.Join(t.TempDir(), "combo_test.db")
	cfgYAML := `
db_path: ` + dbPath + `
pricing_url: http://127.0.0.1:1/unreachable
max_attempts: 3
retry_statuses: [429, 500, 502]
model_chains:
  cheepest:
    - model: primary-down
      provider: codex
    - model: fallback-ok
      provider: openai
  dormant:
    - model: disabled-target
      enabled: false
`
	regPayload, _ := json.Marshal(registerRequest{ConfigYAML: []byte(cfgYAML), SchemaVersion: 12})
	if raw, err := inst.HandleCall("plugin.register", regPayload); err != nil {
		t.Fatalf("plugin.register: %v", err)
	} else if !strings.Contains(string(raw), `"model_router":true`) {
		t.Fatalf("expected model_router capability in %s", string(raw))
	}
	defer func() {
		_, _ = inst.HandleCall("plugin.shutdown", nil)
	}()

	// 1. model.register lists cheepest
	regModelsRaw, err := inst.HandleCall("model.register", nil)
	if err != nil {
		t.Fatalf("model.register: %v", err)
	}
	var regEnv Envelope
	_ = json.Unmarshal(regModelsRaw, &regEnv)
	var modelsResp ModelRegistrationResponse
	_ = json.Unmarshal(regEnv.Result, &modelsResp)
	if len(modelsResp.Models) != 1 || modelsResp.Models[0].ID != "cheepest" {
		t.Fatalf("unexpected registered models: %+v", modelsResp.Models)
	}

	// 2. model.route matches cheepest, ignores normal models
	routeMatchReq, _ := json.Marshal(ModelRouteRequest{RequestedModel: "CHEEPEST"})
	routeRaw, _ := inst.HandleCall("model.route", routeMatchReq)
	var routeEnv Envelope
	_ = json.Unmarshal(routeRaw, &routeEnv)
	var routeResp ModelRouteResponse
	_ = json.Unmarshal(routeEnv.Result, &routeResp)
	if !routeResp.Handled || routeResp.TargetKind != "self" || routeResp.Target != "cpa-coding" {
		t.Fatalf("unexpected model.route response: %+v", routeResp)
	}

	routeMissReq, _ := json.Marshal(ModelRouteRequest{RequestedModel: "gpt-4o"})
	routeMissRaw, _ := inst.HandleCall("model.route", routeMissReq)
	var missEnv Envelope
	_ = json.Unmarshal(routeMissRaw, &missEnv)
	var missResp ModelRouteResponse
	_ = json.Unmarshal(missEnv.Result, &missResp)
	if missResp.Handled {
		t.Fatalf("expected Handled=false for non-combo model, got %+v", missResp)
	}

	// 3. executor.execute falls back from 429 -> 200
	var seenModels []string
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method == "host.model.execute" {
			var hr HostModelExecutionRequest
			_ = json.Unmarshal(payload, &hr)
			seenModels = append(seenModels, hr.Model)
			if hr.Model == "primary-down" {
				return json.Marshal(HostModelExecutionResponse{StatusCode: 429, Body: []byte(`{"error":"rate limit"}`)})
			}
			return json.Marshal(HostModelExecutionResponse{StatusCode: 200, Body: []byte(`{"ok":true}`)})
		}
		return nil, nil
	})

	execReq, _ := json.Marshal(ExecutorRequest{
		Model:           "cheepest",
		SourceFormat:    "openai",
		Format:          "openai",
		OriginalRequest: []byte(`{"model":"cheepest"}`),
	})
	execRaw, _ := inst.HandleCall("executor.execute", execReq)
	var execEnv Envelope
	_ = json.Unmarshal(execRaw, &execEnv)
	if !execEnv.OK {
		t.Fatalf("expected executor.execute OK after fallback, got %s", string(execRaw))
	}
	var execOut ExecutorResponse
	_ = json.Unmarshal(execEnv.Result, &execOut)
	if string(execOut.Payload) != `{"ok":true}` || len(seenModels) != 2 || seenModels[0] != "primary-down" || seenModels[1] != "fallback-ok" {
		t.Fatalf("unexpected fallback result payload=%s seen=%v", string(execOut.Payload), seenModels)
	}

	// 4. executor.execute_stream falls back when the first stream fails before emitting data.
	inst.comboHealth.Reset("cheepest")
	var mu sync.Mutex
	var emitted []string
	closedDone := make(chan struct{})
	readIdx := 0

	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		switch method {
		case "host.model.execute_stream":
			var hr HostModelExecutionRequest
			_ = json.Unmarshal(payload, &hr)
			if hr.Model == "primary-down" {
				return json.Marshal(HostModelStreamResponse{StatusCode: 200, StreamID: "failed-stream"})
			}
			return json.Marshal(HostModelStreamResponse{
				StatusCode: 200,
				Headers:    http.Header{"Content-Type": []string{"text/event-stream"}},
				StreamID:   "up-stream-1",
			})
		case "host.model.stream_read":
			var req HostModelStreamReadRequest
			_ = json.Unmarshal(payload, &req)
			if req.StreamID == "failed-stream" {
				return json.Marshal(HostModelStreamReadResponse{Done: true, Error: "first read failed"})
			}
			readIdx++
			if readIdx == 1 {
				return json.Marshal(HostModelStreamReadResponse{Payload: []byte("data: {\"ok\":1}\n\n"), Done: false})
			}
			return json.Marshal(HostModelStreamReadResponse{Done: true})
		case "host.stream.emit":
			var er HostStreamEmitRequest
			_ = json.Unmarshal(payload, &er)
			mu.Lock()
			emitted = append(emitted, string(er.Payload))
			mu.Unlock()
			return []byte(`{}`), nil
		case "host.stream.close":
			close(closedDone)
			return []byte(`{}`), nil
		default:
			return []byte(`{}`), nil
		}
	})

	streamReq, _ := json.Marshal(ExecutorRequest{
		Model:        "cheepest",
		SourceFormat: "openai",
		Stream:       true,
		StreamID:     "down-stream-1",
	})
	streamRaw, _ := inst.HandleCall("executor.execute_stream", streamReq)
	var streamEnv Envelope
	_ = json.Unmarshal(streamRaw, &streamEnv)
	if !streamEnv.OK {
		t.Fatalf("expected executor.execute_stream OK, got %s", string(streamRaw))
	}
	select {
	case <-closedDone:
	case <-time.After(time.Second):
		t.Fatal("stream was not closed")
	}
	health := inst.comboHealth.SnapshotAll()["cheepest"]
	if got := health[targetHealthKey(store.ComboTarget{Model: "primary-down", Provider: "codex"})]; got.FailureCount != 2 || got.SuccessCount != 0 || got.LastError != "first read failed" {
		t.Fatalf("first stream failure was not recorded: %+v", got)
	}
	mu.Lock()
	if len(emitted) != 1 || !strings.Contains(emitted[0], `"ok":1`) {
		t.Fatalf("unexpected emitted stream chunks: %v", emitted)
	}
	mu.Unlock()

	// 5. Management API /combos GET & PUT
	putReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodPut,
		Path:   APIBasePath + "/combos",
		Body:   []byte(`{"name":"fast","targets":[{"model":"gpt-4o-mini"}],"max_attempts":2,"retry_statuses":[429],"enabled":true}`),
	})
	putRaw, _ := inst.HandleCall("management.handle", putReq)
	var putEnv Envelope
	_ = json.Unmarshal(putRaw, &putEnv)
	var putResp ManagementResponse
	_ = json.Unmarshal(putEnv.Result, &putResp)
	if !strings.Contains(string(putResp.Body), `"ok":true`) {
		t.Fatalf("PUT /combos failed: %s", string(putResp.Body))
	}

	createReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodPost,
		Path:   APIBasePath + "/combos",
		Body:   []byte(`{"name":"fast","targets":[{"model":"different"}],"enabled":true}`),
	})
	createRaw, _ := inst.HandleCall("management.handle", createReq)
	var createEnv Envelope
	_ = json.Unmarshal(createRaw, &createEnv)
	var createResp ManagementResponse
	_ = json.Unmarshal(createEnv.Result, &createResp)
	if createResp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate create returned %d: %s", createResp.StatusCode, createResp.Body)
	}

	getReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodGet,
		Path:   APIBasePath + "/combos",
		Query:  url.Values{},
	})
	getRaw, _ := inst.HandleCall("management.handle", getReq)
	var getEnv Envelope
	_ = json.Unmarshal(getRaw, &getEnv)
	var getResp ManagementResponse
	_ = json.Unmarshal(getEnv.Result, &getResp)
	if !strings.Contains(string(getResp.Body), `"fast"`) || !strings.Contains(string(getResp.Body), `"cheepest"`) || strings.Contains(string(getResp.Body), `"different"`) {
		t.Fatalf("GET /combos missing routes: %s", string(getResp.Body))
	}

	// 6. Test host.auth.models discovery filtering out combo aliases
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method == "host.auth.models" {
			return json.Marshal(HostAuthModelsResponse{
				Credentials: []HostAuthModels{
					{ID: "auth1", Provider: "codex", Models: []string{"gpt-6.1-sol", "cheepest"}},
					{ID: "auth2", Provider: "copilot", Models: []string{"claude-sonnet-4-5", "gpt-6.1-sol"}},
				},
			})
		}
		return []byte(`{}`), nil
	})
	modReq, _ := json.Marshal(ManagementRequest{Method: http.MethodGet, Path: APIBasePath + "/models"})
	modRaw, _ := inst.HandleCall("management.handle", modReq)
	var modEnv Envelope
	_ = json.Unmarshal(modRaw, &modEnv)
	var modResp ManagementResponse
	_ = json.Unmarshal(modEnv.Result, &modResp)
	if !strings.Contains(string(modResp.Body), `"gpt-6.1-sol"`) || strings.Contains(string(modResp.Body), `"cheepest"`) {
		t.Fatalf("unexpected /models response: %s", string(modResp.Body))
	}
}

func TestComboStrategiesCooldownAndLeastCost(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(1024),
		comboHealth: NewComboHealthTracker(),
	}
	dbPath := filepath.Join(t.TempDir(), "combo_strat_test.db")
	cfgYAML := "db_path: " + dbPath + "\npricing_url: http://127.0.0.1:1/unreachable\n"
	regPayload, _ := json.Marshal(registerRequest{ConfigYAML: []byte(cfgYAML), SchemaVersion: 12})
	_, _ = inst.HandleCall("plugin.register", regPayload)
	defer func() {
		_, _ = inst.HandleCall("plugin.shutdown", nil)
	}()

	// Round-robin + cooldown test
	putRR, _ := json.Marshal(ManagementRequest{
		Method: http.MethodPut,
		Path:   APIBasePath + "/combos",
		Body:   []byte(`{"name":"rr-combo","strategy":"round-robin","targets":[{"model":"m-a"},{"model":"m-b"}],"max_attempts":2,"retry_statuses":[429],"cooldown_seconds":60,"enabled":true}`),
	})
	_, _ = inst.HandleCall("management.handle", putRR)

	var order []string
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method == "host.model.execute" {
			var hr HostModelExecutionRequest
			_ = json.Unmarshal(payload, &hr)
			order = append(order, hr.Model)
			if hr.Model == "m-a" {
				return json.Marshal(HostModelExecutionResponse{StatusCode: 429, Body: []byte("rate limit")})
			}
			return json.Marshal(HostModelExecutionResponse{StatusCode: 200, Body: []byte(`{"ok":true}`)})
		}
		return nil, nil
	})

	execReq, _ := json.Marshal(ExecutorRequest{Model: "rr-combo", SourceFormat: "openai", OriginalRequest: []byte(`{}`)})
	// Call 1: tries m-a (429 -> cooldown 60s), falls back to m-b (200)
	_, _ = inst.HandleCall("executor.execute", execReq)
	// Call 2: m-a is in cooldown, so it goes straight to m-b without touching m-a!
	_, _ = inst.HandleCall("executor.execute", execReq)
	if len(order) != 3 || order[0] != "m-a" || order[1] != "m-b" || order[2] != "m-b" {
		t.Fatalf("expected cooldown to skip m-a on second call, got order=%v", order)
	}

	// Reset cooldown and test least-cost strategy (gpt-4o-mini cheaper than gpt-4o)
	resetReq, _ := json.Marshal(ManagementRequest{
		Method: http.MethodPost,
		Path:   APIBasePath + "/combos/reset-cooldown",
		Query:  url.Values{"name": {"rr-combo"}},
	})
	_, _ = inst.HandleCall("management.handle", resetReq)
	if rem := inst.comboHealth.CooldownRemaining("rr-combo", "m-a"); rem != 0 {
		t.Fatalf("expected cooldown cleared, got %v", rem)
	}

	putLC, _ := json.Marshal(ManagementRequest{
		Method: http.MethodPut,
		Path:   APIBasePath + "/combos",
		Body:   []byte(`{"name":"cheap-combo","strategy":"least-cost","targets":[{"model":"gpt-4o"},{"model":"gpt-4o-mini"}],"max_attempts":2,"retry_statuses":[429],"cooldown_seconds":60,"enabled":true}`),
	})
	_, _ = inst.HandleCall("management.handle", putLC)

	order = nil
	execLC, _ := json.Marshal(ExecutorRequest{Model: "cheap-combo", SourceFormat: "openai", OriginalRequest: []byte(`{}`)})
	_, _ = inst.HandleCall("executor.execute", execLC)
	if len(order) != 1 || order[0] != "gpt-4o-mini" {
		t.Fatalf("expected least-cost to pick gpt-4o-mini first, got %v", order)
	}
}

func TestAutoVisionRoutingAndFallback(t *testing.T) {
	inst := &Instance{
		cfg:         DefaultConfig(),
		cache:       NewPayloadCache(1024),
		comboHealth: NewComboHealthTracker(),
	}
	dbPath := filepath.Join(t.TempDir(), "vision_test.db")
	cfgYAML := "db_path: " + dbPath + "\npricing_url: http://127.0.0.1:1/unreachable\n"
	regPayload, _ := json.Marshal(registerRequest{ConfigYAML: []byte(cfgYAML), SchemaVersion: 12})
	_, _ = inst.HandleCall("plugin.register", regPayload)
	defer func() {
		_, _ = inst.HandleCall("plugin.shutdown", nil)
	}()

	// Configure auto-vision routing via PUT /vision
	putVis, _ := json.Marshal(ManagementRequest{
		Method: http.MethodPut,
		Path:   APIBasePath + "/vision",
		Body:   []byte(`{"enabled":true,"strategy":"priority","targets":[{"model":"vision-primary"},{"model":"vision-backup"}],"bypass_models":["claude-"],"max_attempts":2,"retry_statuses":[429],"cooldown_seconds":60}`),
	})
	_, _ = inst.HandleCall("management.handle", putVis)

	// 1. Text-only request to deepseek-chat -> NOT routed to vision
	textRouteReq, _ := json.Marshal(ModelRouteRequest{
		RequestedModel: "deepseek-chat",
		Body:           []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hello"}]}`),
	})
	trRaw, _ := inst.HandleCall("model.route", textRouteReq)
	var trEnv Envelope
	_ = json.Unmarshal(trRaw, &trEnv)
	var trResp ModelRouteResponse
	_ = json.Unmarshal(trEnv.Result, &trResp)
	if trResp.Handled {
		t.Fatalf("expected text-only request not routed to vision, got %+v", trResp)
	}

	// 2. Vision request to deepseek-chat -> Handled=true -> routes to vision-primary -> 429 -> vision-backup
	imgBody := []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AAA"}}]}]}`)
	imgRouteReq, _ := json.Marshal(ModelRouteRequest{
		RequestedModel: "deepseek-chat",
		Body:           imgBody,
	})
	irRaw, _ := inst.HandleCall("model.route", imgRouteReq)
	var irEnv Envelope
	_ = json.Unmarshal(irRaw, &irEnv)
	var irResp ModelRouteResponse
	_ = json.Unmarshal(irEnv.Result, &irResp)
	if !irResp.Handled || irResp.TargetKind != "self" || !strings.Contains(irResp.Reason, "vision") {
		t.Fatalf("expected image request routed to vision, got %+v", irResp)
	}

	var routedModels []string
	inst.SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method == "host.model.execute" {
			var hr HostModelExecutionRequest
			_ = json.Unmarshal(payload, &hr)
			routedModels = append(routedModels, hr.Model)
			if hr.Model == "vision-primary" {
				return json.Marshal(HostModelExecutionResponse{StatusCode: 429, Body: []byte("busy")})
			}
			return json.Marshal(HostModelExecutionResponse{StatusCode: 200, Body: []byte(`{"vision":"ok"}`)})
		}
		return nil, nil
	})
	execReq, _ := json.Marshal(ExecutorRequest{
		Model:           "deepseek-chat",
		SourceFormat:    "openai",
		OriginalRequest: imgBody,
	})
	execRaw, _ := inst.HandleCall("executor.execute", execReq)
	if !strings.Contains(string(execRaw), `"ok":true`) || len(routedModels) != 2 || routedModels[1] != "vision-backup" {
		t.Fatalf("unexpected vision fallback: models=%v raw=%s", routedModels, string(execRaw))
	}

	// 3. Bypassed model or model already in vision targets -> NOT re-routed
	for _, m := range []string{"claude-sonnet-4-6", "vision-backup"} {
		bReq, _ := json.Marshal(ModelRouteRequest{RequestedModel: m, Body: imgBody})
		bRaw, _ := inst.HandleCall("model.route", bReq)
		var bEnv Envelope
		_ = json.Unmarshal(bRaw, &bEnv)
		var bResp ModelRouteResponse
		_ = json.Unmarshal(bEnv.Result, &bResp)
		if bResp.Handled {
			t.Fatalf("expected model %q to bypass vision re-routing", m)
		}
	}
}

func TestComboCooldownSeparatesProviders(t *testing.T) {
	tracker := NewComboHealthTracker()
	first := store.ComboTarget{Model: "same-model", Provider: "first"}
	second := store.ComboTarget{Model: "same-model", Provider: "second"}
	tracker.RecordFailure("combo", targetHealthKey(first), 429, "rate limit", 60)
	tracker.RecordSuccess("combo", targetHealthKey(second))
	if tracker.CooldownRemaining("combo", targetHealthKey(first)) == 0 ||
		tracker.CooldownRemaining("combo", targetHealthKey(second)) != 0 {
		t.Fatal("cooldown crossed provider boundaries")
	}
}
