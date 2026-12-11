package v8plugin

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"cpadashboard/internal/parser"
)

// CapturedPayload holds bounded request/response headers & bodies correlated by TraceID / RequestID.
type CapturedPayload struct {
	CreatedAt       time.Time
	Keys            []string
	LogID           int64
	Completed       bool
	SourceFormat    string
	RequestedModel  string
	Protocol        parser.Protocol
	IsStream        bool
	RequestHeaders  http.Header
	RequestBody     []byte
	StatusCode      int
	ResponseHeaders http.Header
	ResponseBuf     bytes.Buffer
	RespTruncated   bool
	StreamParser    parser.StreamParser
	LineBuf         bytes.Buffer
	SkipStreamLine  bool
}

// PayloadCache buffers in-flight request/response payloads keyed by TraceID (preferred) or RequestID.
type PayloadCache struct {
	mu       sync.Mutex
	entries  map[string]*CapturedPayload
	maxBytes int
	maxItems int
	ttl      time.Duration
}

// NewPayloadCache creates a bounded PayloadCache.
func NewPayloadCache(maxBodyKB int) *PayloadCache {
	limit := maxBodyKB * 1024
	if limit <= 0 {
		limit = 2048 * 1024
	}
	return &PayloadCache{
		entries:  make(map[string]*CapturedPayload),
		maxBytes: limit,
		maxItems: 2048,
		ttl:      10 * time.Minute,
	}
}

