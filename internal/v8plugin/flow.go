package v8plugin

import (
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxRecentFlows = 12
	staleFlowTTL   = 2 * time.Minute
)

// ActiveFlow represents an in-flight request currently traversing the proxy router.
type ActiveFlow struct {
	TraceID   string `json:"trace_id"`
	Model     string `json:"model"`
	Provider  string `json:"provider"`
	Protocol  string `json:"protocol"`
	StartedAt string `json:"started_at"`
	startedAt time.Time
}

// RecentFlow summarizes a recently completed request for the Live Router Flow ticker and animations.
type RecentFlow struct {
	Model       string  `json:"model"`
	Provider    string  `json:"provider"`
	Protocol    string  `json:"protocol"`
	StatusCode  int     `json:"status_code"`
	LatencyMs   int64   `json:"latency_ms"`
	TotalTokens int64   `json:"total_tokens"`
	CostUSD     float64 `json:"cost_usd"`
	IsStream    bool    `json:"is_stream"`
	Timestamp   string  `json:"timestamp"`
}

// RouterActivity exposes active in-flight requests and recent routed hops to the UI.
type RouterActivity struct {
	Active []ActiveFlow `json:"active"`
	Recent []RecentFlow `json:"recent"`
}

// FlowTracker maintains bounded thread-safe state of active and recent routing flows.
type FlowTracker struct {
	mu         sync.Mutex
	active     map[string]*ActiveFlow
	recent     []RecentFlow
	playground []playgroundAttempt
}

// NewFlowTracker initializes an empty FlowTracker.
func NewFlowTracker() *FlowTracker {
	return &FlowTracker{
		active: make(map[string]*ActiveFlow),
		recent: make([]RecentFlow, 0, maxRecentFlows),
	}
}

// Start records or updates an active in-flight request.
func (f *FlowTracker) Start(key, model, provider, protocol string) {
	if f == nil || strings.TrimSpace(key) == "" {
		return
	}
	now := time.Now().UTC()
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pruneLocked(now)
	cur, ok := f.active[key]
	if !ok {
		cur = &ActiveFlow{
			TraceID:   key,
			StartedAt: now.Format(time.RFC3339),
			startedAt: now,
		}
		f.active[key] = cur
	}
	if m := strings.TrimSpace(model); m != "" {
		cur.Model = m
	}
	if p := strings.TrimSpace(provider); p != "" {
		cur.Provider = p
	}
	if pr := strings.TrimSpace(protocol); pr != "" {
		cur.Protocol = pr
	}
}

// Complete removes an active request (and any alternate key) and prepends the completed hop to recent history.
func (f *FlowTracker) Complete(keys []string, rec RecentFlow) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, k := range keys {
		if strings.TrimSpace(k) != "" {
			delete(f.active, k)
		}
	}
	if rec.Timestamp == "" {
		rec.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	f.recent = append([]RecentFlow{rec}, f.recent...)
	if len(f.recent) > maxRecentFlows {
		f.recent = f.recent[:maxRecentFlows]
	}
}

// End removes an active flow without duplicating a completed entry (used on request.complete cleanup).
func (f *FlowTracker) End(keys ...string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, k := range keys {
		if strings.TrimSpace(k) != "" {
			delete(f.active, k)
		}
	}
}

// Snapshot returns a race-free copy of active and recent flows, with non-nil slices.
func (f *FlowTracker) Snapshot() RouterActivity {
	if f == nil {
		return RouterActivity{
			Active: []ActiveFlow{},
			Recent: []RecentFlow{},
		}
	}
	now := time.Now().UTC()
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pruneLocked(now)

	active := make([]ActiveFlow, 0, len(f.active))
	for _, a := range f.active {
		active = append(active, *a)
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].startedAt.After(active[j].startedAt)
	})

	recent := make([]RecentFlow, len(f.recent))
	copy(recent, f.recent)
	return RouterActivity{
		Active: active,
		Recent: recent,
	}
}

func (f *FlowTracker) pruneLocked(now time.Time) {
	cutoff := now.Add(-staleFlowTTL)
	for k, a := range f.active {
		if a.startedAt.Before(cutoff) {
			delete(f.active, k)
		}
	}
}

const playgroundRunHeader = "X-CPA-Playground-Run"

type playgroundAttempt struct {
	RunID     string `json:"-"`
	Model     string `json:"model"`
	Provider  string `json:"provider,omitempty"`
	Status    int    `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	Code      string `json:"code,omitempty"`
}

func validPlaygroundRun(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func playgroundRun(headers http.Header) (string, http.Header) {
	for key, values := range headers {
		if strings.EqualFold(key, playgroundRunHeader) {
			clean := headers.Clone()
			delete(clean, key)
			if len(values) == 1 && validPlaygroundRun(values[0]) {
				return values[0], clean
			}
			return "", clean
		}
	}
	return "", headers
}

func (f *FlowTracker) recordPlaygroundAttempt(id, model, provider string, started time.Time, status int, code string) {
	if f == nil || id == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	const limit = 128
	if len(f.playground) >= limit {
		copy(f.playground, f.playground[1:])
		f.playground = f.playground[:limit-1]
	}
	f.playground = append(f.playground, playgroundAttempt{
		RunID: id, Model: model, Provider: provider, Status: status, LatencyMS: time.Since(started).Milliseconds(), Code: code,
	})
}

func (f *FlowTracker) playgroundAttempts(id string) []playgroundAttempt {
	out := []playgroundAttempt{}
	if f == nil {
		return out
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, attempt := range f.playground {
		if attempt.RunID == id {
			out = append(out, attempt)
		}
	}
	return out
}
