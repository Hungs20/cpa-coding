import { useState } from 'react';
import type { TimeSeriesPoint } from '../types';
import { useI18n } from '../i18n';
import { formatBucketLabel, formatTokens, formatUSD } from '../utils/format';

interface Props {
  points: TimeSeriesPoint[];
  bucketType: string;
}

export function TelemetryChart({ points, bucketType }: Props) {
  const { t } = useI18n();
  const [mode, setMode] = useState<'tokens' | 'cost'>('tokens');
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  const width = 880;
  const height = 240;
  const padLeft = 56;
  const padRight = 16;
  const padTop = 16;
  const padBottom = 28;
  const chartW = width - padLeft - padRight;
  const chartH = height - padTop - padBottom;

  const maxVal = (() => {
    if (points.length === 0) return 1;
    let m = 0;
    for (const pt of points) {
      const v =
        mode === 'tokens'
          ? pt.input_tokens + pt.cache_read_tokens + pt.cache_write_tokens + pt.output_tokens
          : pt.cost_usd;
      if (v > m) m = v;
    }
    return m > 0 ? m * 1.12 : 1;
  })();

  const barCount = Math.max(points.length, 1);
  const slotW = chartW / barCount;
  const barW = Math.min(28, Math.max(6, slotW * 0.62));

  const yTicks = [0, 0.25, 0.5, 0.75, 1];
  const hovered = hoverIdx !== null && points[hoverIdx] ? points[hoverIdx] : null;

  return (
    <div className="bg-white border border-[#E2E6EC] rounded-lg p-5">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
        <div>
          <h2 className="text-sm font-semibold text-[#121826]">
            {mode === 'tokens' ? t('chart.tokenVolume') : t('chart.spendOverTime')}
          </h2>
          <p className="text-xs text-[#5A6577] mt-0.5">
            {mode === 'tokens' ? t('chart.tokenSub') : t('chart.costSub')}
          </p>
        </div>

        <div className="flex items-center gap-3">
          {mode === 'tokens' && (
            <div className="hidden sm:flex items-center gap-3 text-xs text-[#5A6577]">
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 rounded-xs bg-[#1D4ED8]" /> {t('chart.input')}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 rounded-xs bg-[#047857]" /> {t('chart.cacheRead')}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 rounded-xs bg-[#D97706]" /> {t('chart.cacheWrite')}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 rounded-xs bg-[#64748B]" /> {t('chart.output')}
              </span>
            </div>
          )}

          <div className="inline-flex rounded-md border border-[#E2E6EC] bg-[#F6F7F9] p-0.5">
            <button
              type="button"
              onClick={() => setMode('tokens')}
              className={`px-2.5 py-1 text-xs font-medium rounded transition-colors ${
                mode === 'tokens'
                  ? 'bg-white text-[#121826] shadow-xs'
                  : 'text-[#5A6577] hover:text-[#121826]'
              }`}
            >
              {t('chart.tokens')}
            </button>
            <button
              type="button"
              onClick={() => setMode('cost')}
              className={`px-2.5 py-1 text-xs font-medium rounded transition-colors ${
                mode === 'cost'
                  ? 'bg-white text-[#121826] shadow-xs'
                  : 'text-[#5A6577] hover:text-[#121826]'
              }`}
            >
              {t('chart.cost')}
            </button>
          </div>
        </div>
      </div>

      {points.length === 0 ? (
        <div className="h-[240px] flex items-center justify-center text-sm text-[#5A6577] border border-dashed border-[#E2E6EC] rounded-md">
          {t('chart.empty')}
        </div>
      ) : (
        <div className="relative">
          <svg
            viewBox={`0 0 ${width} ${height}`}
            className="w-full h-[240px] select-none overflow-visible"
            onMouseLeave={() => setHoverIdx(null)}
          >
            {/* Horizontal grid lines */}
            {yTicks.map((t) => {
              const y = padTop + chartH - t * chartH;
              const val = maxVal * t;
              return (
                <g key={t}>
                  <line
                    x1={padLeft}
                    y1={y}
                    x2={width - padRight}
                    y2={y}
                    stroke="#E2E6EC"
                    strokeDasharray={t === 0 ? undefined : '3 3'}
                    strokeWidth={1}
                  />
                  <text
                    x={padLeft - 8}
                    y={y + 3}
                    textAnchor="end"
                    className="fill-[#5A6577] text-[10px] font-mono tabular-nums"
                  >
                    {mode === 'tokens' ? formatTokens(Math.round(val)) : formatUSD(val)}
                  </text>
                </g>
              );
            })}

            {/* Bars */}
            {points.map((pt, i) => {
              const cx = padLeft + i * slotW + slotW / 2;
              const x = cx - barW / 2;
              const isHover = hoverIdx === i;

              if (mode === 'cost') {
                const barH = Math.max(2, (pt.cost_usd / maxVal) * chartH);
                const y = padTop + chartH - barH;
                return (
                  <g
                    key={pt.bucket}
                    onMouseEnter={() => setHoverIdx(i)}
                    className="cursor-pointer"
                  >
                    <rect
                      x={padLeft + i * slotW}
                      y={padTop}
                      width={slotW}
                      height={chartH}
                      fill={isHover ? 'rgba(29, 78, 216, 0.05)' : 'transparent'}
                    />
                    <rect
                      x={x}
                      y={y}
                      width={barW}
                      height={barH}
                      rx={2}
                      fill={isHover ? '#1E40AF' : '#1D4ED8'}
                    />
                  </g>
                );
              }

              const segs = [
                { v: pt.cache_read_tokens, color: '#047857' },
                { v: pt.input_tokens, color: '#1D4ED8' },
                { v: pt.cache_write_tokens, color: '#D97706' },
                { v: pt.output_tokens, color: '#64748B' },
              ];
              let currentY = padTop + chartH;

              return (
                <g
                  key={pt.bucket}
                  onMouseEnter={() => setHoverIdx(i)}
                  className="cursor-pointer"
                >
                  <rect
                    x={padLeft + i * slotW}
                    y={padTop}
                    width={slotW}
                    height={chartH}
                    fill={isHover ? 'rgba(29, 78, 216, 0.05)' : 'transparent'}
                  />
                  {segs.map((seg, idx) => {
                    if (seg.v <= 0) return null;
                    const segH = Math.max(1.5, (seg.v / maxVal) * chartH);
                    currentY -= segH;
                    return (
                      <rect
                        key={idx}
                        x={x}
                        y={currentY}
                        width={barW}
                        height={segH}
                        fill={seg.color}
                        opacity={hoverIdx !== null && !isHover ? 0.55 : 1}
                      />
                    );
                  })}
                </g>
              );
            })}

            {/* X-axis labels (show up to ~8 evenly spaced labels) */}
            {points.map((pt, i) => {
              const step = Math.max(1, Math.ceil(points.length / 8));
              if (i % step !== 0 && i !== points.length - 1) return null;
              const cx = padLeft + i * slotW + slotW / 2;
              return (
                <text
                  key={`lbl-${pt.bucket}`}
                  x={cx}
                  y={height - 6}
                  textAnchor="middle"
                  className="fill-[#5A6577] text-[10px] font-mono tabular-nums"
                >
                  {formatBucketLabel(pt.bucket, bucketType)}
                </text>
              );
            })}
          </svg>

          {hovered && hoverIdx !== null && (
            <div className="mt-2 flex flex-wrap items-center gap-x-5 gap-y-1 px-3 py-2 bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-xs font-mono tabular-nums">
              <span className="font-semibold text-[#121826]">
                {formatBucketLabel(hovered.bucket, bucketType)}
              </span>
              <span className="text-[#5A6577]">{t('chart.req', { count: hovered.requests })}</span>
              <span className="text-[#1D4ED8]">In: {formatTokens(hovered.input_tokens)}</span>
              <span className="text-[#047857]">Cache R: {formatTokens(hovered.cache_read_tokens)}</span>
              <span className="text-[#D97706]">Cache W: {formatTokens(hovered.cache_write_tokens)}</span>
              <span className="text-[#475569]">Out: {formatTokens(hovered.output_tokens)}</span>
              <span className="font-semibold text-[#121826]">Cost: {formatUSD(hovered.cost_usd)}</span>
              {hovered.cache_savings_usd > 0 && (
                <span className="text-[#047857]">Saved: {formatUSD(hovered.cache_savings_usd)}</span>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
