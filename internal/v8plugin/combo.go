package v8plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"cpadashboard/internal/parser"
	"cpadashboard/internal/pricing"
	"cpadashboard/internal/store"
)

const visionComboKey = "__vision__"

type targetHealthState struct {
	SuccessCount  int64
	FailureCount  int64
	LastStatus    int
	LastError     string
	CooldownUntil time.Time
}

// ComboHealthTracker tracks per-combo target health, cooldowns, and round-robin rotation.
type ComboHealthTracker struct {
	mu      sync.Mutex
	targets map[string]map[string]*targetHealthState
	rr      map[string]uint64
}

// NewComboHealthTracker initializes a ComboHealthTracker.
func NewComboHealthTracker() *ComboHealthTracker {
	return &ComboHealthTracker{
		targets: make(map[string]map[string]*targetHealthState),
		rr:      make(map[string]uint64),
	}
}

func targetHealthKey(target store.ComboTarget) string {
	model := strings.ToLower(strings.TrimSpace(target.Model))
	provider := strings.ToLower(strings.TrimSpace(target.Provider))
	protocol := strings.ToLower(strings.TrimSpace(target.Protocol))
	if provider == "" && protocol == "" {
		return model
	}
	return strings.Join([]string{model, provider, protocol}, "\x1f")
}

func (t *ComboHealthTracker) getTargetLocked(comboName, model string) *targetHealthState {
	ck := strings.ToLower(strings.TrimSpace(comboName))
	mk := strings.ToLower(strings.TrimSpace(model))
	m, ok := t.targets[ck]
	if !ok {
		m = make(map[string]*targetHealthState)
		t.targets[ck] = m
	}
	st, ok := m[mk]
	if !ok {
		st = &targetHealthState{}
		m[mk] = st
	}
	return st
}

// RecordSuccess increments success count and clears any active cooldown for the target.
func (t *ComboHealthTracker) RecordSuccess(comboName, model string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.getTargetLocked(comboName, model)
	st.SuccessCount++
	st.LastStatus = http.StatusOK
	st.LastError = ""
	st.CooldownUntil = time.Time{}
}

// RecordFailure records a failure and optionally places the target into cooldown.
func (t *ComboHealthTracker) RecordFailure(comboName, model string, status int, errMsg string, cooldownSec int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.getTargetLocked(comboName, model)
	st.FailureCount++
	st.LastStatus = status
	if len(errMsg) > 220 {
		errMsg = errMsg[:220] + "..."
	}
	st.LastError = errMsg
	if cooldownSec > 0 {
		st.CooldownUntil = time.Now().UTC().Add(time.Duration(cooldownSec) * time.Second)
	}
}

// CooldownRemaining returns remaining cooldown duration for a target (0 if healthy).
func (t *ComboHealthTracker) CooldownRemaining(comboName, model string) time.Duration {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ck := strings.ToLower(strings.TrimSpace(comboName))
	mk := strings.ToLower(strings.TrimSpace(model))
	m, ok := t.targets[ck]
	if !ok {
		return 0
	}
	st, ok := m[mk]
	if !ok || st.CooldownUntil.IsZero() {
		return 0
	}
	rem := time.Until(st.CooldownUntil)
	if rem <= 0 {
		st.CooldownUntil = time.Time{}
		return 0
	}
	return rem
}

