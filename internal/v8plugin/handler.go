package v8plugin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"cpadashboard/internal/pricing"
	"cpadashboard/internal/store"
)

// APIBasePath is the Management API prefix under which CLIProxyAPI mounts this plugin's authenticated routes.
const APIBasePath = "/v0/management/plugins/cpa-coding"

// SyncStatus reports the latest models.dev pricing synchronization state.
type SyncStatus struct {
	PricingURL   string `json:"pricing_url"`
	LastSyncAt   string `json:"last_sync_at"`
	LastSyncErr  string `json:"last_sync_error"`
	SyncedModels int    `json:"synced_models"`
}

func managementRoutes() []ManagementRoute {
	return []ManagementRoute{
		{Method: http.MethodGet, Path: APIBasePath + "/health", Description: "Plugin health and models.dev sync status"},
		{Method: http.MethodGet, Path: APIBasePath + "/cache-diagnostics", Description: "Compare a request with the previous request in its session"},
		{Method: http.MethodGet, Path: APIBasePath + "/overview", Description: "Aggregated token, cache, cost, and latency telemetry"},
		{Method: http.MethodGet, Path: APIBasePath + "/requests", Description: "Paginated request logs with filters"},
		{Method: http.MethodGet, Path: APIBasePath + "/request", Description: "Single request/response detail by id"},
		{Method: http.MethodDelete, Path: APIBasePath + "/request", Description: "Delete single request log by id"},
		{Method: http.MethodDelete, Path: APIBasePath + "/requests", Description: "Clear stored request logs"},
		{Method: http.MethodGet, Path: APIBasePath + "/pricing", Description: "List model pricing catalog"},
		{Method: http.MethodPut, Path: APIBasePath + "/pricing", Description: "Create or update custom model pricing"},
		{Method: http.MethodDelete, Path: APIBasePath + "/pricing", Description: "Delete model pricing rule by pattern"},
		{Method: http.MethodPost, Path: APIBasePath + "/pricing/sync", Description: "Sync pricing catalog from models.dev and recalculate costs"},
		{Method: http.MethodPost, Path: APIBasePath + "/pricing/recalculate", Description: "Recalculate historical request costs"},
		{Method: http.MethodGet, Path: APIBasePath + "/playground", Description: "Get Playground routing attempts and model pricing"},
		{Method: http.MethodGet, Path: APIBasePath + "/models", Description: "List live available models from CLIProxyAPI credentials"},
		{Method: http.MethodGet, Path: APIBasePath + "/combos", Description: "List combo router fallback chains and target health"},
		{Method: http.MethodPost, Path: APIBasePath + "/combos", Description: "Create a combo without overwriting an existing alias"},
		{Method: http.MethodPut, Path: APIBasePath + "/combos", Description: "Create or update a combo router fallback chain"},
		{Method: http.MethodDelete, Path: APIBasePath + "/combos", Description: "Delete a combo router fallback chain by name"},
		{Method: http.MethodPost, Path: APIBasePath + "/combos/reset-cooldown", Description: "Reset active target cooldowns for a combo route"},
		{Method: http.MethodGet, Path: APIBasePath + "/vision", Description: "Get auto-vision routing config and target health"},
		{Method: http.MethodPut, Path: APIBasePath + "/vision", Description: "Save auto-vision routing config"},
	}
}

