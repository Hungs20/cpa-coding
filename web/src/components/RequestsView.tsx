import { useState, useEffect, useCallback, useRef } from 'react';
import { Search, RefreshCw, ChevronLeft, ChevronRight } from 'lucide-react';
import { deleteRequest, getRequestDetail, getRequests } from '../api';
import type { RequestLogDetail, RequestLogListItem, TimeRange } from '../types';
import { useI18n } from '../i18n';
import {
  formatLatency,
  formatTimestamp,
  formatTokens,
  formatUSD,
  protocolLabel,
} from '../utils/format';
import { LogDetailDrawer } from './LogDetailDrawer';

interface Props {
  initialModelFilter?: string;
  initialProviderFilter?: string;
  availableModels: string[];
  availableProviders: string[];
  pollTick: number;
  onDataChanged: () => void;
}

const PAGE_SIZE = 50;

export function RequestsView({
  initialModelFilter = '',
  initialProviderFilter = '',
  availableModels,
  availableProviders,
  pollTick,
  onDataChanged,
}: Props) {
  const { t } = useI18n();
  const [query, setQuery] = useState('');
  const [model, setModel] = useState(initialModelFilter);
  const [provider, setProvider] = useState(initialProviderFilter);
  const [protocol, setProtocol] = useState('');
  const [status, setStatus] = useState('');
  const [range, setRange] = useState<TimeRange>('24h');
  const [offset, setOffset] = useState(0);
  const [liveTail, setLiveTail] = useState(false);

  const [items, setItems] = useState<RequestLogListItem[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);

  const [selectedDetail, setSelectedDetail] = useState<RequestLogDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const lastPollTickRef = useRef(pollTick);
  const prevInitialModelRef = useRef(initialModelFilter);
  const prevInitialProviderRef = useRef(initialProviderFilter);

  useEffect(() => {
    if (prevInitialModelRef.current !== initialModelFilter) {
      prevInitialModelRef.current = initialModelFilter;
      setModel(initialModelFilter);
      setOffset(0);
    }
  }, [initialModelFilter]);

  useEffect(() => {
    if (prevInitialProviderRef.current !== initialProviderFilter) {
      prevInitialProviderRef.current = initialProviderFilter;
      setProvider(initialProviderFilter);
      setOffset(0);
    }
  }, [initialProviderFilter]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await getRequests({
        q: query,
        model,
        provider,
        protocol,
        status,
        range,
        limit: PAGE_SIZE,
        offset,
      });
      setItems(res.items);
      setTotal(res.total);
    } finally {
      setLoading(false);
    }
  }, [query, model, provider, protocol, status, range, offset]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (pollTick === lastPollTickRef.current) return;
    lastPollTickRef.current = pollTick;
    if (liveTail && offset === 0 && !selectedDetail && !detailLoading) {
      void load();
    }
  }, [pollTick, liveTail, offset, selectedDetail, detailLoading, load]);

  const openDetail = async (id: number) => {
    setDetailLoading(true);
    setSelectedDetail(null);
    try {
      const d = await getRequestDetail(id);
      setSelectedDetail(d);
    } finally {
      setDetailLoading(false);
    }
  };

  const handleDelete = async (id: number) => {
    await deleteRequest(id);
    setSelectedDetail(null);
    void load();
    onDataChanged();
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-[#121826]">{t('requests.title')}</h1>
          <p className="text-xs text-[#5A6577]">
            {t('requests.subtitle')}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <label className="inline-flex items-center gap-1.5 px-2.5 py-1.5 bg-white border border-[#E2E6EC] rounded-md text-xs text-[#121826] cursor-pointer">
            <input
              type="checkbox"
              checked={liveTail}
              onChange={(e) => setLiveTail(e.target.checked)}
              className="accent-[#047857]"
            />
            {t('requests.liveTail')}
          </label>
          <button
            type="button"
            onClick={() => void load()}
            disabled={loading}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-white border border-[#E2E6EC] rounded-md text-[#121826] hover:bg-[#F6F7F9]"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('requests.refresh')}
          </button>
        </div>
      </div>

      {/* Filters */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg p-3 flex flex-wrap items-center gap-2.5">
        <div className="relative flex-1 min-w-[200px]">
          <Search className="w-3.5 h-3.5 text-[#5A6577] absolute left-3 top-1/2 -translate-y-1/2" />
          <input
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setOffset(0);
            }}
            placeholder={t('requests.searchPlaceholder')}
            className="w-full pl-8 pr-3 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md focus:outline-none focus:border-[#1D4ED8]"
          />
        </div>

        <select
          value={protocol}
          onChange={(e) => {
            setProtocol(e.target.value);
            setOffset(0);
          }}
          className="px-2.5 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-[#121826]"
        >
          <option value="">{t('requests.allProtocols')}</option>
          <option value="anthropic">Anthropic</option>
          <option value="openai-chat">OpenAI Chat</option>
          <option value="openai-responses">OpenAI Responses</option>
          <option value="gemini">Gemini</option>
        </select>

        <select
          value={provider}
          onChange={(e) => {
            setProvider(e.target.value);
            setOffset(0);
          }}
          className="px-2.5 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-[#121826] max-w-[180px]"
        >
          <option value="">{t('requests.allProviders')}</option>
          {availableProviders.map((p) => (
            <option key={p} value={p}>
              {p}
            </option>
          ))}
        </select>

        <select
          value={model}
          onChange={(e) => {
            setModel(e.target.value);
            setOffset(0);
          }}
          className="px-2.5 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-[#121826] max-w-[220px]"
        >
          <option value="">{t('requests.allModels')}</option>
          {availableModels.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </select>

        <select
          value={status}
          onChange={(e) => {
            setStatus(e.target.value);
            setOffset(0);
          }}
          className="px-2.5 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-[#121826]"
        >
          <option value="">{t('requests.allStatuses')}</option>
          <option value="2xx">{t('requests.ok')}</option>
          <option value="4xx">{t('requests.clientErr')}</option>
          <option value="5xx">{t('requests.serverErr')}</option>
          <option value="err">{t('requests.anyErr')}</option>
        </select>

        <select
          value={range}
          onChange={(e) => {
            setRange(e.target.value as TimeRange);
            setOffset(0);
          }}
          className="px-2.5 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-[#121826]"
        >
          <option value="1h">{t('requests.range.1h')}</option>
          <option value="24h">{t('requests.range.24h')}</option>
          <option value="7d">{t('requests.range.7d')}</option>
          <option value="30d">{t('requests.range.30d')}</option>
          <option value="all">{t('requests.range.all')}</option>
        </select>
      </div>

      {/* Logs Table */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-[#E2E6EC] bg-[#F6F7F9] text-[11px] font-medium text-[#5A6577]">
                <th className="py-2.5 px-4">{t('requests.col.time')}</th>
                <th className="py-2.5 px-3">{t('requests.col.status')}</th>
                <th className="py-2.5 px-3">{t('requests.col.protocol')}</th>
                <th className="py-2.5 px-3">{t('requests.col.model')}</th>
                <th className="py-2.5 px-3 text-right">{t('requests.col.in')}</th>
                <th className="py-2.5 px-3 text-right">{t('requests.col.cacheRW')}</th>
                <th className="py-2.5 px-3 text-right">{t('requests.col.out')}</th>
                <th className="py-2.5 px-3 text-right">{t('requests.col.cost')}</th>
                <th className="py-2.5 px-4 text-right">{t('requests.col.latencyTtft')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#E2E6EC] text-xs">
              {items.length === 0 ? (
                <tr>
                  <td colSpan={9} className="py-10 text-center text-[#5A6577]">
                    {loading ? t('requests.loading') : t('requests.empty')}
                  </td>
                </tr>
              ) : (
                items.map((row) => (
                  <tr
                    key={row.id}
                    onClick={() => void openDetail(row.id)}
                    className="hover:bg-[#F6F7F9] cursor-pointer transition-colors"
                  >
                    <td className="py-2.5 px-4 font-mono tabular-nums text-[#5A6577] whitespace-nowrap">
                      {formatTimestamp(row.created_at)}
                    </td>
                    <td className="py-2.5 px-3 whitespace-nowrap">
                      <span
                        className={`px-1.5 py-0.5 text-[11px] font-mono font-medium rounded ${
                          row.status_code >= 200 && row.status_code < 300
                            ? 'bg-[#ECFDF5] text-[#047857]'
                            : 'bg-[#FFF1F2] text-[#BE123C]'
                        }`}
                      >
                        {row.status_code || 'ERR'}
                      </span>
                      {row.is_stream && (
                        <span className="ml-1 text-[10px] font-mono text-[#1D4ED8]">SSE</span>
                      )}
                    </td>
                    <td className="py-2.5 px-3 text-[#5A6577] whitespace-nowrap">
                      <span>{protocolLabel(row.protocol)}</span>
                      {row.provider && (
                        <span className="ml-1.5 px-1 py-0.5 text-[10px] font-mono rounded bg-[#F6F7F9] border border-[#E2E6EC] text-[#5A6577]">
                          {row.provider}
                        </span>
                      )}
                    </td>
                    <td className="py-2.5 px-3 font-mono font-medium text-[#121826] max-w-[240px] truncate">
                      <button type="button" className="max-w-full truncate text-left text-[#1D4ED8] hover:underline"
                        onClick={(event) => {
                          event.stopPropagation();
                          void openDetail(row.id);
                        }}>
                        {row.model || row.path}
                      </button>
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#121826]">
                      {formatTokens(row.input_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums whitespace-nowrap">
                      {row.cache_read_tokens > 0 || row.cache_write_tokens > 0 ? (
                        <span>
                          <span className="text-[#047857]">{formatTokens(row.cache_read_tokens)}</span>
                          {row.cache_write_tokens > 0 && (
                            <span className="text-[#B45309]"> / {formatTokens(row.cache_write_tokens)}</span>
                          )}
                        </span>
                      ) : (
                        <span className="text-[#94A3B8]">—</span>
                      )}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#121826]">
                      {formatTokens(row.output_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums font-semibold text-[#121826]">
                      {formatUSD(row.cost_usd)}
                    </td>
                    <td className="py-2.5 px-4 text-right font-mono tabular-nums text-[#5A6577] whitespace-nowrap">
                      {formatLatency(row.latency_ms)}
                      {row.ttft_ms > 0 && (
                        <span className="text-[#94A3B8]"> / {formatLatency(row.ttft_ms)}</span>
                      )}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>

        {/* Pagination */}
        <div className="px-4 py-2.5 border-t border-[#E2E6EC] bg-[#F6F7F9] flex items-center justify-between text-xs text-[#5A6577]">
          <span className="font-mono tabular-nums">
            {t('requests.showing', {
              from: total === 0 ? 0 : offset + 1,
              to: Math.min(offset + items.length, total),
              total,
            })}
          </span>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={offset === 0}
              onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
              className="p-1 rounded border border-[#E2E6EC] bg-white disabled:opacity-40 hover:bg-[#F6F7F9]"
            >
              <ChevronLeft className="w-4 h-4" />
            </button>
            <button
              type="button"
              disabled={offset + PAGE_SIZE >= total}
              onClick={() => setOffset(offset + PAGE_SIZE)}
              className="p-1 rounded border border-[#E2E6EC] bg-white disabled:opacity-40 hover:bg-[#F6F7F9]"
            >
              <ChevronRight className="w-4 h-4" />
            </button>
          </div>
        </div>
      </div>

      <LogDetailDrawer
        detail={selectedDetail}
        loading={detailLoading}
        onClose={() => {
          setSelectedDetail(null);
          setDetailLoading(false);
        }}
        onDelete={(id) => void handleDelete(id)}
      />
    </div>
  );
}