// NextRoundRobinOffset returns and increments the round-robin index for comboName.
func (t *ComboHealthTracker) NextRoundRobinOffset(comboName string, n int) int {
	if t == nil || n <= 1 {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ck := strings.ToLower(strings.TrimSpace(comboName))
	idx := t.rr[ck]
	t.rr[ck] = idx + 1
	return int(idx % uint64(n))
}

// Reset clears active cooldowns for comboName (or all combos when comboName == "").
func (t *ComboHealthTracker) Reset(comboName string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ck := strings.ToLower(strings.TrimSpace(comboName))
	if ck == "" {
		for _, m := range t.targets {
			for _, st := range m {
				st.CooldownUntil = time.Time{}
			}
		}
		return
	}
	if m, ok := t.targets[ck]; ok {
		for _, st := range m {
			st.CooldownUntil = time.Time{}
		}
	}
}

// SnapshotAll returns health status keyed by combo name and target identity.
func (t *ComboHealthTracker) SnapshotAll() map[string]map[string]TargetHealth {
	out := make(map[string]map[string]TargetHealth)
	if t == nil {
		return out
	}
	now := time.Now().UTC()
	t.mu.Lock()
	defer t.mu.Unlock()
	for comboName, m := range t.targets {
		sub := make(map[string]TargetHealth, len(m))
		for targetKey, st := range m {
			model, _, _ := strings.Cut(targetKey, "\x1f")
			var remSec int64
			var cdUntil string
			if !st.CooldownUntil.IsZero() {
				rem := st.CooldownUntil.Sub(now)
				if rem > 0 {
					remSec = int64(rem.Seconds()) + 1
					cdUntil = st.CooldownUntil.Format(time.RFC3339)
				}
			}
			sub[targetKey] = TargetHealth{
				Model:                model,
				SuccessCount:         st.SuccessCount,
				FailureCount:         st.FailureCount,
				LastStatus:           st.LastStatus,
				LastError:            st.LastError,
				CooldownUntil:        cdUntil,
				CooldownRemainingSec: remSec,
			}
		}
		out[comboName] = sub
	}
	return out
}

func (p *Instance) handleModelRegister() ([]byte, error) {
	p.mu.RLock()
	st := p.store
	p.mu.RUnlock()

	if st == nil {
		return okEnvelope(ModelRegistrationResponse{Provider: "cpa-coding", Models: []ModelInfo{}})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	routes, err := st.ListComboRoutes(ctx)
	if err != nil {
		return okEnvelope(ModelRegistrationResponse{Provider: "cpa-coding", Models: []ModelInfo{}})
	}

	now := time.Now().Unix()
	models := make([]ModelInfo, 0, len(routes))
	for _, r := range routes {
		if !r.Enabled || !r.HasEnabledTargets() {
			continue
		}
		models = append(models, ModelInfo{
			ID:          r.Name,
			Object:      "model",
			Created:     now,
			OwnedBy:     "cpa-coding",
			Type:        "cpa-coding",
			DisplayName: r.Name,
			Name:        r.Name,
			UserDefined: true,
		})
	}
	return okEnvelope(ModelRegistrationResponse{Provider: "cpa-coding", Models: models})
}

func shouldRouteToVision(ctx context.Context, st *store.Store, requestedModel string, body []byte) (*store.ComboRoute, bool) {
	if st == nil || !parser.HasVisionContent(body) {
		return nil, false
	}
	vcfg, err := st.GetVisionConfig(ctx)
	if err != nil || vcfg == nil || !vcfg.Enabled || len(vcfg.Targets) == 0 {
		return nil, false
	}

	reqNorm := strings.ToLower(strings.TrimSpace(requestedModel))
	for _, t := range vcfg.Targets {
		if t.IsEnabled() && strings.ToLower(strings.TrimSpace(t.Model)) == reqNorm {
			return nil, false
		}
	}
	for _, bp := range vcfg.BypassModels {
		bpNorm := strings.ToLower(strings.TrimSpace(bp))
		if bpNorm != "" && strings.HasPrefix(reqNorm, bpNorm) {
			return nil, false
		}
	}

	return &store.ComboRoute{
		Name:            visionComboKey,
		Strategy:        vcfg.Strategy,
		Targets:         vcfg.Targets,
		MaxAttempts:     vcfg.MaxAttempts,
		RetryStatuses:   vcfg.RetryStatuses,
		CooldownSeconds: vcfg.CooldownSeconds,
		Enabled:         true,
	}, true
}

func (p *Instance) handleModelRoute(payload []byte) ([]byte, error) {
	var req ModelRouteRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return okEnvelope(ModelRouteResponse{Handled: false})
	}

	p.mu.RLock()
	st := p.store
	p.mu.RUnlock()

	if st == nil || strings.TrimSpace(req.RequestedModel) == "" {
		return okEnvelope(ModelRouteResponse{Handled: false})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if vr, ok := shouldRouteToVision(ctx, st, req.RequestedModel, req.Body); ok {
		return okEnvelope(ModelRouteResponse{
			Handled:    true,
			TargetKind: "self",
			Target:     "cpa-coding",
			Reason:     fmt.Sprintf("auto vision %s (%d targets)", vr.Strategy, len(vr.Targets)),
		})
	}

	route, err := st.GetComboRoute(ctx, req.RequestedModel)
	if err != nil || route == nil || !route.Enabled || !route.HasEnabledTargets() {
		return okEnvelope(ModelRouteResponse{Handled: false})
	}

	return okEnvelope(ModelRouteResponse{
		Handled:    true,
		TargetKind: "self",
		Target:     "cpa-coding",
		Reason:     fmt.Sprintf("combo %s (%d targets)", route.Strategy, len(route.Targets)),
	})
}

func (p *Instance) handleExecutorIdentifier() ([]byte, error) {
	return okEnvelope(map[string]string{"identifier": "cpa-coding"})
}

func (p *Instance) lookupRouteAndDeps(model string, body []byte) (*store.ComboRoute, HostCaller, *store.Store, *ComboHealthTracker, error) {
	p.mu.RLock()
	st := p.store
	caller := p.hostCaller
	tracker := p.comboHealth
	p.mu.RUnlock()

	if caller == nil {
		return nil, nil, nil, nil, fmt.Errorf("host callback bridge is unavailable")
	}
	if st == nil {
		return nil, nil, nil, nil, fmt.Errorf("combo route store is unavailable")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if vr, ok := shouldRouteToVision(ctx, st, model, body); ok {
		return vr, caller, st, tracker, nil
	}

	route, err := st.GetComboRoute(ctx, model)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if route == nil || !route.Enabled || !route.HasEnabledTargets() {
		return nil, nil, nil, nil, fmt.Errorf("combo route %q not found or disabled", model)
	}
	return route, caller, st, tracker, nil
}

func (p *Instance) handleExecutorExecute(payload []byte) ([]byte, error) {
	var req ExecutorRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return errorEnvelope("invalid_request", err.Error()), nil
	}

	reqBody := req.OriginalRequest
	if len(reqBody) == 0 {
		reqBody = req.Payload
	}
	route, caller, st, tracker, err := p.lookupRouteAndDeps(req.Model, reqBody)
	if err != nil {
		return errorEnvelope("combo_not_found", err.Error()), nil
	}
	callerScope, _ := req.Metadata["caller_scope"].(string)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	attempts := buildAttemptPlan(ctx, route, tracker, st)
	cancel()
	if len(attempts) == 0 {
		return errorEnvelope("combo_no_targets", "no enabled targets in combo route"), nil
	}

	p.mu.RLock()
	flow := p.flow
	p.mu.RUnlock()

	flowKey := correlationKey("", "", req.Metadata)
	if flowKey == "" {
		flowKey = "exec:" + route.Name + ":" + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	if flow != nil {
		defer flow.End(flowKey)
	}

	var lastErr *EnvelopeError
	runID, headers := playgroundRun(req.Headers)

	for i, target := range attempts {
		healthKey := targetHealthKey(target)
		started := time.Now()
		recordAttempt := func(status int, code string) {
			flow.recordPlaygroundAttempt(runID, target.Model, target.Provider, started, status, code)
		}
		if flow != nil {
			flow.Start(flowKey, target.Model, route.Name, req.SourceFormat)
		}
		exitProto := target.Protocol
		if exitProto == "" {
			exitProto = req.Format
		}
		if exitProto == "" {
			exitProto = req.SourceFormat
		}

		hostReqBytes, _ := json.Marshal(HostModelExecutionRequest{
			EntryProtocol:  req.SourceFormat,
			ExitProtocol:   exitProto,
			Model:          target.Model,
			Stream:         false,
			Body:           reqBody,
			Headers:        headers,
			Query:          req.Query,
			Alt:            req.Alt,
			ForcedProvider: target.Provider,
			CallerScope:    callerScope,
			HostCallbackID: req.HostCallbackID,
		})

		rawResp, callErr := caller("host.model.execute", hostReqBytes)
		if callErr != nil {
			envErr := toEnvelopeError(callErr)
			if isClientCanceled(envErr.HTTPStatus, envErr.Message) {
				envErr.HTTPStatus = 499
				lastErr = envErr
				recordAttempt(499, envErr.Code)
				log.Printf("[cpa-coding] combo %q (%s) target[%d]=%s canceled by client", route.Name, route.Strategy, i, target.Model)
				break
			}
			lastErr = envErr
			recordAttempt(lastErr.HTTPStatus, lastErr.Code)
			tracker.RecordFailure(route.Name, healthKey, envErr.HTTPStatus, envErr.Message, route.CooldownSeconds)
			log.Printf("[cpa-coding] combo %q (%s) target[%d]=%s failed: %s (status=%d)", route.Name, route.Strategy, i, target.Model, envErr.Message, envErr.HTTPStatus)
			if i+1 < len(attempts) && shouldRetryCombo(envErr.HTTPStatus, route.RetryStatuses, true) {
				continue
			}
			break
		}

		var execResp HostModelExecutionResponse
		if err := json.Unmarshal(rawResp, &execResp); err != nil {
			lastErr = &EnvelopeError{Code: "decode_error", Message: err.Error(), HTTPStatus: http.StatusBadGateway}
			recordAttempt(lastErr.HTTPStatus, lastErr.Code)
			tracker.RecordFailure(route.Name, healthKey, http.StatusBadGateway, err.Error(), route.CooldownSeconds)
			continue
		}

		if execResp.StatusCode >= 200 && execResp.StatusCode < 300 {
			recordAttempt(execResp.StatusCode, "")
			tracker.RecordSuccess(route.Name, healthKey)
			p.mu.RLock()
			cache := p.cache
			cfg := p.cfg
			p.mu.RUnlock()
			if cache != nil {
				logID, captured, wireParsed := cache.RecordResponse(ResponseInterceptRequest{
					Kind:            "execution",
					RequestID:       req.RequestID,
					TraceID:         req.TraceID,
					SourceFormat:    req.SourceFormat,
					Model:           req.Model,
					RequestHeaders:  req.Headers,
					ResponseHeaders: execResp.Headers,
					OriginalRequest: reqBody,
					Body:            execResp.Body,
					StatusCode:      execResp.StatusCode,
					Metadata:        req.Metadata,
				})
				flushCapturedPayloads(st, cfg, logID, captured, wireParsed)
				log.Printf("[cpa-coding] combo exec capture model=%q trace=%q req=%q meta=%v reqLen=%d respLen=%d logID=%d cacheLen=%d", req.Model, req.TraceID, req.RequestID, metaKeys(req.Metadata), len(reqBody), len(execResp.Body), logID, cache.Len())
			}
			return okEnvelope(ExecutorResponse{
				Payload: execResp.Body,
				Headers: execResp.Headers,
			})
		}

		lastErr = formatRetryError(execResp.StatusCode, execResp.Body)
		if isClientCanceled(execResp.StatusCode, lastErr.Message) {
			lastErr.HTTPStatus = 499
			recordAttempt(499, lastErr.Code)
			log.Printf("[cpa-coding] combo %q (%s) target[%d]=%s returned HTTP 499 (client canceled)", route.Name, route.Strategy, i, target.Model)
			break
		}
		recordAttempt(lastErr.HTTPStatus, lastErr.Code)
		tracker.RecordFailure(route.Name, healthKey, execResp.StatusCode, lastErr.Message, route.CooldownSeconds)
		log.Printf("[cpa-coding] combo %q (%s) target[%d]=%s returned HTTP %d", route.Name, route.Strategy, i, target.Model, execResp.StatusCode)
		if i+1 < len(attempts) && shouldRetryCombo(execResp.StatusCode, route.RetryStatuses, false) {
			continue
		}
		break
	}

	if lastErr == nil {
		lastErr = &EnvelopeError{Code: "combo_exhausted", Message: "all combo targets failed", HTTPStatus: http.StatusBadGateway}
	}
	p.mu.RLock()
	cache := p.cache
	cfg := p.cfg
	p.mu.RUnlock()
	if cache != nil && lastErr.Message != "" {
		logID, captured, wireParsed := cache.RecordResponse(ResponseInterceptRequest{
			Kind:            "execution",
			RequestID:       req.RequestID,
			TraceID:         req.TraceID,
			SourceFormat:    req.SourceFormat,
			Model:           req.Model,
			RequestHeaders:  req.Headers,
			OriginalRequest: reqBody,
			Body:            []byte(lastErr.Message),
			StatusCode:      lastErr.HTTPStatus,
			Metadata:        req.Metadata,
		})
		flushCapturedPayloads(st, cfg, logID, captured, wireParsed)
	}
	return marshalEnvelopeError(lastErr), nil
}

func (p *Instance) handleExecutorExecuteStream(payload []byte) ([]byte, error) {
	var req ExecutorRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return errorEnvelope("invalid_request", err.Error()), nil
	}

	reqBody := req.OriginalRequest
	if len(reqBody) == 0 {
		reqBody = req.Payload
	}
	route, caller, st, tracker, err := p.lookupRouteAndDeps(req.Model, reqBody)
	if err != nil {
		return errorEnvelope("combo_not_found", err.Error()), nil
	}
	callerScope, _ := req.Metadata["caller_scope"].(string)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	attempts := buildAttemptPlan(ctx, route, tracker, st)
	cancel()
	if len(attempts) == 0 {
		return errorEnvelope("combo_no_targets", "no enabled targets in combo route"), nil
	}

	p.mu.RLock()
	flow := p.flow
	cache := p.cache
	cfg := p.cfg
	p.mu.RUnlock()

	flowKey := correlationKey("", "", req.Metadata)
	if flowKey == "" {
		flowKey = "exec:" + route.Name + ":" + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	streamStarted := false
	defer func() {
		if !streamStarted && flow != nil {
			flow.End(flowKey)
		}
	}()

	var lastErr *EnvelopeError
	runID, headers := playgroundRun(req.Headers)

	for i, target := range attempts {
		healthKey := targetHealthKey(target)
		started := time.Now()
		recordAttempt := func(status int, code string) {
			flow.recordPlaygroundAttempt(runID, target.Model, target.Provider, started, status, code)
		}
		if flow != nil {
			flow.Start(flowKey, target.Model, route.Name, req.SourceFormat)
		}
		exitProto := target.Protocol
		if exitProto == "" {
			exitProto = req.Format
		}
		if exitProto == "" {
			exitProto = req.SourceFormat
		}

		hostReqBytes, _ := json.Marshal(HostModelExecutionRequest{
			EntryProtocol:  req.SourceFormat,
			ExitProtocol:   exitProto,
			Model:          target.Model,
			Stream:         true,
			Body:           reqBody,
			Headers:        headers,
			Query:          req.Query,
			Alt:            req.Alt,
			ForcedProvider: target.Provider,
			CallerScope:    callerScope,
			HostCallbackID: req.HostCallbackID,
		})

		rawOpen, callErr := caller("host.model.execute_stream", hostReqBytes)
		if callErr != nil {
			envErr := toEnvelopeError(callErr)
			if isClientCanceled(envErr.HTTPStatus, envErr.Message) {
				envErr.HTTPStatus = 499
				lastErr = envErr
				recordAttempt(499, envErr.Code)
				log.Printf("[cpa-coding] combo stream %q (%s) target[%d]=%s canceled by client", route.Name, route.Strategy, i, target.Model)
				break
			}
			lastErr = envErr
			recordAttempt(lastErr.HTTPStatus, lastErr.Code)
			tracker.RecordFailure(route.Name, healthKey, envErr.HTTPStatus, envErr.Message, route.CooldownSeconds)
			log.Printf("[cpa-coding] combo stream %q (%s) target[%d]=%s failed: %s (status=%d)", route.Name, route.Strategy, i, target.Model, envErr.Message, envErr.HTTPStatus)
			if i+1 < len(attempts) && shouldRetryCombo(envErr.HTTPStatus, route.RetryStatuses, true) {
				continue
			}
			break
		}

		var openResp HostModelStreamResponse
		if err := json.Unmarshal(rawOpen, &openResp); err != nil || openResp.StreamID == "" {
			lastErr = &EnvelopeError{Code: "decode_error", Message: "invalid host stream response", HTTPStatus: http.StatusBadGateway}
			recordAttempt(lastErr.HTTPStatus, lastErr.Code)
			tracker.RecordFailure(route.Name, healthKey, http.StatusBadGateway, lastErr.Message, route.CooldownSeconds)
			continue
		}

		if openResp.StatusCode >= 400 {
			closeHostModelStream(caller, openResp.StreamID)
			lastErr = &EnvelopeError{
				Code:       "combo_target_failed",
				Message:    fmt.Sprintf("combo target %s returned HTTP %d", target.Model, openResp.StatusCode),
				HTTPStatus: openResp.StatusCode,
			}
			if isClientCanceled(openResp.StatusCode, lastErr.Message) {
				lastErr.HTTPStatus = 499
				recordAttempt(499, lastErr.Code)
				break
			}
			recordAttempt(lastErr.HTTPStatus, lastErr.Code)
			tracker.RecordFailure(route.Name, healthKey, openResp.StatusCode, lastErr.Message, route.CooldownSeconds)
			if i+1 < len(attempts) && shouldRetryCombo(openResp.StatusCode, route.RetryStatuses, false) {
				continue
			}
			break
		}

		firstChunk, err := readFirstHostStreamChunk(caller, openResp.StreamID)
		if err != nil {
			closeHostModelStream(caller, openResp.StreamID)
			lastErr = toEnvelopeError(err)
			if isClientCanceled(lastErr.HTTPStatus, lastErr.Message) {
				lastErr.HTTPStatus = 499
				recordAttempt(499, lastErr.Code)
				break
			}
			recordAttempt(lastErr.HTTPStatus, lastErr.Code)
			tracker.RecordFailure(route.Name, healthKey, lastErr.HTTPStatus, lastErr.Message, route.CooldownSeconds)
			if shouldRetryCombo(lastErr.HTTPStatus, route.RetryStatuses, true) {
				continue
			}
			break
		}

		recordAttempt(openResp.StatusCode, "")
		streamStarted = true
		go func() {
			defer closeHostModelStream(caller, openResp.StreamID)
			if flow != nil {
				defer flow.End(flowKey)
			}
			var bufferedChunks [][]byte
			bufferedBytes := 0
			maxCaptureBytes := 0
			if cache != nil {
				maxCaptureBytes = cache.maxBytes
			}
			onChunk := func(b []byte) {
				if cache == nil || maxCaptureBytes <= 0 || bufferedBytes >= maxCaptureBytes {
					return
				}
				rem := maxCaptureBytes - bufferedBytes
				cp := b
				if len(cp) > rem {
					cp = cp[:rem]
				}
				bufferedChunks = append(bufferedChunks, append([]byte(nil), cp...))
				bufferedBytes += len(cp)
			}
			finished, err := pumpHostStream(caller, openResp.StreamID, req.StreamID, firstChunk, onChunk)
			if !finished {
				return
			}
			closePayload := HostStreamCloseRequest{StreamID: req.StreamID}
			if err != nil {
				detail := toEnvelopeError(err)
				if isClientCanceled(detail.HTTPStatus, detail.Message) {
					detail.HTTPStatus = 499
				} else {
					tracker.RecordFailure(route.Name, healthKey, detail.HTTPStatus, detail.Message, route.CooldownSeconds)
				}
				closePayload.Error = err.Error()
				closePayload.ErrorDetail = detail
			} else {
				tracker.RecordSuccess(route.Name, healthKey)
				if cache != nil && len(bufferedChunks) > 0 {
					logID, captured, wireParsed := cache.RecordFallbackStream(
						req.TraceID, req.RequestID, req.Metadata, req.SourceFormat, reqBody, openResp.Headers, bufferedChunks,
					)
					flushCapturedPayloads(st, cfg, logID, captured, wireParsed)
				}
			}
			closeReq, _ := json.Marshal(closePayload)
			_, _ = caller("host.stream.close", closeReq)
		}()

		return okEnvelope(ExecutorStreamResponse{
			Headers: openResp.Headers,
		})
	}

	if lastErr == nil {
		lastErr = &EnvelopeError{Code: "combo_exhausted", Message: "all combo targets failed", HTTPStatus: http.StatusBadGateway}
	}
	return marshalEnvelopeError(lastErr), nil
}

// listAvailableModelsLocked requires the caller to hold p.mu for reading.
func (p *Instance) listAvailableModelsLocked(ctx context.Context) ([]AvailableModel, error) {
	caller := p.hostCaller
	st := p.store

	if caller == nil {
		return []AvailableModel{}, nil
	}

	raw, err := caller("host.auth.models", []byte(`{}`))
	if err != nil {
		return nil, err
	}
	var resp HostAuthModelsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}

	comboSet := make(map[string]bool)
	if st != nil {
		if routes, rerr := st.ListComboRoutes(ctx); rerr == nil {
			for _, r := range routes {
				comboSet[strings.ToLower(strings.TrimSpace(r.Name))] = true
			}
		}
	}

	provMap := make(map[string]map[string]bool)
	for _, cred := range resp.Credentials {
		if strings.EqualFold(cred.Provider, "cpa-coding") {
			continue
		}
		for _, m := range cred.Models {
			model := strings.TrimSpace(m)
			if model == "" || comboSet[strings.ToLower(model)] {
				continue
			}
			pm, ok := provMap[model]
			if !ok {
				pm = make(map[string]bool)
				provMap[model] = pm
			}
			if cred.Provider != "" {
				pm[cred.Provider] = true
			}
		}
	}

	out := make([]AvailableModel, 0, len(provMap))
	for model, pm := range provMap {
		provs := make([]string, 0, len(pm))
		for pv := range pm {
			provs = append(provs, pv)
		}
		sort.Strings(provs)
		out = append(out, AvailableModel{Model: model, Providers: provs})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Model) < strings.ToLower(out[j].Model)
	})
	return out, nil
}

