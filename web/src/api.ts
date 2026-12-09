import type {
  AvailableModel,
  ComboRoute,
  CacheDiagnostic,
  HealthInfo,
  ModelPricing,
  OverviewResponse,
  RequestLogDetail,
  RequestsResponse,
  SyncStatus,
  TargetHealth,
  TimeRange,
  VisionConfig,
} from './types';
import { resolveManagementKey } from './utils/auth';

export const API_PREFIX = '/v0/management/plugins/cpa-coding';

export class UnauthorizedError extends Error {
  constructor(message = 'Management key required') {
    super(message);
    this.name = 'UnauthorizedError';
  }
}

async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  const key = resolveManagementKey();
  if (key && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${key}`);
  }

  const res = await fetch(url, { ...init, headers });
  if (res.status === 401 || res.status === 403) {
    throw new UnauthorizedError(`HTTP ${res.status}`);
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const data = await res.json();
      if (data?.error) msg = data.error;
    } catch {
      // ignore non-json error
    }
    throw new Error(msg);
  }
  return res.json() as Promise<T>;
}

export function getCacheComparison(id: number, signal: AbortSignal) {
  return fetchJSON<{ current?: CacheDiagnostic; previous?: CacheDiagnostic }>(
    `${API_PREFIX}/cache-diagnostics?id=${id}`, { signal },
  );
}

export function getHealth(): Promise<HealthInfo> {
  return fetchJSON(`${API_PREFIX}/health`);
}

export function getOverview(range: TimeRange): Promise<OverviewResponse> {
  return fetchJSON(`${API_PREFIX}/overview?range=${encodeURIComponent(range)}`);
}

export interface RequestQueryParams {
  q?: string;
  model?: string;
  provider?: string;
  protocol?: string;
  status?: string;
  range?: TimeRange;
  limit?: number;
  offset?: number;
}

export function getRequests(params: RequestQueryParams): Promise<RequestsResponse> {
  const sp = new URLSearchParams();
  if (params.q) sp.set('q', params.q);
  if (params.model) sp.set('model', params.model);
  if (params.provider) sp.set('provider', params.provider);
  if (params.protocol) sp.set('protocol', params.protocol);
  if (params.status) sp.set('status', params.status);
  if (params.range) sp.set('range', params.range);
  if (params.limit) sp.set('limit', String(params.limit));
  if (params.offset !== undefined) sp.set('offset', String(params.offset));
  return fetchJSON(`${API_PREFIX}/requests?${sp.toString()}`);
}

export function getRequestDetail(id: number): Promise<RequestLogDetail> {
  return fetchJSON(`${API_PREFIX}/request?id=${id}`);
}

export function deleteRequest(id: number): Promise<{ deleted: number }> {
  return fetchJSON(`${API_PREFIX}/request?id=${id}`, { method: 'DELETE' });
}

export function clearRequests(olderThanDays?: number): Promise<{ deleted: number }> {
  const qs = olderThanDays !== undefined ? `?older_than_days=${olderThanDays}` : '';
  return fetchJSON(`${API_PREFIX}/requests${qs}`, { method: 'DELETE' });
}

export function getPricing(): Promise<{ items: ModelPricing[]; sync?: SyncStatus }> {
  return fetchJSON(`${API_PREFIX}/pricing`);
}

export function upsertPricing(rule: Omit<ModelPricing, 'updated_at' | 'source'>): Promise<{ ok: boolean }> {
  return fetchJSON(`${API_PREFIX}/pricing`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(rule),
  });
}

export function deletePricing(pattern: string): Promise<{ deleted: string }> {
  return fetchJSON(`${API_PREFIX}/pricing?pattern=${encodeURIComponent(pattern)}`, { method: 'DELETE' });
}

export function syncModelsDevPricing(): Promise<{
  fetched: number;
  synced: number;
  recalculated: number;
  sync?: SyncStatus;
}> {
  return fetchJSON(`${API_PREFIX}/pricing/sync`, { method: 'POST' });
}

export function recalculateCosts(): Promise<{ updated: number }> {
  return fetchJSON(`${API_PREFIX}/pricing/recalculate`, { method: 'POST' });
}

export function getAvailableModels(): Promise<{ items: AvailableModel[]; error?: string }> {
  return fetchJSON(`${API_PREFIX}/models`);
}

export async function fetchModelsWithApiKey(apiKey: string): Promise<string[]> {
  const res = await fetch('/v1/models', {
    headers: { Authorization: `Bearer ${apiKey.trim()}` },
  });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status} fetching /v1/models`);
  }
  const data = (await res.json()) as { data?: Array<{ id?: string }> };
  const ids = (data.data ?? [])
    .map((m) => m.id?.trim() ?? '')
    .filter(Boolean);
  return Array.from(new Set(ids)).sort((a, b) => a.localeCompare(b));
}

export function getCombos(): Promise<{
  items: ComboRoute[];
  health?: Record<string, Record<string, TargetHealth>>;
}> {
  return fetchJSON(`${API_PREFIX}/combos`);
}

