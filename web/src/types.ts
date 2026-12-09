export interface OverviewStats {
  total_requests: number;
  error_count: number;
  total_input_tokens: number;
  total_output_tokens: number;
  total_cache_read_tokens: number;
  total_cache_write_tokens: number;
  total_reasoning_tokens: number;
  total_tokens: number;
  total_cost_usd: number;
  total_cache_savings_usd: number;
  cache_hit_rate: number;
  avg_latency_ms: number;
  avg_ttft_ms: number;
}

export interface TimeSeriesPoint {
  bucket: string;
  requests: number;
  errors: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_usd: number;
  cache_savings_usd: number;
}

export interface ModelBreakdown {
  model: string;
  requests: number;
  errors: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  total_tokens: number;
  cost_usd: number;
  cache_savings_usd: number;
  cache_hit_rate: number;
  avg_latency_ms: number;
}

export interface ProviderBreakdown {
  provider: string;
  models_count: number;
  requests: number;
  errors: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  total_tokens: number;
  cost_usd: number;
  cache_savings_usd: number;
  cache_hit_rate: number;
  avg_latency_ms: number;
}

export interface ActiveFlow {
  trace_id: string;
  model: string;
  provider: string;
  protocol: string;
  started_at: string;
}

export interface RecentFlow {
  model: string;
  provider: string;
  protocol: string;
  status_code: number;
  latency_ms: number;
  total_tokens: number;
  cost_usd: number;
  is_stream: boolean;
  timestamp: string;
}

export interface RouterActivity {
  active: ActiveFlow[];
  recent: RecentFlow[];
}

export interface OverviewResponse {
  range: string;
  bucket: string;
  stats: OverviewStats;
  time_series: TimeSeriesPoint[];
  model_breakdown: ModelBreakdown[];
  provider_breakdown?: ProviderBreakdown[];
  router_activity?: RouterActivity;
}

export interface RequestLogListItem {
  id: number;
  created_at: string;
  method: string;
  path: string;
  protocol: string;
  provider: string;
  auth_id: string;
  model: string;
  api_key_masked: string;
  status_code: number;
  is_stream: boolean;
  latency_ms: number;
  ttft_ms: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
  cost_usd: number;
  cache_savings_usd: number;
  error_message: string;
}

export interface RequestLogDetail extends RequestLogListItem {
  request_headers: string;
  request_body: string;
  response_headers: string;
  response_body: string;
  response_text: string;
}

export interface RequestsResponse {
  items: RequestLogListItem[];
  total: number;
  limit: number;
  offset: number;
}

export interface ModelPricing {
  model_pattern: string;
  display_name: string;
  provider: string;
  source: string;
  input_per_1m: number;
  output_per_1m: number;
  cache_read_per_1m: number;
  cache_write_per_1m: number;
  updated_at: string;
}

export interface SyncStatus {
  pricing_url: string;
  last_sync_at: string;
  last_sync_error: string;
  synced_models: number;
}

export interface HealthInfo {
  status: string;
  plugin_id: string;
  version: string;
  mode: string;
  dashboard_path: string;
  db_path: string;
  total_requests: number;
  total_cost_usd: number;
  total_tokens: number;
  pricing_sync?: SyncStatus;
}

export type ComboStrategy =
  | 'priority'
  | 'round-robin'
  | 'weighted'
  | 'random'
  | 'least-cost'
  | 'fill-first';

export interface ComboTarget {
  model: string;
  provider?: string;
  protocol?: string;
  weight: number;
  enabled?: boolean;
}

export interface ComboRoute {
  name: string;
  description: string;
  strategy: ComboStrategy;
  targets: ComboTarget[];
  max_attempts: number;
  retry_statuses: number[];
  cooldown_seconds: number;
  enabled: boolean;
  updated_at?: string;
}

export interface TargetHealth {
  model: string;
  success_count: number;
  failure_count: number;
  last_status?: number;
  last_error?: string;
  cooldown_until?: string;
  cooldown_remaining_sec: number;
}

export interface AvailableModel {
  model: string;
  providers: string[];
}

export interface VisionConfig {
  enabled: boolean;
  strategy: ComboStrategy;
  targets: ComboTarget[];
  bypass_models: string[];
  max_attempts: number;
  retry_statuses: number[];
  cooldown_seconds: number;
  updated_at?: string;
}

export type TimeRange = '1h' | '24h' | '7d' | '30d' | 'all';


export interface CacheDiagnostic {
  id: number;
  created_at: string;
  protocol: string;
  provider: string;
  model: string;
  session?: string;
  session_source?: 'explicit' | 'inferred';
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  payload_sampled: boolean;
  tool_output_bytes: number;
  cache_drop: boolean;
  previous_id?: number;
  signals?: Array<'route_changed' | 'system_changed' | 'tools_changed' | 'tool_output_grew'>;
}