func readHostStreamChunk(caller HostCaller, streamID string) (HostModelStreamReadResponse, error) {
	req, _ := json.Marshal(HostModelStreamReadRequest{StreamID: streamID})
	raw, err := caller("host.model.stream_read", req)
	if err != nil {
		return HostModelStreamReadResponse{}, err
	}
	var chunk HostModelStreamReadResponse
	err = json.Unmarshal(raw, &chunk)
	return chunk, err
}

func readFirstHostStreamChunk(caller HostCaller, streamID string) (HostModelStreamReadResponse, error) {
	for {
		chunk, err := readHostStreamChunk(caller, streamID)
		switch {
		case err != nil:
			return chunk, err
		case chunk.Error != "":
			return chunk, errors.New(chunk.Error)
		case len(chunk.Payload) > 0:
			return chunk, nil
		case chunk.Done:
			return chunk, errors.New("upstream stream ended before sending data")
		}
	}
}

// pumpHostStream returns false when the downstream no longer accepts data.
func pumpHostStream(caller HostCaller, upstreamID, downstreamID string, chunk HostModelStreamReadResponse, onChunk func([]byte)) (bool, error) {
	for {
		if len(chunk.Payload) > 0 {
			if onChunk != nil {
				onChunk(chunk.Payload)
			}
			req, _ := json.Marshal(HostStreamEmitRequest{StreamID: downstreamID, Payload: chunk.Payload})
			if _, err := caller("host.stream.emit", req); err != nil {
				return false, err
			}
		}
		if chunk.Error != "" {
			return true, errors.New(chunk.Error)
		}
		if chunk.Done {
			return true, nil
		}
		var err error
		chunk, err = readHostStreamChunk(caller, upstreamID)
		if err != nil {
			return true, err
		}
	}
}

