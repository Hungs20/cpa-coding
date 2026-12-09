package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"cpadashboard/internal/pricing"
)

// InsertRequest persists a RequestLog and returns its auto-generated ID.
func (s *Store) InsertRequest(ctx context.Context, log *RequestLog) (int64, error) {
	if log.CreatedAt == "" {
		log.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	isStreamInt := 0
	if log.IsStream {
		isStreamInt = 1
	}

	const q = `
INSERT INTO request_logs (
	created_at, method, path, protocol, provider, auth_id, model, api_key_masked, status_code, is_stream,
	latency_ms, ttft_ms, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
	reasoning_tokens, total_tokens, cost_usd, cache_savings_usd,
	request_headers, request_body, response_headers, response_body, response_text, error_message
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`

	res, err := s.db.ExecContext(
		ctx, q,
		log.CreatedAt, log.Method, log.Path, log.Protocol, log.Provider, log.AuthID, log.Model, log.APIKeyMasked,
		log.StatusCode, isStreamInt, log.LatencyMs, log.TTFTMs,
		log.InputTokens, log.OutputTokens, log.CacheReadTokens, log.CacheWriteTokens,
		log.ReasoningTokens, log.TotalTokens, log.CostUSD, log.CacheSavingsUSD,
		log.RequestHeaders, log.RequestBody, log.ResponseHeaders, log.ResponseBody,
		log.ResponseText, log.ErrorMessage,
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	log.ID = id
	return id, nil
}

func buildTimeFilter(since, until *time.Time) (string, []any) {
	var clauses []string
	var args []any
	if since != nil && !since.IsZero() {
		clauses = append(clauses, "created_at >= ?")
		args = append(args, since.UTC().Format(time.RFC3339Nano))
	}
	if until != nil && !until.IsZero() {
		clauses = append(clauses, "created_at <= ?")
		args = append(args, until.UTC().Format(time.RFC3339Nano))
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return strings.Join(clauses, " AND "), args
}

// QueryRequests returns filtered, paginated request log list items and the total matching count.
func (s *Store) QueryRequests(ctx context.Context, f QueryFilter) ([]RequestLogListItem, int, error) {
	var where []string
	var args []any

	if f.Query != "" {
		like := "%" + strings.ToLower(strings.TrimSpace(f.Query)) + "%"
		where = append(where, "(LOWER(model) LIKE ? OR LOWER(path) LIKE ? OR LOWER(response_text) LIKE ? OR LOWER(error_message) LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if f.Model != "" {
		where = append(where, "LOWER(model) = LOWER(?)")
		args = append(args, f.Model)
	}
	if f.Provider != "" {
		where = append(where, "LOWER(provider) = LOWER(?)")
		args = append(args, f.Provider)
	}
	if f.Protocol != "" {
		where = append(where, "protocol = ?")
		args = append(args, f.Protocol)
	}
	switch strings.ToLower(f.StatusGroup) {
	case "2xx":
		where = append(where, "status_code >= 200 AND status_code < 300")
	case "4xx":
		where = append(where, "status_code >= 400 AND status_code < 500")
	case "5xx":
		where = append(where, "status_code >= 500")
	case "err":
		where = append(where, "(status_code >= 400 OR status_code = 0)")
	}

	if tc, targs := buildTimeFilter(f.Since, f.Until); tc != "" {
		where = append(where, tc)
		args = append(args, targs...)
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countQ := "SELECT COUNT(*) FROM request_logs" + whereSQL
	if err := s.db.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	listQ := `
SELECT id, created_at, method, path, protocol, provider, auth_id, model, api_key_masked, status_code, is_stream,
	latency_ms, ttft_ms, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
	reasoning_tokens, total_tokens, cost_usd, cache_savings_usd, error_message
FROM request_logs` + whereSQL + " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"

	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, listQ, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]RequestLogListItem, 0)
	for rows.Next() {
		var item RequestLogListItem
		var isStreamInt int
		if err := rows.Scan(
			&item.ID, &item.CreatedAt, &item.Method, &item.Path, &item.Protocol,
			&item.Provider, &item.AuthID,
			&item.Model, &item.APIKeyMasked, &item.StatusCode, &isStreamInt,
			&item.LatencyMs, &item.TTFTMs,
			&item.InputTokens, &item.OutputTokens, &item.CacheReadTokens, &item.CacheWriteTokens,
			&item.ReasoningTokens, &item.TotalTokens, &item.CostUSD, &item.CacheSavingsUSD,
			&item.ErrorMessage,
		); err != nil {
			return nil, 0, err
		}
		item.IsStream = isStreamInt != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetRequestByID returns a single full RequestLog by primary key.
func (s *Store) GetRequestByID(ctx context.Context, id int64) (*RequestLog, error) {
	const q = `
SELECT id, created_at, method, path, protocol, provider, auth_id, model, api_key_masked, status_code, is_stream,
	latency_ms, ttft_ms, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
	reasoning_tokens, total_tokens, cost_usd, cache_savings_usd,
	request_headers, request_body, response_headers, response_body, response_text, error_message
FROM request_logs WHERE id = ?;`

	var log RequestLog
	var isStreamInt int
	err := s.db.QueryRowContext(ctx, q, id).Scan(
		&log.ID, &log.CreatedAt, &log.Method, &log.Path, &log.Protocol,
		&log.Provider, &log.AuthID,
		&log.Model, &log.APIKeyMasked, &log.StatusCode, &isStreamInt,
		&log.LatencyMs, &log.TTFTMs,
		&log.InputTokens, &log.OutputTokens, &log.CacheReadTokens, &log.CacheWriteTokens,
		&log.ReasoningTokens, &log.TotalTokens, &log.CostUSD, &log.CacheSavingsUSD,
		&log.RequestHeaders, &log.RequestBody, &log.ResponseHeaders, &log.ResponseBody,
		&log.ResponseText, &log.ErrorMessage,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	log.IsStream = isStreamInt != 0
	return &log, nil
}

// DeleteRequest removes a single request log by ID.
func (s *Store) DeleteRequest(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM request_logs WHERE id = ?;", id)
	return err
}

// ClearRequests deletes all request logs, or those created before `beforeTime` when provided.
func (s *Store) ClearRequests(ctx context.Context, beforeTime *time.Time) (int64, error) {
	var res sql.Result
	var err error
	if beforeTime != nil && !beforeTime.IsZero() {
		res, err = s.db.ExecContext(ctx, "DELETE FROM request_logs WHERE created_at < ?;", beforeTime.UTC().Format(time.RFC3339Nano))
	} else {
		res, err = s.db.ExecContext(ctx, "DELETE FROM request_logs;")
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// GetOverviewStats aggregates token, cost, cache, and latency metrics over [since, until].
func (s *Store) GetOverviewStats(ctx context.Context, since, until time.Time) (*OverviewStats, error) {
	var sp, up *time.Time
	if !since.IsZero() {
		sp = &since
	}
	if !until.IsZero() {
		up = &until
	}
	tc, args := buildTimeFilter(sp, up)
	whereSQL := ""
	if tc != "" {
		whereSQL = " WHERE " + tc
	}

	q := `
SELECT
	COUNT(*),
	COALESCE(SUM(CASE WHEN status_code >= 400 OR status_code = 0 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(input_tokens), 0),
	COALESCE(SUM(output_tokens), 0),
	COALESCE(SUM(cache_read_tokens), 0),
	COALESCE(SUM(cache_write_tokens), 0),
	COALESCE(SUM(reasoning_tokens), 0),
	COALESCE(SUM(total_tokens), 0),
	COALESCE(SUM(cost_usd), 0),
	COALESCE(SUM(cache_savings_usd), 0),
	COALESCE(AVG(latency_ms), 0),
	COALESCE(AVG(CASE WHEN ttft_ms > 0 THEN ttft_ms ELSE NULL END), 0)
FROM request_logs` + whereSQL

	var out OverviewStats
	err := s.db.QueryRowContext(ctx, q, args...).Scan(
		&out.TotalRequests,
		&out.ErrorCount,
		&out.TotalInputTokens,
		&out.TotalOutputTokens,
		&out.TotalCacheReadTokens,
		&out.TotalCacheWriteTokens,
		&out.TotalReasoningTokens,
		&out.TotalTokens,
		&out.TotalCostUSD,
		&out.TotalCacheSavingsUSD,
		&out.AvgLatencyMs,
		&out.AvgTTFTMs,
	)
	if err != nil {
		return nil, err
	}

	promptTotal := out.TotalInputTokens + out.TotalCacheReadTokens + out.TotalCacheWriteTokens
	if promptTotal > 0 {
		out.CacheHitRate = float64(out.TotalCacheReadTokens) / float64(promptTotal)
	}
	return &out, nil
}

// GetTimeSeries aggregates usage metrics into time buckets ("minute", "hour", or "day").
func (s *Store) GetTimeSeries(ctx context.Context, since, until time.Time, bucket string) ([]TimeSeriesPoint, error) {
	var fmtStr string
	switch bucket {
	case "minute":
		fmtStr = "%Y-%m-%dT%H:%M:00Z"
	case "day":
		fmtStr = "%Y-%m-%dT00:00:00Z"
	default:
		fmtStr = "%Y-%m-%dT%H:00:00Z"
	}

	var sp, up *time.Time
	if !since.IsZero() {
		sp = &since
	}
	if !until.IsZero() {
		up = &until
	}
	tc, args := buildTimeFilter(sp, up)
	whereSQL := ""
	if tc != "" {
		whereSQL = " WHERE " + tc
	}

	q := fmt.Sprintf(`
SELECT
	strftime('%s', created_at) AS bucket,
	COUNT(*),
	COALESCE(SUM(CASE WHEN status_code >= 400 OR status_code = 0 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(input_tokens), 0),
	COALESCE(SUM(output_tokens), 0),
	COALESCE(SUM(cache_read_tokens), 0),
	COALESCE(SUM(cache_write_tokens), 0),
	COALESCE(SUM(cost_usd), 0),
	COALESCE(SUM(cache_savings_usd), 0)
FROM request_logs%s
GROUP BY bucket
ORDER BY bucket ASC;`, fmtStr, whereSQL)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]TimeSeriesPoint, 0)
	for rows.Next() {
		var pt TimeSeriesPoint
		var b sql.NullString
		if err := rows.Scan(
			&b, &pt.Requests, &pt.Errors,
			&pt.InputTokens, &pt.OutputTokens, &pt.CacheReadTokens, &pt.CacheWriteTokens,
			&pt.CostUSD, &pt.CacheSavingsUSD,
		); err != nil {
			return nil, err
		}
		pt.Bucket = b.String
		points = append(points, pt)
	}
	return points, rows.Err()
}

// GetModelBreakdown aggregates metrics per model sorted by descending cost.
func (s *Store) GetModelBreakdown(ctx context.Context, since, until time.Time) ([]ModelBreakdown, error) {
	var sp, up *time.Time
	if !since.IsZero() {
		sp = &since
	}
	if !until.IsZero() {
		up = &until
	}
	tc, args := buildTimeFilter(sp, up)
	whereSQL := ""
	if tc != "" {
		whereSQL = " WHERE " + tc
	}

	q := `
SELECT
	CASE WHEN model = '' THEN '(unknown)' ELSE model END AS m,
	COUNT(*),
	COALESCE(SUM(CASE WHEN status_code >= 400 OR status_code = 0 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(input_tokens), 0),
	COALESCE(SUM(output_tokens), 0),
	COALESCE(SUM(cache_read_tokens), 0),
	COALESCE(SUM(cache_write_tokens), 0),
	COALESCE(SUM(total_tokens), 0),
	COALESCE(SUM(cost_usd), 0),
	COALESCE(SUM(cache_savings_usd), 0),
	COALESCE(AVG(latency_ms), 0)
FROM request_logs` + whereSQL + `
GROUP BY m
ORDER BY SUM(cost_usd) DESC, COUNT(*) DESC;`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ModelBreakdown, 0)
	for rows.Next() {
		var item ModelBreakdown
		if err := rows.Scan(
			&item.Model, &item.Requests, &item.Errors,
			&item.InputTokens, &item.OutputTokens, &item.CacheReadTokens, &item.CacheWriteTokens,
			&item.TotalTokens, &item.CostUSD, &item.CacheSavingsUSD, &item.AvgLatencyMs,
		); err != nil {
			return nil, err
		}
		promptTotal := item.InputTokens + item.CacheReadTokens + item.CacheWriteTokens
		if promptTotal > 0 {
			item.CacheHitRate = float64(item.CacheReadTokens) / float64(promptTotal)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetProviderBreakdown returns per-provider usage, cost, and distinct model count ordered by spend descending.
func (s *Store) GetProviderBreakdown(ctx context.Context, since, until time.Time) ([]ProviderBreakdown, error) {
	var sp, up *time.Time
	if !since.IsZero() {
		sp = &since
	}
	if !until.IsZero() {
		up = &until
	}
	tc, args := buildTimeFilter(sp, up)
	whereSQL := ""
	if tc != "" {
		whereSQL = " WHERE " + tc
	}

	q := `
SELECT
	CASE WHEN provider = '' THEN '(unknown)' ELSE provider END AS p,
	COUNT(DISTINCT CASE WHEN model = '' THEN '(unknown)' ELSE model END),
	COUNT(*),
	COALESCE(SUM(CASE WHEN status_code >= 400 OR status_code = 0 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(input_tokens), 0),
	COALESCE(SUM(output_tokens), 0),
	COALESCE(SUM(cache_read_tokens), 0),
	COALESCE(SUM(cache_write_tokens), 0),
	COALESCE(SUM(total_tokens), 0),
	COALESCE(SUM(cost_usd), 0),
	COALESCE(SUM(cache_savings_usd), 0),
	COALESCE(AVG(latency_ms), 0)
FROM request_logs` + whereSQL + `
GROUP BY p
ORDER BY SUM(cost_usd) DESC, COUNT(*) DESC;`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProviderBreakdown, 0)
	for rows.Next() {
		var item ProviderBreakdown
		if err := rows.Scan(
			&item.Provider, &item.ModelsCount, &item.Requests, &item.Errors,
			&item.InputTokens, &item.OutputTokens, &item.CacheReadTokens, &item.CacheWriteTokens,
			&item.TotalTokens, &item.CostUSD, &item.CacheSavingsUSD, &item.AvgLatencyMs,
		); err != nil {
			return nil, err
		}
		promptTotal := item.InputTokens + item.CacheReadTokens + item.CacheWriteTokens
		if promptTotal > 0 {
			item.CacheHitRate = float64(item.CacheReadTokens) / float64(promptTotal)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListPricing returns all configured model pricing entries ordered by provider and pattern.
func (s *Store) ListPricing(ctx context.Context) ([]pricing.ModelPricing, error) {
	const q = `
SELECT model_pattern, display_name, provider, source, input_per_1m, output_per_1m, cache_read_per_1m, cache_write_per_1m, updated_at
FROM model_pricing
ORDER BY provider ASC, model_pattern ASC;`

	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]pricing.ModelPricing, 0)
	for rows.Next() {
		var p pricing.ModelPricing
		if err := rows.Scan(
			&p.ModelPattern, &p.DisplayName, &p.Provider, &p.Source,
			&p.InputPer1M, &p.OutputPer1M, &p.CacheReadPer1M, &p.CacheWritePer1M,
			&p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpsertPricing inserts or updates a model pricing rule.
func (s *Store) UpsertPricing(ctx context.Context, p pricing.ModelPricing) error {
	p.ModelPattern = pricing.NormalizeModel(p.ModelPattern)
	if p.ModelPattern == "" {
		return fmt.Errorf("model_pattern cannot be empty")
	}
	if p.Source == "" {
		p.Source = "custom"
	}
	p.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	const q = `
INSERT INTO model_pricing (
	model_pattern, display_name, provider, source, input_per_1m, output_per_1m, cache_read_per_1m, cache_write_per_1m, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(model_pattern) DO UPDATE SET
	display_name = excluded.display_name,
	provider = excluded.provider,
	source = excluded.source,
	input_per_1m = excluded.input_per_1m,
	output_per_1m = excluded.output_per_1m,
	cache_read_per_1m = excluded.cache_read_per_1m,
	cache_write_per_1m = excluded.cache_write_per_1m,
	updated_at = excluded.updated_at;`

	_, err := s.db.ExecContext(
		ctx, q,
		p.ModelPattern, p.DisplayName, p.Provider, p.Source,
		p.InputPer1M, p.OutputPer1M, p.CacheReadPer1M, p.CacheWritePer1M, p.UpdatedAt,
	)
	return err
}

// SyncModelsDevPricing upserts dynamically fetched pricing from models.dev while preserving
// any user-edited rules where source = 'custom'. Returns the number of synced entries.
func (s *Store) SyncModelsDevPricing(ctx context.Context, entries []pricing.ModelPricing) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	const q = `
INSERT INTO model_pricing (
	model_pattern, display_name, provider, source, input_per_1m, output_per_1m, cache_read_per_1m, cache_write_per_1m, updated_at
) VALUES (?, ?, ?, 'models.dev', ?, ?, ?, ?, ?)
ON CONFLICT(model_pattern) DO UPDATE SET
	display_name = excluded.display_name,
	provider = excluded.provider,
	source = 'models.dev',
	input_per_1m = excluded.input_per_1m,
	output_per_1m = excluded.output_per_1m,
	cache_read_per_1m = excluded.cache_read_per_1m,
	cache_write_per_1m = excluded.cache_write_per_1m,
	updated_at = excluded.updated_at
WHERE model_pricing.source != 'custom';`

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	stmt, err := tx.PrepareContext(ctx, q)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	synced := 0
	for _, p := range entries {
		norm := pricing.NormalizeModel(p.ModelPattern)
		if norm == "" {
			continue
		}
		res, err := stmt.ExecContext(
			ctx,
			norm,
			p.DisplayName,
			p.Provider,
			p.InputPer1M,
			p.OutputPer1M,
			p.CacheReadPer1M,
			p.CacheWritePer1M,
			p.UpdatedAt,
		)
		if err != nil {
			return 0, err
		}
		if aff, _ := res.RowsAffected(); aff > 0 {
			synced++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return synced, nil
}

// DeletePricing removes a model pricing rule by pattern.
func (s *Store) DeletePricing(ctx context.Context, pattern string) error {
	norm := pricing.NormalizeModel(pattern)
	_, err := s.db.ExecContext(ctx, "DELETE FROM model_pricing WHERE model_pattern = ?;", norm)
	return err
}

// RecalculateCosts recomputes cost_usd and cache_savings_usd for all stored request logs
// using the current model_pricing table. Returns the number of updated rows.
func (s *Store) RecalculateCosts(ctx context.Context) (int64, error) {
	catalog, err := s.ListPricing(ctx)
	if err != nil {
		return 0, err
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT id, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
FROM request_logs;`)
	if err != nil {
		return 0, err
	}

	type rowUpdate struct {
		id      int64
		cost    float64
		savings float64
	}
	var updates []rowUpdate
	for rows.Next() {
		var id int64
		var model string
		var u pricing.TokenUsage
		if err := rows.Scan(&id, &model, &u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens); err != nil {
			_ = rows.Close()
			return 0, err
		}
		var cost, savings float64
		if p, ok := pricing.Match(model, catalog); ok {
			cost, savings = pricing.CalculateCost(u, p)
		}
		updates = append(updates, rowUpdate{id: id, cost: cost, savings: savings})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	stmt, err := tx.PrepareContext(ctx, "UPDATE request_logs SET cost_usd = ?, cache_savings_usd = ? WHERE id = ?;")
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	var updated int64
	for _, up := range updates {
		if _, err := stmt.ExecContext(ctx, up.cost, up.savings, up.id); err != nil {
			return 0, err
		}
		updated++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

// UpdateRequestPayloads updates captured request/response headers, bodies, and reconstructed
// response text on an existing request_logs row (e.g. when streaming completes after usage.handle).
func (s *Store) UpdateRequestPayloads(
	ctx context.Context,
	id int64,
	reqHeaders, reqBody, respHeaders, respBody, respText string,
) error {
	const q = `
UPDATE request_logs
SET
	request_headers = CASE WHEN ? != '' AND ? != '{}' THEN ? ELSE request_headers END,
	request_body = CASE WHEN ? != '' THEN ? ELSE request_body END,
	response_headers = CASE WHEN ? != '' AND ? != '{}' THEN ? ELSE response_headers END,
	response_body = CASE WHEN ? != '' THEN ? ELSE response_body END,
	response_text = CASE WHEN ? != '' THEN ? ELSE response_text END
WHERE id = ?;`

	_, err := s.db.ExecContext(
		ctx, q,
		reqHeaders, reqHeaders, reqHeaders,
		reqBody, reqBody,
		respHeaders, respHeaders, respHeaders,
		respBody, respBody,
		respText, respText,
		id,
	)
	return err
}

func normalizeComboRoute(r *ComboRoute) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return fmt.Errorf("combo route name cannot be empty")
	}
	r.Description = strings.TrimSpace(r.Description)
	switch strings.ToLower(strings.TrimSpace(r.Strategy)) {
	case "round-robin", "weighted", "random", "least-cost", "fill-first", "priority":
		r.Strategy = strings.ToLower(strings.TrimSpace(r.Strategy))
	default:
		r.Strategy = "priority"
	}
	if r.MaxAttempts <= 0 {
		r.MaxAttempts = 3
	}
	if r.CooldownSeconds < 0 {
		r.CooldownSeconds = 0
	}
	if len(r.RetryStatuses) == 0 {
		r.RetryStatuses = []int{403, 429, 500, 502, 503}
	}
	cleaned := make([]ComboTarget, 0, len(r.Targets))
	for _, t := range r.Targets {
		t.Model = strings.TrimSpace(t.Model)
		t.Provider = strings.TrimSpace(t.Provider)
		t.Protocol = strings.TrimSpace(t.Protocol)
		if t.Weight <= 0 {
			t.Weight = 100
		}
		if t.Enabled == nil {
			tr := true
			t.Enabled = &tr
		}
		if t.Model != "" {
			cleaned = append(cleaned, t)
		}
	}
	r.Targets = cleaned
	r.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return nil
}

// ListComboRoutes returns all configured combo routes sorted by name.
func (s *Store) ListComboRoutes(ctx context.Context) ([]ComboRoute, error) {
	const q = `
SELECT name, description, strategy, targets_json, max_attempts, retry_statuses_json, cooldown_seconds, enabled, updated_at
FROM combo_routes
ORDER BY LOWER(name) ASC;`

	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ComboRoute, 0)
	for rows.Next() {
		var r ComboRoute
		var targetsJSON, retryJSON string
		var enabledInt int
		if err := rows.Scan(
			&r.Name, &r.Description, &r.Strategy, &targetsJSON,
			&r.MaxAttempts, &retryJSON, &r.CooldownSeconds, &enabledInt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		r.Enabled = enabledInt != 0
		_ = json.Unmarshal([]byte(targetsJSON), &r.Targets)
		_ = json.Unmarshal([]byte(retryJSON), &r.RetryStatuses)
		if r.Strategy == "" {
			r.Strategy = "priority"
		}
		if r.Targets == nil {
			r.Targets = []ComboTarget{}
		}
		if r.RetryStatuses == nil {
			r.RetryStatuses = []int{403, 429, 500, 502, 503}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetComboRoute looks up a combo route by name (case-insensitive).
func (s *Store) GetComboRoute(ctx context.Context, name string) (*ComboRoute, error) {
	const q = `
SELECT name, description, strategy, targets_json, max_attempts, retry_statuses_json, cooldown_seconds, enabled, updated_at
FROM combo_routes
WHERE LOWER(name) = LOWER(?1)
ORDER BY name != ?1, name
LIMIT 1;`

	var r ComboRoute
	var targetsJSON, retryJSON string
	var enabledInt int
	err := s.db.QueryRowContext(ctx, q, strings.TrimSpace(name)).Scan(
		&r.Name, &r.Description, &r.Strategy, &targetsJSON,
		&r.MaxAttempts, &retryJSON, &r.CooldownSeconds, &enabledInt, &r.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.Enabled = enabledInt != 0
	if r.Strategy == "" {
		r.Strategy = "priority"
	}
	_ = json.Unmarshal([]byte(targetsJSON), &r.Targets)
	_ = json.Unmarshal([]byte(retryJSON), &r.RetryStatuses)
	return &r, nil
}

var (
	ErrInvalidComboTargets   = errors.New("at least one target model is required")
	ErrNoEnabledComboTargets = errors.New("an enabled combo requires at least one enabled target")
	ErrComboNameTaken        = errors.New("combo alias already exists")
)

// Combo names are looked up case-insensitively. An exact match takes priority
// so legacy aliases that differ only in case remain individually editable.
const findComboName = `SELECT name FROM combo_routes
WHERE LOWER(name) = LOWER(?1) ORDER BY name != ?1, name LIMIT 1`

func (s *Store) UpsertComboRoute(ctx context.Context, r ComboRoute) error {
	return s.SaveComboRoute(ctx, "", r)
}

// SaveComboRoute updates an alias, or renames the original alias atomically.
func (s *Store) SaveComboRoute(ctx context.Context, original string, r ComboRoute) error {
	return s.saveComboRoute(ctx, original, r, false)
}

func (s *Store) CreateComboRoute(ctx context.Context, r ComboRoute) error {
	return s.saveComboRoute(ctx, "", r, true)
}

func (s *Store) saveComboRoute(ctx context.Context, original string, r ComboRoute, createOnly bool) error {
	if err := normalizeComboRoute(&r); err != nil {
		return err
	}
	if len(r.Targets) == 0 {
		return ErrInvalidComboTargets
	}
	if r.Enabled && !r.HasEnabledTargets() {
		return ErrNoEnabledComboTargets
	}
	targets, err := json.Marshal(r.Targets)
	if err != nil {
		return err
	}
	statuses, err := json.Marshal(r.RetryStatuses)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	original = strings.TrimSpace(original)
	lookupName := original
	if lookupName == "" {
		lookupName = r.Name
	}
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT name FROM combo_routes WHERE name = ?", lookupName).Scan(&existing)
	if err != nil && (original != "" || err != sql.ErrNoRows) {
		return err
	}
	if createOnly && existing != "" {
		return ErrComboNameTaken
	}
	if existing != r.Name {
		var conflict bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM combo_routes WHERE LOWER(name) = LOWER(?) AND name != ?
		)`, r.Name, existing).Scan(&conflict); err != nil {
			return err
		}
		if conflict {
			return ErrComboNameTaken
		}
	}

	if existing != "" && existing != r.Name {
		if _, err := tx.ExecContext(ctx, "UPDATE combo_routes SET name = ? WHERE name = ?", r.Name, existing); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO removed_combo_routes VALUES (LOWER(?))", existing); err != nil {
			return err
		}
	}

	const q = `
INSERT INTO combo_routes (
	name, description, strategy, targets_json, max_attempts, retry_statuses_json, cooldown_seconds, enabled, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
	description = excluded.description,
	strategy = excluded.strategy,
	targets_json = excluded.targets_json,
	max_attempts = excluded.max_attempts,
	retry_statuses_json = excluded.retry_statuses_json,
	cooldown_seconds = excluded.cooldown_seconds,
	enabled = excluded.enabled,
	updated_at = excluded.updated_at;`
	if _, err := tx.ExecContext(ctx, q, r.Name, r.Description, r.Strategy, string(targets), r.MaxAttempts, string(statuses), r.CooldownSeconds, r.Enabled, r.UpdatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteComboRoute also suppresses future YAML imports of the removed alias.
func (s *Store) DeleteComboRoute(ctx context.Context, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	name = strings.TrimSpace(name)
	if _, err := tx.ExecContext(ctx, `DELETE FROM combo_routes WHERE name = (`+findComboName+`) AND (
		name = ?1 OR NOT EXISTS (SELECT 1 FROM removed_combo_routes WHERE name = LOWER(?1))
	)`, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO removed_combo_routes VALUES (LOWER(?))", name); err != nil {
		return err
	}
	return tx.Commit()
}

// SeedComboRoutesFromConfig imports new YAML aliases while preserving UI edits and removals.
func (s *Store) SeedComboRoutesFromConfig(ctx context.Context, routes []ComboRoute) error {
	if len(routes) == 0 {
		return nil
	}
	const q = `
INSERT INTO combo_routes (
	name, description, strategy, targets_json, max_attempts, retry_statuses_json, cooldown_seconds, enabled, updated_at
)
SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9
WHERE NOT EXISTS (SELECT 1 FROM combo_routes WHERE LOWER(name) = LOWER(?1))
  AND NOT EXISTS (SELECT 1 FROM removed_combo_routes WHERE name = LOWER(?1));`

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, r := range routes {
		if err := normalizeComboRoute(&r); err != nil || len(r.Targets) == 0 {
			continue
		}
		targets, _ := json.Marshal(r.Targets)
		statuses, _ := json.Marshal(r.RetryStatuses)
		if _, err := tx.ExecContext(ctx, q, r.Name, r.Description, r.Strategy, string(targets), r.MaxAttempts, string(statuses), r.CooldownSeconds, r.Enabled, r.UpdatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const visionSettingKey = "vision_routing"

func defaultVisionConfig() VisionConfig {
	return VisionConfig{
		Enabled:         false,
		Strategy:        "priority",
		Targets:         []ComboTarget{},
		BypassModels:    []string{},
		MaxAttempts:     3,
		RetryStatuses:   []int{403, 429, 500, 502, 503},
		CooldownSeconds: 60,
	}
}

func normalizeVisionConfig(cfg *VisionConfig) {
	switch strings.ToLower(strings.TrimSpace(cfg.Strategy)) {
	case "round-robin", "weighted", "random", "least-cost", "fill-first", "priority":
		cfg.Strategy = strings.ToLower(strings.TrimSpace(cfg.Strategy))
	default:
		cfg.Strategy = "priority"
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 3
	}
	if cfg.CooldownSeconds < 0 {
		cfg.CooldownSeconds = 0
	}
	if len(cfg.RetryStatuses) == 0 {
		cfg.RetryStatuses = []int{403, 429, 500, 502, 503}
	}
	cleanedTargets := make([]ComboTarget, 0, len(cfg.Targets))
	for _, t := range cfg.Targets {
		t.Model = strings.TrimSpace(t.Model)
		if t.Weight <= 0 {
			t.Weight = 100
		}
		if t.Enabled == nil {
			tr := true
			t.Enabled = &tr
		}
		if t.Model != "" {
			cleanedTargets = append(cleanedTargets, t)
		}
	}
	cfg.Targets = cleanedTargets

	cleanedBypass := make([]string, 0, len(cfg.BypassModels))
	for _, b := range cfg.BypassModels {
		if s := strings.TrimSpace(b); s != "" {
			cleanedBypass = append(cleanedBypass, s)
		}
	}
	cfg.BypassModels = cleanedBypass
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
}

// GetVisionConfig loads the auto-vision routing configuration (returning defaults if unset).
func (s *Store) GetVisionConfig(ctx context.Context) (*VisionConfig, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT value_json FROM plugin_settings WHERE key = ?;", visionSettingKey).Scan(&raw)
	if err == sql.ErrNoRows {
		def := defaultVisionConfig()
		return &def, nil
	}
	if err != nil {
		return nil, err
	}
	cfg := defaultVisionConfig()
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	normalizeVisionConfig(&cfg)
	return &cfg, nil
}

// SaveVisionConfig persists the auto-vision routing configuration to SQLite.
func (s *Store) SaveVisionConfig(ctx context.Context, cfg VisionConfig) error {
	normalizeVisionConfig(&cfg)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	const q = `
INSERT INTO plugin_settings (key, value_json, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
	value_json = excluded.value_json,
	updated_at = excluded.updated_at;`
	_, err = s.db.ExecContext(ctx, q, visionSettingKey, string(raw), cfg.UpdatedAt)
	return err
}

// SeedVisionConfigFromYAML seeds vision config if none has been saved yet.
func (s *Store) SeedVisionConfigFromYAML(ctx context.Context, cfg VisionConfig) error {
	normalizeVisionConfig(&cfg)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	const q = `INSERT OR IGNORE INTO plugin_settings (key, value_json, updated_at) VALUES (?, ?, ?);`
	_, err = s.db.ExecContext(ctx, q, visionSettingKey, string(raw), cfg.UpdatedAt)
	return err
}