export function upsertCombo(route: ComboRoute, originalName?: string): Promise<{ ok: boolean; name: string }> {
  const query = originalName ? `?name=${encodeURIComponent(originalName)}` : '';
  return fetchJSON(`${API_PREFIX}/combos${query}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(route),
  });
}

export function createCombo(route: ComboRoute): Promise<{ ok: boolean; name: string }> {
  return fetchJSON(`${API_PREFIX}/combos`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(route),
  });
}

export function deleteCombo(name: string): Promise<{ deleted: string }> {
  return fetchJSON(`${API_PREFIX}/combos?name=${encodeURIComponent(name)}`, { method: 'DELETE' });
}

export function resetComboCooldown(name?: string): Promise<{ ok: boolean }> {
  const qs = name ? `?name=${encodeURIComponent(name)}` : '';
  return fetchJSON(`${API_PREFIX}/combos/reset-cooldown${qs}`, { method: 'POST' });
}

export function getVisionConfig(): Promise<{
  config: VisionConfig;
  health?: Record<string, TargetHealth>;
}> {
  return fetchJSON(`${API_PREFIX}/vision`);
}

export function saveVisionConfig(cfg: VisionConfig): Promise<{ ok: boolean; config: VisionConfig }> {
  return fetchJSON(`${API_PREFIX}/vision`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(cfg),
  });
}

export interface PlaygroundAttempt {
  model: string;
  provider?: string;
  status: number;
  latency_ms: number;
  code?: string;
}

export interface PlaygroundUsage {
  prompt_tokens?: number;
  completion_tokens?: number;
  total_tokens?: number;
  prompt_tokens_details?: { cached_tokens?: number };
}

export interface PlaygroundMessage {
  role: 'system' | 'user' | 'assistant';
  content: string;
}

export interface PlaygroundPayload {
  model: string;
  stream: boolean;
  stream_options?: { include_usage: boolean };
  messages: PlaygroundMessage[];
  temperature?: number;
  max_completion_tokens?: number;
  tools?: unknown[];
}

export interface PlaygroundToolCall {
  index: number;
  name: string;
  arguments: string;
}

interface ChatMessage {
  content?: string | null;
  tool_calls?: Array<{
    index?: number;
    function?: { name?: string; arguments?: string };
    custom?: { name?: string; input?: string };
  }>;
}

type ChatResult = {
  model?: string;
  choices?: Array<{ delta?: ChatMessage; message?: ChatMessage; finish_reason?: string | null }>;
  usage?: PlaygroundUsage;
  error?: { message?: string } | string;
};

export function getPlaygroundTrace(id: string, model: string, signal: AbortSignal) {
  const query = new URLSearchParams({ id, model });
  return fetchJSON<{ attempts: PlaygroundAttempt[]; pricing?: ModelPricing }>(
    `${API_PREFIX}/playground?${query}`, { signal },
  );
}

export async function runPlayground(
  input: { id: string; apiKey: string; payload: PlaygroundPayload },
  signal: AbortSignal,
  onChunk: (chunk: string, tools: PlaygroundToolCall[]) => void,
): Promise<{ model?: string; usage?: PlaygroundUsage; finishReason?: string }> {
  const res = await fetch('/v1/chat/completions', {
    method: 'POST',
    signal,
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${input.apiKey.trim()}`,
      'X-CPA-Playground-Run': input.id,
    },
    body: JSON.stringify(input.payload),
  });
  if (!res.ok) {
    const text = await res.text();
    let message = text.slice(0, 360);
    try {
      const { error } = JSON.parse(text) as ChatResult;
      message = (typeof error === 'string' ? error : error?.message) || message;
    } catch { /* Some providers return plain text. */ }
    throw new Error(`HTTP ${res.status} ${message}`.trim());
  }

  const result: { model?: string; usage?: PlaygroundUsage; finishReason?: string } = {};
  const consume = (data: ChatResult) => {
    if (data.error) {
      throw new Error(typeof data.error === 'string' ? data.error : data.error.message ?? 'Stream error');
    }
    if (data.model) result.model = data.model;
    if (data.usage) result.usage = data.usage;
    const choice = data.choices?.[0];
    if (choice?.finish_reason) result.finishReason = choice.finish_reason;
    const message = choice?.delta ?? choice?.message;
    const tools = (message?.tool_calls ?? []).map((tool, position) => ({
      index: tool.index ?? position,
      name: tool.function?.name ?? tool.custom?.name ?? '',
      arguments: tool.function?.arguments ?? tool.custom?.input ?? '',
    }));
    if (message?.content || tools.length > 0) onChunk(message?.content ?? '', tools);
  };

  if (!res.headers.get('Content-Type')?.includes('text/event-stream')) {
    consume(await res.json() as ChatResult);
    return result;
  }
  const reader = res.body?.getReader();
  if (!reader) throw new Error('Missing response stream');
  const decoder = new TextDecoder();
  let buffer = '';
  const consumeEvent = (event: string) => {
    const data = event.split(/\r?\n/)
      .filter((line) => line.startsWith('data:'))
      .map((line) => line.slice(5).replace(/^ /, ''))
      .join('\n');
    if (data === '[DONE]') return true;
    if (data) consume(JSON.parse(data) as ChatResult);
    return false;
  };
  try {
    while (true) {
      const { value, done } = await reader.read();
      buffer += decoder.decode(value, { stream: !done });
      const events = buffer.split(/\r?\n\r?\n/);
      buffer = events.pop() ?? '';
      for (const event of events) {
        if (consumeEvent(event)) return result;
      }
      if (done) {
        if (buffer.trim() && consumeEvent(buffer)) return result;
        if (result.finishReason) return result;
        throw new Error('Response stream ended before a completion marker.');
      }
    }
  } finally {
    void reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}