func closeHostModelStream(caller HostCaller, streamID string) {
	if streamID == "" {
		return
	}
	req, _ := json.Marshal(HostModelStreamCloseRequest{StreamID: streamID})
	_, _ = caller("host.model.stream_close", req)
}

func buildAttemptPlan(ctx context.Context, route *store.ComboRoute, tracker *ComboHealthTracker, st *store.Store) []store.ComboTarget {
	if route == nil || len(route.Targets) == 0 {
		return nil
	}

	var healthy []store.ComboTarget
	type coolingItem struct {
		target store.ComboTarget
		rem    time.Duration
	}
	var cooling []coolingItem

	for _, t := range route.Targets {
		if !t.IsEnabled() || strings.TrimSpace(t.Model) == "" {
			continue
		}
		if rem := tracker.CooldownRemaining(route.Name, targetHealthKey(t)); rem > 0 {
			cooling = append(cooling, coolingItem{target: t, rem: rem})
		} else {
			healthy = append(healthy, t)
		}
	}

	switch strings.ToLower(strings.TrimSpace(route.Strategy)) {
	case "round-robin":
		if len(healthy) > 1 {
			off := tracker.NextRoundRobinOffset(route.Name, len(healthy))
			rotated := make([]store.ComboTarget, len(healthy))
			for i := range healthy {
				rotated[i] = healthy[(i+off)%len(healthy)]
			}
			healthy = rotated
		}
	case "random":
		if len(healthy) > 1 {
			rand.Shuffle(len(healthy), func(i, j int) {
				healthy[i], healthy[j] = healthy[j], healthy[i]
			})
		}
	case "weighted":
		if len(healthy) > 1 {
			healthy = weightedPermutation(healthy)
		}
	case "least-cost":
		if len(healthy) > 1 && st != nil {
			if catalog, err := st.ListPricing(ctx); err == nil && len(catalog) > 0 {
				costOf := func(model string) (float64, bool) {
					if m, ok := pricing.Match(model, catalog); ok {
						return m.InputPer1M + m.OutputPer1M, true
					}
					return 0, false
				}
				sort.SliceStable(healthy, func(i, j int) bool {
					ci, oki := costOf(healthy[i].Model)
					cj, okj := costOf(healthy[j].Model)
					if oki != okj {
						return oki
					}
					if !oki {
						return false
					}
					return ci < cj
				})
			}
		}
	}

	// Cooling targets are sorted soonest-to-recover and kept only as last-resort fallback.
	if len(cooling) > 1 {
		sort.SliceStable(cooling, func(i, j int) bool {
			return cooling[i].rem < cooling[j].rem
		})
	}
	ordered := make([]store.ComboTarget, 0, len(healthy)+len(cooling))
	ordered = append(ordered, healthy...)
	for _, c := range cooling {
		ordered = append(ordered, c.target)
	}

	maxAttempts := route.MaxAttempts
	if maxAttempts <= 0 || maxAttempts > len(ordered) {
		maxAttempts = len(ordered)
	}
	return ordered[:maxAttempts]
}