// Len returns the number of active index keys in the cache.
func (c *PayloadCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func correlationKeys(traceID, requestID string, meta map[string]any) []string {
	var keys []string
	seen := make(map[string]struct{}, 4)
	add := func(k string) {
		if k == "" {
			return
		}
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	if t := strings.TrimSpace(traceID); t != "" {
		add("t:" + t)
	}
	if meta != nil {
		if t, ok := meta["trace_id"].(string); ok && strings.TrimSpace(t) != "" {
			add("t:" + strings.TrimSpace(t))
		}
		if t, ok := meta["TraceID"].(string); ok && strings.TrimSpace(t) != "" {
			add("t:" + strings.TrimSpace(t))
		}
	}
	if r := strings.TrimSpace(requestID); r != "" {
		add("r:" + r)
	}
	if meta != nil {
		if r, ok := meta["request_id"].(string); ok && strings.TrimSpace(r) != "" {
			add("r:" + strings.TrimSpace(r))
		}
		if r, ok := meta["RequestID"].(string); ok && strings.TrimSpace(r) != "" {
			add("r:" + strings.TrimSpace(r))
		}
	}
	return keys
}

func correlationKey(traceID, requestID string, meta map[string]any) string {
	keys := correlationKeys(traceID, requestID, meta)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

func (c *PayloadCache) getOrCreateMultiLocked(keys []string) *CapturedPayload {
	var primary *CapturedPayload
	for _, k := range keys {
		p, ok := c.entries[k]
		if !ok || p == nil {
			continue
		}
		if primary == nil {
			primary = p
			continue
		}
		if p != primary {
			mergePayloadsLocked(primary, p)
			for _, pk := range p.Keys {
				c.entries[pk] = primary
				appendUniqueKey(&primary.Keys, pk)
			}
		}
	}
	if primary == nil {
		if len(c.entries) >= c.maxItems {
			c.evictExpiredLocked(time.Now())
		}
		primary = &CapturedPayload{
			CreatedAt: time.Now(),
		}
	}
	for _, k := range keys {
		c.entries[k] = primary
		appendUniqueKey(&primary.Keys, k)
	}
	return primary
}

func appendUniqueKey(dst *[]string, key string) {
	if key == "" {
		return
	}
	for _, existing := range *dst {
		if existing == key {
			return
		}
	}
	*dst = append(*dst, key)
}

func mergePayloadsLocked(dst, src *CapturedPayload) {
	if dst == nil || src == nil || dst == src {
		return
	}
	if dst.SourceFormat == "" && src.SourceFormat != "" {
		dst.SourceFormat = src.SourceFormat
	}
	if dst.RequestedModel == "" && src.RequestedModel != "" {
		dst.RequestedModel = src.RequestedModel
	}
	if (dst.Protocol == "" || dst.Protocol == parser.ProtocolOther) && src.Protocol != "" && src.Protocol != parser.ProtocolOther {
		dst.Protocol = src.Protocol
	}
	if src.IsStream {
		dst.IsStream = true
	}
	if len(dst.RequestHeaders) == 0 && len(src.RequestHeaders) > 0 {
		dst.RequestHeaders = src.RequestHeaders.Clone()
	}
	if len(dst.RequestBody) == 0 && len(src.RequestBody) > 0 {
		dst.RequestBody = append([]byte(nil), src.RequestBody...)
	}
	if dst.StatusCode == 0 && src.StatusCode > 0 {
		dst.StatusCode = src.StatusCode
	}
	if len(dst.ResponseHeaders) == 0 && len(src.ResponseHeaders) > 0 {
		dst.ResponseHeaders = src.ResponseHeaders.Clone()
	}
	if dst.ResponseBuf.Len() == 0 && src.ResponseBuf.Len() > 0 {
		dst.ResponseBuf.Write(src.ResponseBuf.Bytes())
		dst.RespTruncated = src.RespTruncated
	}
	if dst.StreamParser == nil && src.StreamParser != nil {
		dst.StreamParser = src.StreamParser
	}
	if dst.LineBuf.Len() == 0 && src.LineBuf.Len() > 0 {
		dst.LineBuf.Write(src.LineBuf.Bytes())
		dst.SkipStreamLine = src.SkipStreamLine
	}
	if dst.LogID == 0 && src.LogID > 0 {
		dst.LogID = src.LogID
	}
	if src.Completed {
		dst.Completed = true
	}
}

func (c *PayloadCache) deletePayloadLocked(p *CapturedPayload) {
	if p == nil {
		return
	}
	for _, k := range p.Keys {
		if c.entries[k] == p {
			delete(c.entries, k)
		}
	}
}

func (c *PayloadCache) evictExpiredLocked(now time.Time) {
	cutoff := now.Add(-c.ttl)
	for _, v := range c.entries {
		if v != nil && v.CreatedAt.Before(cutoff) {
			c.deletePayloadLocked(v)
		}
	}
	for len(c.entries) >= c.maxItems {
		for k, v := range c.entries {
			if v != nil {
				c.deletePayloadLocked(v)
			} else {
				delete(c.entries, k)
			}
			break
		}
	}
}

// RecordRequest stores request headers and body if not already captured from before-auth.
func (c *PayloadCache) RecordRequest(req RequestInterceptRequest, isBefore bool) {
	keys := correlationKeys(req.TraceID, req.RequestID, req.Metadata)
	if len(keys) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	p := c.getOrCreateMultiLocked(keys)
	if req.SourceFormat != "" && p.SourceFormat == "" {
		p.SourceFormat = req.SourceFormat
	}
	if req.RequestedModel != "" && p.RequestedModel == "" {
		p.RequestedModel = req.RequestedModel
	} else if req.Model != "" && p.RequestedModel == "" {
		p.RequestedModel = req.Model
	}
	if req.Stream {
		p.IsStream = true
	}
	if p.Protocol == "" || p.Protocol == parser.ProtocolOther {
		p.Protocol = protocolFromFormat(p.SourceFormat)
	}
	if isBefore || len(p.RequestBody) == 0 {
		if req.Headers != nil {
			p.RequestHeaders = req.Headers.Clone()
		}
		if len(req.Body) > 0 {
			p.RequestBody = cloneBounded(req.Body, c.maxBytes)
		}
	}
}

func (c *PayloadCache) findByRequestBodyLocked(reqBody []byte) *CapturedPayload {
	if len(reqBody) == 0 {
		return nil
	}
	target := cloneBounded(reqBody, c.maxBytes)
	seen := make(map[*CapturedPayload]struct{}, len(c.entries))
	var best *CapturedPayload
	for _, p := range c.entries {
		if p == nil {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		if p.ResponseBuf.Len() > 0 || len(p.RequestBody) == 0 {
			continue
		}
		if bytes.Equal(p.RequestBody, target) || bytes.Equal(bytes.TrimSpace(p.RequestBody), bytes.TrimSpace(target)) {
			if best == nil || p.CreatedAt.After(best.CreatedAt) {
				best = p
			}
		}
	}
	return best
}

func (c *PayloadCache) findSinglePendingLocked(model string) *CapturedPayload {
	cutoff := time.Now().Add(-5 * time.Minute)
	recentCutoff := time.Now().Add(-2 * time.Minute)
	seen := make(map[*CapturedPayload]struct{}, len(c.entries))
	var allPending []*CapturedPayload
	var modelPending []*CapturedPayload
	for _, p := range c.entries {
		if p == nil {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		if p.ResponseBuf.Len() > 0 || p.CreatedAt.Before(cutoff) {
			continue
		}
		allPending = append(allPending, p)
		if model != "" && strings.EqualFold(p.RequestedModel, model) {
			modelPending = append(modelPending, p)
		}
	}
	pickBest := func(list []*CapturedPayload) *CapturedPayload {
		if len(list) == 0 {
			return nil
		}
		if len(list) == 1 {
			return list[0]
		}
		var uncompleted []*CapturedPayload
		for _, p := range list {
			if !p.Completed {
				uncompleted = append(uncompleted, p)
			}
		}
		if len(uncompleted) == 1 {
			return uncompleted[0]
		}
		candidates := uncompleted
		if len(candidates) == 0 {
			candidates = list
		}
		var newest *CapturedPayload
		for _, p := range candidates {
			if p.CreatedAt.After(recentCutoff) && (newest == nil || p.CreatedAt.After(newest.CreatedAt)) {
				newest = p
			}
		}
		return newest
	}
	if model != "" {
		if m := pickBest(modelPending); m != nil {
			return m
		}
	}
	if len(allPending) == 1 {
		return allPending[0]
	}
	var uncompletedAll []*CapturedPayload
	for _, p := range allPending {
		if !p.Completed {
			uncompletedAll = append(uncompletedAll, p)
		}
	}
	if len(uncompletedAll) == 1 {
		return uncompletedAll[0]
	}
	return nil
}

// RecordResponse captures a non-streaming response and returns a snapshot if LogID is already attached.
func (c *PayloadCache) RecordResponse(resp ResponseInterceptRequest) (int64, *CapturedPayload, parser.ParsedResponse) {
	keys := correlationKeys(resp.TraceID, resp.RequestID, resp.Metadata)
	reqBody := resp.OriginalRequest
	if len(reqBody) == 0 {
		reqBody = resp.RequestBody
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	var p *CapturedPayload
	matchSource := "none"
	for _, k := range keys {
		if entry, ok := c.entries[k]; ok && entry != nil {
			if entry.Completed && entry.ResponseBuf.Len() > 0 {
				continue
			}
			p = entry
			matchSource = "key"
			break
		}
	}
	// If key matched an entry without RequestBody/LogID (e.g. split between intercept_before and executor),
	// also check if a matching pending entry exists by body or single-pending and merge them.
	if p != nil && len(p.RequestBody) == 0 && p.LogID == 0 {
		if other := c.findByRequestBodyLocked(reqBody); other != nil && other != p {
			mergePayloadsLocked(other, p)
			for _, pk := range p.Keys {
				c.entries[pk] = other
				appendUniqueKey(&other.Keys, pk)
			}
			p = other
			matchSource = "key+body"
		} else if other := c.findSinglePendingLocked(resp.Model); other != nil && other != p {
			mergePayloadsLocked(other, p)
			for _, pk := range p.Keys {
				c.entries[pk] = other
				appendUniqueKey(&other.Keys, pk)
			}
			p = other
			matchSource = "key+pending"
		}
	}
	if p == nil {
		if p = c.findByRequestBodyLocked(reqBody); p != nil {
			matchSource = "body"
		}
	}
	if p == nil {
		if p = c.findSinglePendingLocked(resp.Model); p != nil {
			matchSource = "pending"
		}
	}
	if p != nil && len(keys) > 0 {
		for _, k := range keys {
			if existing, ok := c.entries[k]; ok && existing != nil && existing != p && !(existing.Completed && existing.ResponseBuf.Len() > 0) {
				mergePayloadsLocked(p, existing)
				for _, ek := range existing.Keys {
					c.entries[ek] = p
					appendUniqueKey(&p.Keys, ek)
				}
			}
			c.entries[k] = p
			appendUniqueKey(&p.Keys, k)
		}
	}
	if p == nil && len(keys) > 0 {
		p = c.getOrCreateMultiLocked(keys)
		matchSource = "new"
	}
	body := resp.Body
	if len(body) == 0 {
		body = resp.Payload
	}
	if p == nil {
		log.Printf("[cpa-coding] RecordResponse unmatched: keys=%v model=%q reqBodyLen=%d respBodyLen=%d cacheEntries=%d", keys, resp.Model, len(reqBody), len(body), len(c.entries))
		return 0, nil, parser.ParsedResponse{}
	}
	if resp.Kind != "" && resp.Kind != "execution" && p.ResponseBuf.Len() > 0 {
		return 0, nil, parser.ParsedResponse{}
	}
	if resp.SourceFormat != "" && p.SourceFormat == "" {
		p.SourceFormat = resp.SourceFormat
	}
	if p.Protocol == "" || p.Protocol == parser.ProtocolOther {
		p.Protocol = protocolFromFormat(p.SourceFormat)
	}
	if resp.StatusCode > 0 {
		p.StatusCode = resp.StatusCode
	}
	if resp.ResponseHeaders != nil {
		p.ResponseHeaders = resp.ResponseHeaders.Clone()
	}
	if len(p.RequestBody) == 0 && len(resp.OriginalRequest) > 0 {
		p.RequestBody = cloneBounded(resp.OriginalRequest, c.maxBytes)
	}
	if len(p.RequestBody) == 0 && len(resp.RequestBody) > 0 {
		p.RequestBody = cloneBounded(resp.RequestBody, c.maxBytes)
	}
	if p.RequestHeaders == nil && resp.RequestHeaders != nil {
		p.RequestHeaders = resp.RequestHeaders.Clone()
	}
	if len(body) > 0 {
		p.ResponseBuf.Reset()
		p.RespTruncated = appendBounded(&p.ResponseBuf, body, c.maxBytes)
	}

	if matchSource != "key" {
		log.Printf("[cpa-coding] RecordResponse matched=%s model=%q keys=%v logID=%d completed=%v reqLen=%d respLen=%d", matchSource, resp.Model, keys, p.LogID, p.Completed, len(reqBody), len(body))
	}

	if p.LogID > 0 {
		parsed := finalizeCapturedLocked(p, c.maxBytes)
		cp := cloneCapturedSnapshot(p, p.LogID)
		logID := p.LogID
		if p.Completed && p.ResponseBuf.Len() > 0 {
			c.deletePayloadLocked(p)
		}
		return logID, cp, parsed
	}
	return 0, nil, parser.ParsedResponse{}
}

// RecordFallbackStream captures streaming chunks when response.intercept_stream_chunk did not run (e.g., combo executor).
func (c *PayloadCache) RecordFallbackStream(
	traceID, requestID string,
	meta map[string]any,
	sourceFormat string,
	reqBody []byte,
	respHeaders http.Header,
	chunks [][]byte,
) (int64, *CapturedPayload, parser.ParsedResponse) {
	keys := correlationKeys(traceID, requestID, meta)
	c.mu.Lock()
	defer c.mu.Unlock()

	var p *CapturedPayload
	for _, k := range keys {
		if entry, ok := c.entries[k]; ok && entry != nil {
			p = entry
			break
		}
	}
	if p == nil {
		p = c.findByRequestBodyLocked(reqBody)
	}
	if p == nil {
		p = c.findSinglePendingLocked("")
	}
	if p != nil && len(keys) > 0 {
		for _, k := range keys {
			c.entries[k] = p
			appendUniqueKey(&p.Keys, k)
		}
	}
	if p == nil && len(keys) > 0 {
		p = c.getOrCreateMultiLocked(keys)
	}
	if p == nil || p.ResponseBuf.Len() > 0 {
		return 0, nil, parser.ParsedResponse{}
	}

	p.IsStream = true
	if sourceFormat != "" && p.SourceFormat == "" {
		p.SourceFormat = sourceFormat
	}
	if p.Protocol == "" || p.Protocol == parser.ProtocolOther {
		p.Protocol = protocolFromFormat(p.SourceFormat)
	}
	if respHeaders != nil && len(p.ResponseHeaders) == 0 {
		p.ResponseHeaders = respHeaders.Clone()
	}
	if p.StatusCode == 0 {
		p.StatusCode = http.StatusOK
	}
	if p.StreamParser == nil {
		p.StreamParser = parser.NewBoundedStreamParser(p.Protocol, c.maxBytes)
	}
	for _, ch := range chunks {
		if len(ch) == 0 {
			continue
		}
		if appendBounded(&p.ResponseBuf, ch, c.maxBytes) {
			p.RespTruncated = true
		}
		if ch[len(ch)-1] != '\n' {
			_ = appendBounded(&p.ResponseBuf, []byte("\n"), c.maxBytes)
		}
		c.feedStreamChunk(p, ch)
	}

	if p.LogID > 0 {
		parsed := finalizeCapturedLocked(p, c.maxBytes)
		cp := cloneCapturedSnapshot(p, p.LogID)
		logID := p.LogID
		if p.Completed && p.ResponseBuf.Len() > 0 {
			c.deletePayloadLocked(p)
		}
		return logID, cp, parsed
	}
	return 0, nil, parser.ParsedResponse{}
}

// RecordStreamChunk captures streaming headers (ChunkIndex < 0) and payload chunks (ChunkIndex >= 0).
func (c *PayloadCache) RecordStreamChunk(chunk StreamChunkInterceptRequest) {
	keys := correlationKeys(chunk.TraceID, chunk.RequestID, chunk.Metadata)
	if len(keys) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	p := c.getOrCreateMultiLocked(keys)
	p.IsStream = true
	if chunk.SourceFormat != "" && p.SourceFormat == "" {
		p.SourceFormat = chunk.SourceFormat
	}
	if p.Protocol == "" || p.Protocol == parser.ProtocolOther {
		p.Protocol = protocolFromFormat(p.SourceFormat)
	}
	if p.StreamParser == nil {
		p.StreamParser = parser.NewBoundedStreamParser(p.Protocol, c.maxBytes)
	}
	if chunk.ChunkIndex < 0 {
		if chunk.ResponseHeaders != nil {
			p.ResponseHeaders = chunk.ResponseHeaders.Clone()
		}
		if len(p.RequestBody) == 0 && len(chunk.OriginalRequest) > 0 {
			p.RequestBody = cloneBounded(chunk.OriginalRequest, c.maxBytes)
		}
		if p.RequestHeaders == nil && chunk.RequestHeaders != nil {
			p.RequestHeaders = chunk.RequestHeaders.Clone()
		}
		if p.StatusCode == 0 {
			p.StatusCode = http.StatusOK
		}
		return
	}

	if len(chunk.Body) > 0 {
		if appendBounded(&p.ResponseBuf, chunk.Body, c.maxBytes) {
			p.RespTruncated = true
		}
		if chunk.Body[len(chunk.Body)-1] != '\n' {
			_ = appendBounded(&p.ResponseBuf, []byte("\n"), c.maxBytes)
		}
		c.feedStreamChunk(p, chunk.Body)
	}
}

func (c *PayloadCache) feedStreamChunk(p *CapturedPayload, chunk []byte) {
	if !p.SkipStreamLine && p.LineBuf.Len() == 0 && len(chunk) <= c.maxBytes &&
		!bytes.ContainsRune(chunk, '\n') && bytes.HasPrefix(bytes.TrimSpace(chunk), []byte("{")) && json.Valid(chunk) {
		p.StreamParser.FeedLine(chunk)
		return
	}
	for len(chunk) > 0 {
		line, tail, complete := bytes.Cut(chunk, []byte("\n"))
		if !p.SkipStreamLine {
			p.SkipStreamLine = appendBounded(&p.LineBuf, line, c.maxBytes)
		}
		if !complete {
			return
		}
		if !p.SkipStreamLine {
			p.StreamParser.FeedLine(p.LineBuf.Bytes())
		}
		p.LineBuf.Reset()
		p.SkipStreamLine = false
		chunk = tail
	}
}

func finalizeCapturedLocked(p *CapturedPayload, maxBytes int) parser.ParsedResponse {
	if p == nil {
		return parser.ParsedResponse{}
	}
	rawResp := p.ResponseBuf.Bytes()
	if !p.IsStream && p.ResponseHeaders != nil && strings.Contains(strings.ToLower(p.ResponseHeaders.Get("Content-Encoding")), "gzip") {
		if gunzipped, err := gunzipBytes(rawResp, maxBytes); err == nil {
			rawResp = gunzipped
		}
	}

	if p.StreamParser != nil {
		if !p.SkipStreamLine && p.LineBuf.Len() > 0 {
			p.StreamParser.FeedLine(p.LineBuf.Bytes())
			p.LineBuf.Reset()
		}
		return p.StreamParser.Finish()
	}
	if len(rawResp) > 0 {
		return parser.ParseNonStreaming(p.Protocol, rawResp)
	}
	return parser.ParsedResponse{}
}

func cloneCapturedSnapshot(p *CapturedPayload, logID int64) *CapturedPayload {
	if p == nil {
		return nil
	}
	cp := &CapturedPayload{
		CreatedAt:       p.CreatedAt,
		LogID:           logID,
		Completed:       p.Completed,
		SourceFormat:    p.SourceFormat,
		RequestedModel:  p.RequestedModel,
		Protocol:        p.Protocol,
		IsStream:        p.IsStream,
		RequestHeaders:  p.RequestHeaders.Clone(),
		RequestBody:     append([]byte(nil), p.RequestBody...),
		StatusCode:      p.StatusCode,
		ResponseHeaders: p.ResponseHeaders.Clone(),
		RespTruncated:   p.RespTruncated,
	}
	cp.ResponseBuf.Write(p.ResponseBuf.Bytes())
	return cp
}

// Snapshot reads the current captured payload for key without deleting it.
func (c *PayloadCache) Snapshot(key string) (*CapturedPayload, parser.ParsedResponse) {
	if key == "" {
		return nil, parser.ParsedResponse{}
	}
	return c.SnapshotAny([]string{key})
}

// SnapshotAny reads the current captured payload matching any key in keys without deleting it.
func (c *PayloadCache) SnapshotAny(keys []string) (*CapturedPayload, parser.ParsedResponse) {
	if len(keys) == 0 {
		return nil, parser.ParsedResponse{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, key := range keys {
		p, ok := c.entries[key]
		if !ok || p == nil {
			continue
		}
		parsed := finalizeCapturedLocked(p, c.maxBytes)
		return cloneCapturedSnapshot(p, p.LogID), parsed
	}
	return nil, parser.ParsedResponse{}
}

// SnapshotForUsage reads the captured payload for usage.handle and, if its ResponseBuf is empty,
// merges any unattached response-bearing sibling entry matching the request body or recent single candidate.
func (c *PayloadCache) SnapshotForUsage(keys []string, model string) (*CapturedPayload, parser.ParsedResponse) {
	if len(keys) == 0 {
		return nil, parser.ParsedResponse{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var p *CapturedPayload
	for _, key := range keys {
		entry, ok := c.entries[key]
		if !ok || entry == nil {
			continue
		}
		if p == nil {
			p = entry
		} else if entry != p {
			mergePayloadsLocked(p, entry)
			for _, ek := range entry.Keys {
				c.entries[ek] = p
				appendUniqueKey(&p.Keys, ek)
			}
		}
	}
	if p == nil {
		return nil, parser.ParsedResponse{}
	}
	if p.ResponseBuf.Len() == 0 {
		cutoff := time.Now().Add(-2 * time.Minute)
		seen := make(map[*CapturedPayload]struct{}, len(c.entries))
		var bodyMatch *CapturedPayload
		var recentCandidates []*CapturedPayload
		for _, other := range c.entries {
			if other == nil || other == p {
				continue
			}
			if _, ok := seen[other]; ok {
				continue
			}
			seen[other] = struct{}{}
			if other.LogID != 0 || other.ResponseBuf.Len() == 0 || other.CreatedAt.Before(cutoff) {
				continue
			}
			if len(p.RequestBody) > 0 && len(other.RequestBody) > 0 &&
				(bytes.Equal(p.RequestBody, other.RequestBody) || bytes.Equal(bytes.TrimSpace(p.RequestBody), bytes.TrimSpace(other.RequestBody))) {
				bodyMatch = other
				break
			}
			recentCandidates = append(recentCandidates, other)
		}
		target := bodyMatch
		if target == nil && len(recentCandidates) == 1 {
			target = recentCandidates[0]
		}
		if target != nil {
			mergePayloadsLocked(p, target)
			for _, tk := range target.Keys {
				c.entries[tk] = p
				appendUniqueKey(&p.Keys, tk)
			}
			log.Printf("[cpa-coding] SnapshotForUsage merged sibling response model=%q respLen=%d", model, p.ResponseBuf.Len())
		}
	}
	parsed := finalizeCapturedLocked(p, c.maxBytes)
	return cloneCapturedSnapshot(p, p.LogID), parsed
}

// DebugSummary returns a compact summary of current cache entries without logging payload contents.
func (c *PayloadCache) DebugSummary() string {
	if c == nil {
		return "nil"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := make(map[*CapturedPayload]struct{}, len(c.entries))
	parts := make([]string, 0, len(c.entries))
	for _, p := range c.entries {
		if p == nil {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		parts = append(parts, fmt.Sprintf("{ptr=%p keys=%v req=%d resp=%d logID=%d done=%v model=%q}", p, p.Keys, len(p.RequestBody), p.ResponseBuf.Len(), p.LogID, p.Completed, p.RequestedModel))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// AttachLogID links an inserted DB row ID to the in-flight cache entry.
// If request.complete has already fired, it cleans up the entry immediately.
func (c *PayloadCache) AttachLogID(key string, logID int64) {
	if key == "" || logID <= 0 {
		return
	}
	_, _ = c.AttachLogIDAny([]string{key}, logID)
}

// AttachLogIDAny links an inserted DB row ID to the in-flight cache entry matching any key,
// returns a snapshot if ResponseBuf is already populated (e.g. written during st.InsertRequest),
// and cleans up all aliases if request.complete has already fired.
func (c *PayloadCache) AttachLogIDAny(keys []string, logID int64) (*CapturedPayload, parser.ParsedResponse) {
	if len(keys) == 0 || logID <= 0 {
		return nil, parser.ParsedResponse{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, key := range keys {
		p, ok := c.entries[key]
		if !ok || p == nil {
			continue
		}
		p.LogID = logID
		var cp *CapturedPayload
		var parsed parser.ParsedResponse
		if p.ResponseBuf.Len() > 0 {
			parsed = finalizeCapturedLocked(p, c.maxBytes)
			cp = cloneCapturedSnapshot(p, logID)
		}
		if p.Completed && p.ResponseBuf.Len() > 0 {
			c.deletePayloadLocked(p)
		}
		return cp, parsed
	}
	return nil, parser.ParsedResponse{}
}

// Complete marks a request as finished (called from request.complete), deletes the cache entry
// if AttachLogID already ran, and returns the final snapshot + logID so trailing chunks can be flushed.
func (c *PayloadCache) Complete(traceID, requestID string, meta map[string]any) (int64, *CapturedPayload, parser.ParsedResponse) {
	keys := correlationKeys(traceID, requestID, meta)
	if len(keys) == 0 {
		return 0, nil, parser.ParsedResponse{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	var p *CapturedPayload
	for _, k := range keys {
		if entry, ok := c.entries[k]; ok && entry != nil {
			p = entry
			break
		}
	}
	if p == nil {
		return 0, nil, parser.ParsedResponse{}
	}
	p.Completed = true
	parsed := finalizeCapturedLocked(p, c.maxBytes)
	logID := p.LogID
	var cp *CapturedPayload
	if logID > 0 {
		cp = cloneCapturedSnapshot(p, logID)
		if p.ResponseBuf.Len() > 0 {
			c.deletePayloadLocked(p)
		}
	}
	return logID, cp, parsed
}

func protocolFromFormat(format string) parser.Protocol {
	f := strings.ToLower(strings.TrimSpace(format))
	switch {
	case strings.Contains(f, "claude") || strings.Contains(f, "anthropic"):
		return parser.ProtocolAnthropic
	case strings.Contains(f, "openai-response") || strings.Contains(f, "responses"):
		return parser.ProtocolOpenAIResponses
	case strings.Contains(f, "openai") || strings.Contains(f, "codex"):
		return parser.ProtocolOpenAIChat
	case strings.Contains(f, "gemini") || strings.Contains(f, "antigravity"):
		return parser.ProtocolGemini
	default:
		return parser.ProtocolOther
	}
}

func protocolPath(p parser.Protocol) string {
	switch p {
	case parser.ProtocolAnthropic:
		return "/v1/messages"
	case parser.ProtocolOpenAIResponses:
		return "/v1/responses"
	case parser.ProtocolOpenAIChat:
		return "/v1/chat/completions"
	case parser.ProtocolGemini:
		return "/v1beta/models:generateContent"
	default:
		return "/v1/chat/completions"
	}
}

func cloneBounded(b []byte, limit int) []byte {
	if len(b) > limit {
		return append([]byte(nil), b[:limit]...)
	}
	return append([]byte(nil), b...)
}

func appendBounded(buf *bytes.Buffer, chunk []byte, limit int) bool {
	if buf.Len() >= limit {
		return true
	}
	rem := limit - buf.Len()
	if len(chunk) <= rem {
		buf.Write(chunk)
		return false
	}
	buf.Write(chunk[:rem])
	return true
}

func gunzipBytes(b []byte, limit int) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	body, err := io.ReadAll(io.LimitReader(gr, int64(limit)+1))
	if len(body) > limit {
		return nil, fmt.Errorf("decompressed response exceeds capture limit")
	}
	return body, err
}

func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "***"
	}
	if len(s) <= 14 {
		return s[:3] + "..." + s[len(s)-3:]
	}
	return s[:7] + "..." + s[len(s)-4:]
}

func serializeHeaders(h http.Header, redact bool) string {
	if len(h) == 0 {
		return "{}"
	}
	m := make(map[string]string, len(h))
	for k, vv := range h {
		val := strings.Join(vv, ", ")
		if redact {
			lk := strings.ToLower(k)
			if lk == "authorization" || lk == "x-api-key" || lk == "x-goog-api-key" || lk == "proxy-authorization" || lk == "cookie" || lk == "set-cookie" {
				if lk == "authorization" && strings.HasPrefix(strings.ToLower(val), "bearer ") {
					val = "Bearer " + maskSecret(strings.TrimSpace(val[7:]))
				} else {
					val = maskSecret(val)
				}
			}
		}
		m[k] = val
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}
