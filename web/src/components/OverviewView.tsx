import { useState } from 'react';
import { RefreshCw, DollarSign, Cpu, Zap, Activity } from 'lucide-react';
import type { OverviewResponse } from '../types';
import { useI18n } from '../i18n';
import {
  formatExactNumber,
  formatLatency,
  formatPercent,
  formatTokens,
  formatUSD,
} from '../utils/format';
import { LiveRouterFlow } from './LiveRouterFlow';
import { TelemetryChart } from './TelemetryChart';

interface Props {
  data: OverviewResponse | null;
  loading: boolean;
  onRefresh: () => void;
  onSelectModel: (model: string) => void;
  onSelectProvider: (provider: string) => void;
}

export function OverviewView({
  data,
  loading,
  onRefresh,
  onSelectModel,
  onSelectProvider,
}: Props) {
  const { t } = useI18n();
  const [breakdownMode, setBreakdownMode] = useState<'model' | 'provider'>('model');
  const stats = data?.stats;
  const breakdown = data?.model_breakdown ?? [];
  const providerBreakdown = data?.provider_breakdown ?? [];
  const series = data?.time_series ?? [];

  const errorRate =
    stats && stats.total_requests > 0 ? stats.error_count / stats.total_requests : 0;

  return (
    <div className="space-y-5">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-[#121826]">{t('overview.title')}</h1>
          <p className="text-xs text-[#5A6577]">
            {t('overview.subtitle')}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={onRefresh}
            disabled={loading}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-white border border-[#E2E6EC] rounded-md text-[#121826] hover:bg-[#F6F7F9] disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('overview.refresh')}
          </button>
        </div>
      </div>

      {/* 4 Metric Tiles */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        {/* Spend */}
        <div className="bg-white border border-[#E2E6EC] rounded-lg p-4">
          <div className="flex items-center justify-between text-xs text-[#5A6577] mb-2">
            <span>{t('overview.estimatedSpend')}</span>
            <DollarSign className="w-4 h-4 text-[#1D4ED8]" />
          </div>
          <div className="text-2xl font-semibold font-mono tabular-nums text-[#121826]">
            {formatUSD(stats?.total_cost_usd ?? 0)}
          </div>
          <div className="mt-2 flex items-center gap-2 text-xs">
            <span className="inline-flex items-center px-2 py-0.5 rounded bg-[#ECFDF5] text-[#047857] font-mono tabular-nums font-medium">
              {t('overview.saved', { amount: formatUSD(stats?.total_cache_savings_usd ?? 0) })}
            </span>
            <span className="text-[#5A6577]">{t('overview.viaCache')}</span>
          </div>
        </div>

        {/* Tokens */}
        <div className="bg-white border border-[#E2E6EC] rounded-lg p-4">
          <div className="flex items-center justify-between text-xs text-[#5A6577] mb-2">
            <span>{t('overview.totalTokens')}</span>
            <Cpu className="w-4 h-4 text-[#1D4ED8]" />
          </div>
          <div className="text-2xl font-semibold font-mono tabular-nums text-[#121826]">
            {formatTokens(stats?.total_tokens ?? 0)}
          </div>
          <div className="mt-2 grid grid-cols-2 gap-x-2 gap-y-0.5 text-[11px] font-mono tabular-nums text-[#5A6577]">
            <span>In: {formatTokens(stats?.total_input_tokens ?? 0)}</span>
            <span>Out: {formatTokens(stats?.total_output_tokens ?? 0)}</span>
            <span className="text-[#047857]">CR: {formatTokens(stats?.total_cache_read_tokens ?? 0)}</span>
            <span className="text-[#B45309]">CW: {formatTokens(stats?.total_cache_write_tokens ?? 0)}</span>
          </div>
        </div>

        {/* Cache Hit Rate */}
        <div className="bg-white border border-[#E2E6EC] rounded-lg p-4">
          <div className="flex items-center justify-between text-xs text-[#5A6577] mb-2">
            <span>{t('overview.cacheHitRate')}</span>
            <Zap className="w-4 h-4 text-[#047857]" />
          </div>
          <div className="text-2xl font-semibold font-mono tabular-nums text-[#047857]">
            {formatPercent(stats?.cache_hit_rate ?? 0)}
          </div>
          <div className="mt-2.5">
            <div className="h-1.5 w-full bg-[#E2E6EC] rounded-full overflow-hidden">
              <div
                className="h-full bg-[#047857] rounded-full transition-all"
                style={{ width: `${Math.min(100, (stats?.cache_hit_rate ?? 0) * 100)}%` }}
              />
            </div>
            <div className="mt-1.5 text-[11px] font-mono tabular-nums text-[#5A6577]">
              {t('overview.cachedTokensRead', { count: formatExactNumber(stats?.total_cache_read_tokens ?? 0) })}
            </div>
          </div>
        </div>

        {/* Requests & Latency */}
        <div className="bg-white border border-[#E2E6EC] rounded-lg p-4">
          <div className="flex items-center justify-between text-xs text-[#5A6577] mb-2">
            <span>{t('overview.requestsLatency')}</span>
            <Activity className="w-4 h-4 text-[#1D4ED8]" />
          </div>
          <div className="flex items-baseline gap-2.5">
            <span className="text-2xl font-semibold font-mono tabular-nums text-[#121826]">
              {formatExactNumber(stats?.total_requests ?? 0)}
            </span>
            {(stats?.error_count ?? 0) > 0 && (
              <span className="px-1.5 py-0.5 text-[11px] font-mono tabular-nums rounded bg-[#FFF1F2] text-[#BE123C] font-medium">
                {t('overview.err', { count: stats?.error_count ?? 0 })} ({formatPercent(errorRate)})
              </span>
            )}
          </div>
          <div className="mt-2 flex items-center gap-3 text-[11px] font-mono tabular-nums text-[#5A6577]">
            <span>{t('overview.avg')} {formatLatency(stats?.avg_latency_ms ?? 0)}</span>
            <span>{t('overview.ttft')} {formatLatency(stats?.avg_ttft_ms ?? 0)}</span>
          </div>
        </div>
      </div>

      {/* Live Animated Router Flow */}
      <LiveRouterFlow activity={data?.router_activity} providers={providerBreakdown} />

      {/* Time-Series Chart */}
      <TelemetryChart points={series} bucketType={data?.bucket ?? 'hour'} />

      {/* Model / Provider Breakdown Table */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-[#E2E6EC] flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-sm font-semibold text-[#121826]">{t('overview.modelBreakdown')}</h2>
            <p className="text-xs text-[#5A6577]">
              {breakdownMode === 'model' ? t('overview.modelBreakdownSub') : t('overview.providerBreakdownSub')}
            </p>
          </div>
          <div className="flex items-center gap-3">
            <div className="inline-flex rounded-md border border-[#E2E6EC] bg-[#F6F7F9] p-0.5 text-xs">
              <button
                type="button"
                onClick={() => setBreakdownMode('model')}
                className={`px-2.5 py-1 rounded font-medium transition-colors ${
                  breakdownMode === 'model'
                    ? 'bg-white text-[#121826] shadow-xs'
                    : 'text-[#5A6577] hover:text-[#121826]'
                }`}
              >
                {t('overview.byModel')}
              </button>
              <button
                type="button"
                onClick={() => setBreakdownMode('provider')}
                className={`px-2.5 py-1 rounded font-medium transition-colors ${
                  breakdownMode === 'provider'
                    ? 'bg-white text-[#121826] shadow-xs'
                    : 'text-[#5A6577] hover:text-[#121826]'
                }`}
              >
                {t('overview.byProvider')}
              </button>
            </div>
            <span className="text-xs font-mono text-[#5A6577]">
              {breakdownMode === 'model'
                ? t('overview.modelsCount', { count: breakdown.length })
                : t('overview.providersCount', { count: providerBreakdown.length })}
            </span>
          </div>
        </div>

        {(breakdownMode === 'model' ? breakdown.length : providerBreakdown.length) === 0 ? (
          <div className="p-8 text-center text-sm text-[#5A6577]">
            {t('overview.noData')}
          </div>
        ) : breakdownMode === 'model' ? (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="border-b border-[#E2E6EC] bg-[#F6F7F9] text-[11px] font-medium text-[#5A6577]">
                  <th className="py-2.5 px-4">{t('overview.col.model')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.requests')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.input')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.cacheRead')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.cacheWrite')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.output')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.cacheHit')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.avgLatency')}</th>
                  <th className="py-2.5 px-4 text-right">{t('overview.col.spend')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#E2E6EC] text-xs">
                {breakdown.map((row) => (
                  <tr
                    key={row.model}
                    onClick={() => onSelectModel(row.model === '(unknown)' ? '' : row.model)}
                    className="hover:bg-[#F6F7F9] cursor-pointer transition-colors"
                  >
                    <td className="py-2.5 px-4 font-mono font-medium text-[#121826]">
                      {row.model}
                      {row.errors > 0 && (
                        <span className="ml-2 px-1.5 py-0.5 text-[10px] rounded bg-[#FFF1F2] text-[#BE123C]">
                          {t('overview.err', { count: row.errors })}
                        </span>
                      )}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#121826]">
                      {formatExactNumber(row.requests)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {formatTokens(row.input_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#047857]">
                      {formatTokens(row.cache_read_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#B45309]">
                      {formatTokens(row.cache_write_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {formatTokens(row.output_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#047857]">
                      {formatPercent(row.cache_hit_rate)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {formatLatency(row.avg_latency_ms)}
                    </td>
                    <td className="py-2.5 px-4 text-right font-mono tabular-nums font-semibold text-[#121826]">
                      {formatUSD(row.cost_usd)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="border-b border-[#E2E6EC] bg-[#F6F7F9] text-[11px] font-medium text-[#5A6577]">
                  <th className="py-2.5 px-4">{t('overview.col.provider')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.models')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.requests')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.input')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.cacheRead')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.cacheWrite')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.output')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.cacheHit')}</th>
                  <th className="py-2.5 px-3 text-right">{t('overview.col.avgLatency')}</th>
                  <th className="py-2.5 px-4 text-right">{t('overview.col.spend')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#E2E6EC] text-xs">
                {providerBreakdown.map((row) => (
                  <tr
                    key={row.provider}
                    onClick={() => onSelectProvider(row.provider === '(unknown)' ? '' : row.provider)}
                    className="hover:bg-[#F6F7F9] cursor-pointer transition-colors"
                  >
                    <td className="py-2.5 px-4 font-mono font-medium text-[#121826]">
                      {row.provider}
                      {row.errors > 0 && (
                        <span className="ml-2 px-1.5 py-0.5 text-[10px] rounded bg-[#FFF1F2] text-[#BE123C]">
                          {t('overview.err', { count: row.errors })}
                        </span>
                      )}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {row.models_count}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#121826]">
                      {formatExactNumber(row.requests)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {formatTokens(row.input_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#047857]">
                      {formatTokens(row.cache_read_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#B45309]">
                      {formatTokens(row.cache_write_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {formatTokens(row.output_tokens)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#047857]">
                      {formatPercent(row.cache_hit_rate)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#5A6577]">
                      {formatLatency(row.avg_latency_ms)}
                    </td>
                    <td className="py-2.5 px-4 text-right font-mono tabular-nums font-semibold text-[#121826]">
                      {formatUSD(row.cost_usd)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