func weightedPermutation(items []store.ComboTarget) []store.ComboTarget {
	pool := make([]store.ComboTarget, len(items))
	copy(pool, items)
	out := make([]store.ComboTarget, 0, len(pool))
	for len(pool) > 0 {
		total := 0
		for _, t := range pool {
			w := t.Weight
			if w <= 0 {
				w = 100
			}
			total += w
		}
		pick := rand.IntN(total)
		acc := 0
		chosen := 0
		for i, t := range pool {
			w := t.Weight
			if w <= 0 {
				w = 100
			}
			acc += w
			if pick < acc {
				chosen = i
				break
			}
		}
		out = append(out, pool[chosen])
		pool = append(pool[:chosen], pool[chosen+1:]...)
	}
	return out
}

func metaKeys(m map[string]any) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func isClientCanceled(status int, msg string) bool {
	if status == 499 {
		return true
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "context canceled") || strings.Contains(lower, "client closed")
}

func shouldRetryCombo(status int, retryStatuses []int, onUnknownErr bool) bool {
	if status == 0 {
		return onUnknownErr
	}
	if len(retryStatuses) == 0 {
		retryStatuses = []int{403, 429, 500, 502, 503}
	}
	for _, s := range retryStatuses {
		if s == status {
			return true
		}
	}
	return false
}

func toEnvelopeError(err error) *EnvelopeError {
	if err == nil {
		return nil
	}
	var envErr *EnvelopeError
	if errors.As(err, &envErr) && envErr != nil {
		return envErr
	}
	return &EnvelopeError{
		Code:       "host_error",
		Message:    err.Error(),
		HTTPStatus: http.StatusBadGateway,
	}
}

func marshalEnvelopeError(e *EnvelopeError) []byte {
	raw, _ := json.Marshal(Envelope{OK: false, Error: e})
	return raw
}
