package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCacheDiagnosticsComparesOnlyRequestsInSameSession(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	insert := func(row RequestLog) int64 {
		t.Helper()
		row.StatusCode = 200
		id, err := st.InsertRequest(ctx, &row)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	second := insert(RequestLog{
		CreatedAt: "2026-12-10T00:00:02Z", Model: "fallback", Provider: "provider-b", InputTokens: 2000,
		RequestHeaders: `{"Session_id":"private-session"}`,
		RequestBody:    `{"system":"updated private system","tools":[{"name":"test"}],"messages":[{"role":"tool","content":"` + strings.Repeat("a", 5000) + `"}]}`,
	})
	first := insert(RequestLog{
		CreatedAt: "2026-12-10T00:00:01Z", Model: "primary", Provider: "provider-a", InputTokens: 100, CacheReadTokens: 1500,
		RequestHeaders: `{"session_id":"private-session"}`,
		RequestBody:    `{"system":"private system","tools":[{"name":"read"}]}`,
	})
	unrelated := insert(RequestLog{
		CreatedAt: "2026-12-10T00:00:03Z", Model: "fallback", InputTokens: 2000,
		RequestHeaders: `{"session_id":"other-session"}`,
		RequestBody:    `{"system":"different"}`,
	})
	items, err := st.CacheDiagnostics(ctx)
	if err != nil || len(items) != 3 {
		t.Fatalf("CacheDiagnostics: %+v, %v", items, err)
	}
	if items[0].ID != unrelated || items[0].CacheDrop || items[0].PreviousID != 0 {
		t.Fatalf("unrelated session compared: %+v", items[0])
	}
	row := items[1]
	if row.ID != second || row.PreviousID != first || !row.CacheDrop || row.Session != items[2].Session ||
		row.SessionSource != "explicit" || row.ToolBytes < 5000 ||
		!slices.Equal(row.Signals, []string{"route_changed", "system_changed", "tools_changed", "tool_output_grew"}) {
		t.Fatalf("unexpected diagnostic: %+v", row)
	}
	data, err := json.Marshal(items)
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatalf("raw request metadata exposed: %s, %v", data, err)
	}
}
