package store

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"cpadashboard/internal/pricing"
)

func TestStoreCRUDAndAggregations(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Seeded pricing should exist
	catalog, err := st.ListPricing(ctx)
	if err != nil {
		t.Fatalf("ListPricing: %v", err)
	}
	if len(catalog) == 0 {
		t.Fatal("expected default pricing rows to be seeded")
	}

	now := time.Now().UTC()
	logs := []*RequestLog{
		{
			CreatedAt:        now.Add(-30 * time.Minute).Format(time.RFC3339Nano),
			Method:           "POST",
			Path:             "/v1/messages",
			Protocol:         "anthropic",
			Provider:         "claude",
			Model:            "claude-sonnet-4-6",
			APIKeyMasked:     "sk-ant-...1234",
			StatusCode:       200,
			IsStream:         true,
			LatencyMs:        1200,
			TTFTMs:           300,
			InputTokens:      1000,
			OutputTokens:     500,
			CacheReadTokens:  4000,
			CacheWriteTokens: 200,
			TotalTokens:      5700,
			CostUSD:          0.02,
			CacheSavingsUSD:  0.01,
			RequestHeaders:   `{"content-type":"application/json"}`,
			RequestBody:      `{"model":"claude-sonnet-4-6"}`,
			ResponseHeaders:  `{"content-type":"text/event-stream"}`,
			ResponseBody:     `data: {}`,
			ResponseText:     "Hello world",
		},
		{
			CreatedAt:       now.Add(-10 * time.Minute).Format(time.RFC3339Nano),
			Method:          "POST",
			Path:            "/v1/chat/completions",
			Protocol:        "openai-chat",
			Provider:        "codex",
			Model:           "gpt-4o",
			APIKeyMasked:    "sk-...9999",
			StatusCode:      500,
			IsStream:        false,
			LatencyMs:       400,
			TTFTMs:          400,
			InputTokens:     200,
			OutputTokens:    0,
			TotalTokens:     200,
			CostUSD:         0.0005,
			RequestHeaders:  `{}`,
			RequestBody:     `{}`,
			ResponseHeaders: `{}`,
			ResponseBody:    `{"error":"upstream failed"}`,
			ErrorMessage:    "upstream failed",
		},
	}

	for _, l := range logs {
		if _, err := st.InsertRequest(ctx, l); err != nil {
			t.Fatalf("InsertRequest: %v", err)
		}
	}

	// QueryRequests with filters
	items, total, err := st.QueryRequests(ctx, QueryFilter{Limit: 10})
	if err != nil {
		t.Fatalf("QueryRequests: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total=%d len=%d, want 2", total, len(items))
	}
	// Ordered newest first
	if items[0].Model != "gpt-4o" {
		t.Fatalf("first item model = %q, want gpt-4o", items[0].Model)
	}

	errItems, errTotal, err := st.QueryRequests(ctx, QueryFilter{StatusGroup: "5xx"})
	if err != nil || errTotal != 1 || len(errItems) != 1 {
		t.Fatalf("5xx filter: total=%d len=%d err=%v", errTotal, len(errItems), err)
	}

	provItems, provTotal, err := st.QueryRequests(ctx, QueryFilter{Provider: "claude"})
	if err != nil || provTotal != 1 || len(provItems) != 1 || provItems[0].Provider != "claude" {
		t.Fatalf("provider filter: total=%d len=%d err=%v", provTotal, len(provItems), err)
	}

	// GetRequestByID
	detail, err := st.GetRequestByID(ctx, logs[0].ID)
	if err != nil || detail == nil {
		t.Fatalf("GetRequestByID: %v", err)
	}
	if detail.ResponseText != "Hello world" {
		t.Fatalf("ResponseText = %q, want Hello world", detail.ResponseText)
	}

	// OverviewStats
	stats, err := st.GetOverviewStats(ctx, now.Add(-1*time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("GetOverviewStats: %v", err)
	}
	if stats.TotalRequests != 2 || stats.ErrorCount != 1 {
		t.Fatalf("stats requests=%d errors=%d", stats.TotalRequests, stats.ErrorCount)
	}
	if stats.TotalCacheReadTokens != 4000 {
		t.Fatalf("cache_read=%d, want 4000", stats.TotalCacheReadTokens)
	}
	// CacheHitRate = 4000 / (1000 + 200 + 4000 + 200) = 4000 / 5400
	wantHit := 4000.0 / 5400.0
	if math.Abs(stats.CacheHitRate-wantHit) > 1e-6 {
		t.Fatalf("CacheHitRate = %v, want %v", stats.CacheHitRate, wantHit)
	}

	// TimeSeries
	ts, err := st.GetTimeSeries(ctx, now.Add(-1*time.Hour), now.Add(time.Minute), "hour")
	if err != nil {
		t.Fatalf("GetTimeSeries: %v", err)
	}
	if len(ts) == 0 {
		t.Fatal("expected non-empty time series")
	}

	// ModelBreakdown
	mb, err := st.GetModelBreakdown(ctx, now.Add(-1*time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("GetModelBreakdown: %v", err)
	}
	if len(mb) != 2 || mb[0].Model != "claude-sonnet-4-6" {
		t.Fatalf("unexpected breakdown: %+v", mb)
	}

	// ProviderBreakdown
	pb, err := st.GetProviderBreakdown(ctx, now.Add(-1*time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("GetProviderBreakdown: %v", err)
	}
	if len(pb) != 2 || pb[0].Provider != "claude" || pb[0].ModelsCount != 1 || pb[0].Requests != 1 {
		t.Fatalf("unexpected provider breakdown: %+v", pb)
	}

	// UpsertPricing + RecalculateCosts
	err = st.UpsertPricing(ctx, pricing.ModelPricing{
		ModelPattern:    "claude-sonnet-4-6",
		DisplayName:     "Claude Sonnet 4.6 Custom",
		Provider:        "anthropic",
		InputPer1M:      10.0,
		OutputPer1M:     20.0,
		CacheReadPer1M:  1.0,
		CacheWritePer1M: 5.0,
	})
	if err != nil {
		t.Fatalf("UpsertPricing: %v", err)
	}
	updated, err := st.RecalculateCosts(ctx)
	if err != nil || updated != 2 {
		t.Fatalf("RecalculateCosts updated=%d err=%v", updated, err)
	}
	reloaded, _ := st.GetRequestByID(ctx, logs[0].ID)
	wantNewCost := (1000*10.0 + 500*20.0 + 4000*1.0 + 200*5.0) / 1_000_000.0
	if math.Abs(reloaded.CostUSD-wantNewCost) > 1e-9 {
		t.Fatalf("recalculated cost = %v, want %v", reloaded.CostUSD, wantNewCost)
	}

	// SyncModelsDevPricing should preserve 'custom' rule for claude-sonnet-4-6 while inserting new models
	synced, err := st.SyncModelsDevPricing(ctx, []pricing.ModelPricing{
		{ModelPattern: "claude-sonnet-4-6", DisplayName: "From ModelsDev", Provider: "anthropic", InputPer1M: 3.0, OutputPer1M: 15.0, UpdatedAt: now.Format(time.RFC3339)},
		{ModelPattern: "gpt-6.1-sol", DisplayName: "GPT 6.1 Sol", Provider: "openai", InputPer1M: 2.0, OutputPer1M: 8.0, UpdatedAt: now.Format(time.RFC3339)},
	})
	if err != nil || synced != 1 {
		t.Fatalf("SyncModelsDevPricing synced=%d err=%v (expected 1, preserving custom)", synced, err)
	}

	// Delete & Clear
	if err := st.DeleteRequest(ctx, logs[1].ID); err != nil {
		t.Fatalf("DeleteRequest: %v", err)
	}
	_, totalAfterDel, _ := st.QueryRequests(ctx, QueryFilter{})
	if totalAfterDel != 1 {
		t.Fatalf("total after delete = %d, want 1", totalAfterDel)
	}
	cleared, err := st.ClearRequests(ctx, nil)
	if err != nil || cleared != 1 {
		t.Fatalf("ClearRequests cleared=%d err=%v", cleared, err)
	}

	// ComboRoute CRUD + Seed
	if err := st.SeedComboRoutesFromConfig(ctx, []ComboRoute{{
		Name:            "cheepest",
		Description:     "Budget fallback chain",
		Strategy:        "weighted",
		Targets:         []ComboTarget{{Model: "gpt-6-luna", Weight: 70}, {Model: "deepseek-v4.1-flash", Weight: 30, Provider: "opencode-go"}},
		MaxAttempts:     3,
		RetryStatuses:   []int{403, 429, 500},
		CooldownSeconds: 45,
		Enabled:         true,
	}}); err != nil {
		t.Fatalf("SeedComboRoutesFromConfig: %v", err)
	}
	combos, err := st.ListComboRoutes(ctx)
	if err != nil || len(combos) != 1 || combos[0].Name != "cheepest" || combos[0].Strategy != "weighted" || combos[0].CooldownSeconds != 45 || len(combos[0].Targets) != 2 || combos[0].Targets[0].Weight != 70 {
		t.Fatalf("unexpected ListComboRoutes: %+v err=%v", combos, err)
	}
	gotCombo, err := st.GetComboRoute(ctx, "CHEEPEST")
	if err != nil || gotCombo == nil || gotCombo.MaxAttempts != 3 {
		t.Fatalf("unexpected GetComboRoute: %+v err=%v", gotCombo, err)
	}
	if err := st.DeleteComboRoute(ctx, "cheepest"); err != nil {
		t.Fatalf("DeleteComboRoute: %v", err)
	}
	combosAfter, _ := st.ListComboRoutes(ctx)
	if len(combosAfter) != 0 {
		t.Fatalf("expected 0 combos after delete, got %d", len(combosAfter))
	}

	// VisionConfig CRUD
	defVis, err := st.GetVisionConfig(ctx)
	if err != nil || defVis.Enabled {
		t.Fatalf("expected default disabled vision config, got %+v err=%v", defVis, err)
	}
	if err := st.SaveVisionConfig(ctx, VisionConfig{
		Enabled:      true,
		Strategy:     "least-cost",
		Targets:      []ComboTarget{{Model: "gpt-4o"}},
		BypassModels: []string{"claude-"},
	}); err != nil {
		t.Fatalf("SaveVisionConfig: %v", err)
	}
	savedVis, err := st.GetVisionConfig(ctx)
	if err != nil || !savedVis.Enabled || savedVis.Strategy != "least-cost" || len(savedVis.Targets) != 1 || len(savedVis.BypassModels) != 1 {
		t.Fatalf("unexpected GetVisionConfig: %+v err=%v", savedVis, err)
	}
}

func TestComboAliasesStayConsistentAfterRenameAndDelete(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "combos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	seed := ComboRoute{Name: "Budget", Enabled: true, Targets: []ComboTarget{{Model: "a"}}}
	if err := st.SeedComboRoutesFromConfig(ctx, []ComboRoute{seed}); err != nil {
		t.Fatal(err)
	}
	route := seed
	route.Name = "budget"
	if err := st.UpsertComboRoute(ctx, route); err != ErrComboNameTaken {
		t.Fatalf("case-only duplicate: %v", err)
	}
	if err := st.SaveComboRoute(ctx, seed.Name, route); err != nil {
		t.Fatalf("case-only rename: %v", err)
	}
	route.Name = "Economy"
	if err := st.SaveComboRoute(ctx, "budget", route); err != nil {
		t.Fatal(err)
	}
	if err := st.SeedComboRoutesFromConfig(ctx, []ComboRoute{seed, route}); err != nil {
		t.Fatal(err)
	}
	routes, err := st.ListComboRoutes(ctx)
	if err != nil || len(routes) != 1 || routes[0].Name != route.Name {
		t.Fatalf("after rename and seed: %+v, %v", routes, err)
	}
	if err := st.DeleteComboRoute(ctx, route.Name); err != nil {
		t.Fatal(err)
	}
	if err := st.SeedComboRoutesFromConfig(ctx, []ComboRoute{seed, route}); err != nil {
		t.Fatal(err)
	}
	routes, err = st.ListComboRoutes(ctx)
	if err != nil || len(routes) != 0 {
		t.Fatalf("after delete and seed: %+v, %v", routes, err)
	}
}