func (p *Instance) handleManagementLocked(req ManagementRequest) ManagementResponse {
	if !strings.HasPrefix(req.Path, APIBasePath+"/") {
		return htmlResponse(p.htmlContent)
	}
	if p.store == nil {
		return jsonError(http.StatusServiceUnavailable, "storage_unavailable", "dashboard SQLite storage is not initialized")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sub := strings.TrimPrefix(req.Path, APIBasePath)
	switch sub {
	case "/health":
		stats, err := p.store.GetOverviewStats(ctx, time.Time{}, time.Time{})
		if err != nil {
			return jsonError(http.StatusInternalServerError, "health_error", err.Error())
		}
		return jsonOK(map[string]any{
			"status":         "ok",
			"plugin_id":      "cpa-coding",
			"version":        Version,
			"mode":           "v8-plugin",
			"db_path":        p.cfg.DBPath,
			"dashboard_path": p.cfg.DashboardPath,
			"total_requests": stats.TotalRequests,
			"total_tokens":   stats.TotalTokens,
			"total_cost_usd": stats.TotalCostUSD,
			"pricing_sync":   p.syncStatusLocked(),
		})

	case "/overview":
		rangeParam := req.Query.Get("range")
		since, until, bucket := parseTimeRange(rangeParam)
		if cb := req.Query.Get("bucket"); cb != "" {
			bucket = cb
		}
		stats, err := p.store.GetOverviewStats(ctx, since, until)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "overview_error", err.Error())
		}
		series, err := p.store.GetTimeSeries(ctx, since, until, bucket)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "timeseries_error", err.Error())
		}
		breakdown, err := p.store.GetModelBreakdown(ctx, since, until)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "breakdown_error", err.Error())
		}
		providerBreakdown, err := p.store.GetProviderBreakdown(ctx, since, until)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "provider_breakdown_error", err.Error())
		}
		return jsonOK(map[string]any{
			"range":              rangeParam,
			"bucket":             bucket,
			"stats":              stats,
			"time_series":        series,
			"model_breakdown":    breakdown,
			"provider_breakdown": providerBreakdown,
			"router_activity":    p.flow.Snapshot(),
		})

	case "/cache-diagnostics":
		id, err := strconv.ParseInt(req.Query.Get("id"), 10, 64)
		if err != nil || id <= 0 {
			return jsonError(http.StatusBadRequest, "invalid_id", "valid id query param is required")
		}
		rows, err := p.store.CacheDiagnostics(ctx)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "cache_diagnostics_failed", err.Error())
		}
		for i := range rows {
			if rows[i].ID != id {
				continue
			}
			for j := i + 1; j < len(rows); j++ {
				if rows[j].ID == rows[i].PreviousID {
					return jsonOK(map[string]any{"current": rows[i], "previous": rows[j]})
				}
			}
			break
		}
		return jsonOK(map[string]any{})

	case "/requests":
		if req.Method == http.MethodDelete {
			var beforePtr *time.Time
			if daysStr := req.Query.Get("older_than_days"); daysStr != "" {
				days, err := strconv.Atoi(daysStr)
				if err != nil || days < 0 {
					return jsonError(http.StatusBadRequest, "invalid_param", "invalid older_than_days")
				}
				cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
				beforePtr = &cutoff
			}
			deleted, err := p.store.ClearRequests(ctx, beforePtr)
			if err != nil {
				return jsonError(http.StatusInternalServerError, "clear_failed", err.Error())
			}
			return jsonOK(map[string]any{"deleted": deleted})
		}

		limit, _ := strconv.Atoi(req.Query.Get("limit"))
		if limit <= 0 {
			limit = 50
		}
		offset, _ := strconv.Atoi(req.Query.Get("offset"))

		var sincePtr, untilPtr *time.Time
		if rangeParam := req.Query.Get("range"); rangeParam != "" && rangeParam != "all" {
			since, until, _ := parseTimeRange(rangeParam)
			sincePtr = &since
			untilPtr = &until
		}
		items, total, err := p.store.QueryRequests(ctx, store.QueryFilter{
			Query:       req.Query.Get("q"),
			Model:       req.Query.Get("model"),
			Provider:    req.Query.Get("provider"),
			Protocol:    req.Query.Get("protocol"),
			StatusGroup: req.Query.Get("status"),
			Since:       sincePtr,
			Until:       untilPtr,
			Limit:       limit,
			Offset:      offset,
		})
		if err != nil {
			return jsonError(http.StatusInternalServerError, "query_requests_failed", err.Error())
		}
		return jsonOK(map[string]any{
			"items":  items,
			"total":  total,
			"limit":  limit,
			"offset": offset,
		})

	case "/request":
		id, err := strconv.ParseInt(req.Query.Get("id"), 10, 64)
		if err != nil || id <= 0 {
			return jsonError(http.StatusBadRequest, "invalid_id", "valid id query param is required")
		}
		if req.Method == http.MethodDelete {
			if err := p.store.DeleteRequest(ctx, id); err != nil {
				return jsonError(http.StatusInternalServerError, "delete_failed", err.Error())
			}
			return jsonOK(map[string]any{"deleted": id})
		}
		item, err := p.store.GetRequestByID(ctx, id)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "get_request_failed", err.Error())
		}
		if item == nil {
			return jsonError(http.StatusNotFound, "not_found", "request log not found")
		}
		return jsonOK(item)

	case "/pricing":
		switch req.Method {
		case http.MethodGet:
			items, err := p.store.ListPricing(ctx)
			if err != nil {
				return jsonError(http.StatusInternalServerError, "list_pricing_failed", err.Error())
			}
			return jsonOK(map[string]any{"items": items, "sync": p.syncStatusLocked()})
		case http.MethodPut:
			var rule pricing.ModelPricing
			if err := json.Unmarshal(req.Body, &rule); err != nil {
				return jsonError(http.StatusBadRequest, "invalid_json", "invalid JSON payload")
			}
			if strings.TrimSpace(rule.ModelPattern) == "" {
				return jsonError(http.StatusBadRequest, "invalid_pattern", "model_pattern is required")
			}
			rule.Source = "custom"
			if err := p.store.UpsertPricing(ctx, rule); err != nil {
				return jsonError(http.StatusInternalServerError, "upsert_failed", err.Error())
			}
			return jsonOK(map[string]any{"ok": true, "model_pattern": pricing.NormalizeModel(rule.ModelPattern)})
		case http.MethodDelete:
			pattern := req.Query.Get("pattern")
			if strings.TrimSpace(pattern) == "" {
				return jsonError(http.StatusBadRequest, "invalid_pattern", "pattern query param is required")
			}
			if err := p.store.DeletePricing(ctx, pattern); err != nil {
				return jsonError(http.StatusInternalServerError, "delete_failed", err.Error())
			}
			return jsonOK(map[string]any{"deleted": pattern})
		default:
			return jsonError(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}

	case "/pricing/sync":
		if req.Method != http.MethodPost {
			return jsonError(http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		}
		fetched, synced, updated, err := p.syncModelsDevLocked(ctx)
		if err != nil {
			return jsonError(http.StatusBadGateway, "modelsdev_sync_failed", err.Error())
		}
		return jsonOK(map[string]any{
			"fetched":      fetched,
			"synced":       synced,
			"recalculated": updated,
			"sync":         p.syncStatusLocked(),
		})

	case "/pricing/recalculate":
		if req.Method != http.MethodPost {
			return jsonError(http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		}
		updated, err := p.store.RecalculateCosts(ctx)
		if err != nil {
			return jsonError(http.StatusInternalServerError, "recalculate_failed", err.Error())
		}
		return jsonOK(map[string]any{"updated": updated})

	case "/playground":
		id := req.Query.Get("id")
		if !validPlaygroundRun(id) {
			return jsonError(http.StatusBadRequest, "invalid_run", "invalid Playground run ID")
		}
		attempts := p.flow.playgroundAttempts(id)
		model := req.Query.Get("model")
		if len(attempts) > 0 {
			model = attempts[len(attempts)-1].Model
		}
		result := map[string]any{"attempts": attempts}
		if catalog, err := p.store.ListPricing(ctx); err == nil {
			if price, ok := pricing.Match(model, catalog); ok {
				result["pricing"] = price
			}
		}
		return jsonOK(result)

	case "/models":
		items, err := p.listAvailableModelsLocked(ctx)
		if err != nil {
			return jsonOK(map[string]any{"items": []AvailableModel{}, "error": err.Error()})
		}
		return jsonOK(map[string]any{"items": items})

	case "/combos":
		switch req.Method {
		case http.MethodGet:
			items, err := p.store.ListComboRoutes(ctx)
			if err != nil {
				return jsonError(http.StatusInternalServerError, "list_combos_failed", err.Error())
			}
			return jsonOK(map[string]any{
				"items":  items,
				"health": p.comboHealth.SnapshotAll(),
			})
		case http.MethodPost, http.MethodPut:
			var route store.ComboRoute
			if err := json.Unmarshal(req.Body, &route); err != nil {
				return jsonError(http.StatusBadRequest, "invalid_json", "invalid JSON payload")
			}
			if strings.TrimSpace(route.Name) == "" || len(route.Targets) == 0 {
				return jsonError(http.StatusBadRequest, "invalid_combo", "name and at least one target are required")
			}
			var err error
			if req.Method == http.MethodPost {
				err = p.store.CreateComboRoute(ctx, route)
			} else {
				err = p.store.SaveComboRoute(ctx, req.Query.Get("name"), route)
			}
			if err != nil {
				switch {
				case errors.Is(err, store.ErrInvalidComboTargets), errors.Is(err, store.ErrNoEnabledComboTargets):
					return jsonError(http.StatusBadRequest, "invalid_combo", err.Error())
				case errors.Is(err, store.ErrComboNameTaken):
					return jsonError(http.StatusConflict, "combo_name_taken", err.Error())
				case errors.Is(err, sql.ErrNoRows):
					return jsonError(http.StatusNotFound, "combo_not_found", "original combo alias no longer exists")
				default:
					return jsonError(http.StatusInternalServerError, "upsert_combo_failed", err.Error())
				}
			}
			return jsonOK(map[string]any{"ok": true, "name": strings.TrimSpace(route.Name)})
		case http.MethodDelete:
			name := req.Query.Get("name")
			if strings.TrimSpace(name) == "" {
				return jsonError(http.StatusBadRequest, "invalid_name", "name query param is required")
			}
			if err := p.store.DeleteComboRoute(ctx, name); err != nil {
				return jsonError(http.StatusInternalServerError, "delete_combo_failed", err.Error())
			}
			return jsonOK(map[string]any{"deleted": name})
		default:
			return jsonError(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}

	case "/combos/reset-cooldown":
		if req.Method != http.MethodPost {
			return jsonError(http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		}
		p.comboHealth.Reset(req.Query.Get("name"))
		return jsonOK(map[string]any{"ok": true})

	case "/vision":
		switch req.Method {
		case http.MethodGet:
			vcfg, err := p.store.GetVisionConfig(ctx)
			if err != nil {
				return jsonError(http.StatusInternalServerError, "get_vision_failed", err.Error())
			}
			return jsonOK(map[string]any{
				"config": vcfg,
				"health": p.comboHealth.SnapshotAll()[visionComboKey],
			})
		case http.MethodPut:
			var vcfg store.VisionConfig
			if err := json.Unmarshal(req.Body, &vcfg); err != nil {
				return jsonError(http.StatusBadRequest, "invalid_json", "invalid JSON payload")
			}
			if err := p.store.SaveVisionConfig(ctx, vcfg); err != nil {
				return jsonError(http.StatusInternalServerError, "save_vision_failed", err.Error())
			}
			saved, _ := p.store.GetVisionConfig(ctx)
			return jsonOK(map[string]any{"ok": true, "config": saved})
		default:
			return jsonError(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}

	default:
		return jsonError(http.StatusNotFound, "not_found", "unknown plugin endpoint")
	}
}

func htmlResponse(body []byte) ManagementResponse {
	headers := http.Header{}
	headers.Set("Content-Type", "text/html; charset=utf-8")
	headers.Set("Cache-Control", "no-cache")
	return ManagementResponse{StatusCode: http.StatusOK, Headers: headers, Body: body}
}

func jsonOK(v any) ManagementResponse {
	b, _ := json.Marshal(v)
	headers := http.Header{}
	headers.Set("Content-Type", "application/json; charset=utf-8")
	return ManagementResponse{StatusCode: http.StatusOK, Headers: headers, Body: b}
}

func jsonError(status int, code, msg string) ManagementResponse {
	b, _ := json.Marshal(map[string]any{
		"error": msg,
		"code":  code,
	})
	headers := http.Header{}
	headers.Set("Content-Type", "application/json; charset=utf-8")
	return ManagementResponse{StatusCode: status, Headers: headers, Body: b}
}

func parseTimeRange(rangeStr string) (since time.Time, until time.Time, defaultBucket string) {
	now := time.Now().UTC()
	until = now.Add(time.Minute)
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		return now.Add(-1 * time.Hour), until, "minute"
	case "7d":
		return now.Add(-7 * 24 * time.Hour), until, "day"
	case "30d":
		return now.Add(-30 * 24 * time.Hour), until, "day"
	case "all":
		return time.Time{}, time.Time{}, "day"
	case "24h", "":
		fallthrough
	default:
		return now.Add(-24 * time.Hour), until, "hour"
	}
}
