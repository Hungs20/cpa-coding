import { useEffect, useRef, useState } from 'react';
import { Activity, Cpu, Server, Terminal } from 'lucide-react';
import type { ProviderBreakdown, RouterActivity } from '../types';
import { useI18n } from '../i18n';
import { formatLatency, formatUSD } from '../utils/format';

interface Props {
  activity?: RouterActivity;
  providers: ProviderBreakdown[];
}

interface ProviderNode {
  name: string;
  state: 'active' | 'recent' | 'idle';
  activeModel?: string;
  requests: number;
  lastLatencyMs?: number;
}

interface BrandStyle {
  accent: string;
  glow: string;
  badgeBg: string;
  badgeText: string;
}

function getProviderBrand(name: string): BrandStyle {
  const lower = name.toLowerCase();
  if (lower.includes('claude') || lower.includes('anthropic')) {
    return {
      accent: '#F59E0B',
      glow: 'rgba(245, 158, 11, 0.32)',
      badgeBg: 'bg-[#F59E0B]/15',
      badgeText: 'text-[#FBBF24]',
    };
  }
  if (lower.includes('codex') || lower.includes('openai')) {
    return {
      accent: '#10B981',
      glow: 'rgba(16, 185, 129, 0.34)',
      badgeBg: 'bg-[#10B981]/15',
      badgeText: 'text-[#34D399]',
    };
  }
  if (lower.includes('gemini') || lower.includes('antigravity') || lower.includes('vertex')) {
    return {
      accent: '#3B82F6',
      glow: 'rgba(59, 130, 246, 0.34)',
      badgeBg: 'bg-[#3B82F6]/15',
      badgeText: 'text-[#60A5FA]',
    };
  }
  if (lower.includes('copilot') || lower.includes('github')) {
    return {
      accent: '#8B5CF6',
      glow: 'rgba(139, 92, 246, 0.34)',
      badgeBg: 'bg-[#8B5CF6]/15',
      badgeText: 'text-[#A78BFA]',
    };
  }
  return {
    accent: '#06B6D4',
    glow: 'rgba(6, 182, 212, 0.34)',
    badgeBg: 'bg-[#06B6D4]/15',
    badgeText: 'text-[#22D3EE]',
  };
}

export function LiveRouterFlow({ activity, providers }: Props) {
  const { t } = useI18n();
  const canvasRef = useRef<HTMLDivElement>(null);
  const [canvasW, setCanvasW] = useState(920);

  useEffect(() => {
    const el = canvasRef.current;
    if (!el) return;
    const measure = () => {
      const w = el.clientWidth;
      if (w > 0) setCanvasW(w);
    };
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const activeList = activity?.active ?? [];
  const recentList = activity?.recent ?? [];
  const nowMs = Date.now();

  const activeByProvider = new Map<string, { count: number; model: string }>();
  for (const a of activeList) {
    const p = (a.provider || a.protocol || '(unknown)').trim();
    const cur = activeByProvider.get(p);
    activeByProvider.set(p, {
      count: (cur?.count ?? 0) + 1,
      model: a.model || cur?.model || '',
    });
  }

  const recentByProvider = new Map<string, { ageMs: number; model: string; latencyMs: number }>();
  for (const r of recentList) {
    const p = (r.provider || r.protocol || '(unknown)').trim();
    if (!recentByProvider.has(p)) {
      const ts = Date.parse(r.timestamp);
      const ageMs = Number.isNaN(ts) ? 60_000 : Math.max(0, nowMs - ts);
      recentByProvider.set(p, {
        ageMs,
        model: r.model,
        latencyMs: r.latency_ms,
      });
    }
  }

  const nodeMap = new Map<string, ProviderNode>();
  for (const pb of providers) {
    const p = pb.provider || '(unknown)';
    nodeMap.set(p, {
      name: p,
      state: 'idle',
      requests: pb.requests,
    });
  }
  for (const [p, rec] of recentByProvider.entries()) {
    const existing = nodeMap.get(p) ?? { name: p, state: 'idle', requests: 1 };
    if (rec.ageMs <= 20_000) {
      existing.state = 'recent';
    }
    existing.activeModel = rec.model || existing.activeModel;
    existing.lastLatencyMs = rec.latencyMs;
    nodeMap.set(p, existing);
  }
  for (const [p, act] of activeByProvider.entries()) {
    const existing = nodeMap.get(p) ?? { name: p, state: 'active', requests: act.count };
    existing.state = 'active';
    existing.activeModel = act.model || existing.activeModel;
    nodeMap.set(p, existing);
  }

  const rankState = { active: 0, recent: 1, idle: 2 };
  const visibleNodes = Array.from(nodeMap.values())
    .sort((a, b) => rankState[a.state] - rankState[b.state] || b.requests - a.requests)
    .slice(0, 6);

  const hasActive = activeList.length > 0;
  const hasRecent = visibleNodes.some((n) => n.state === 'recent');
  const routerAnimating = hasActive || hasRecent;
  const activeTarget =
    visibleNodes.find((n) => n.state === 'active') ?? visibleNodes.find((n) => n.state === 'recent');

  // Exact pixel geometry aligned with flex columns inside canvasRef
  const rowH = 54;
  const rowGap = 10;
  const padY = 18;
  const nodesBlockH =
    visibleNodes.length > 0 ? visibleNodes.length * rowH + (visibleNodes.length - 1) * rowGap : rowH;
  const canvasH = Math.max(188, nodesBlockH + padY * 2);
  const centerY = canvasH / 2;

  const leftColW = 204;
  const hubW = 152;
  const rightColW = 244;
  const effectiveW = Math.max(700, canvasW);
  const leftAnchorX = leftColW;
  const hubLeftX = effectiveW / 2 - hubW / 2;
  const hubRightX = effectiveW / 2 + hubW / 2;
  const rightAnchorX = effectiveW - rightColW;

  const topOffset = (canvasH - nodesBlockH) / 2;
  const inboundPath = `M ${leftAnchorX} ${centerY} C ${(leftAnchorX + hubLeftX) / 2} ${centerY}, ${(leftAnchorX + hubLeftX) / 2} ${centerY}, ${hubLeftX} ${centerY}`;

  return (
    <div className="bg-[#0B1120] border border-[#1E293B] rounded-xl text-[#E2E8F0] overflow-hidden shadow-sm">
      {/* Header */}
      <div className="px-5 py-3.5 border-b border-[#1E293B] flex flex-wrap items-center justify-between gap-2 bg-[#0F172A]/80">
        <div>
          <div className="flex items-center gap-2.5">
            <h2 className="text-sm font-semibold text-white tracking-tight">{t('flow.title')}</h2>
            <span
              className={`inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-mono font-medium border ${
                hasActive
                  ? 'bg-[#064E3B]/60 border-[#10B981]/50 text-[#34D399]'
                  : routerAnimating
                    ? 'bg-[#0C4A6E]/60 border-[#38BDF8]/40 text-[#38BDF8]'
                    : 'bg-[#1E293B] border-[#334155] text-[#94A3B8]'
              }`}
            >
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  hasActive
                    ? 'bg-[#34D399] animate-ping'
                    : routerAnimating
                      ? 'bg-[#38BDF8] animate-pulse'
                      : 'bg-[#64748B]'
                }`}
              />
              {hasActive
                ? t('flow.activeCount', { count: activeList.length })
                : activeTarget
                  ? t('flow.routing', { provider: activeTarget.name })
                  : t('flow.idle')}
            </span>
          </div>
          <p className="text-xs text-[#94A3B8] mt-0.5">{t('flow.subtitle')}</p>
        </div>
      </div>

      {/* Topology Canvas */}
      {visibleNodes.length === 0 ? (
        <div className="m-5 py-8 text-center text-xs text-[#94A3B8] border border-dashed border-[#334155] rounded-lg cpa-dot-grid">
          {t('flow.empty')}
        </div>
      ) : (
        <div className="cpa-dot-grid overflow-x-auto px-4">
          <div
            ref={canvasRef}
            className="relative min-w-[700px] w-full flex items-center justify-between"
            style={{ height: canvasH }}
          >
            {/* SVG Energy Beams & Animated Light Orbs */}
            <svg
              width={effectiveW}
              height={canvasH}
              viewBox={`0 0 ${effectiveW} ${canvasH}`}
              className="absolute inset-0 w-full h-full pointer-events-none"
            >
              <defs>
                <filter id="cpa-glow" x="-30%" y="-30%" width="160%" height="160%">
                  <feGaussianBlur stdDeviation="2.5" result="blur" />
                  <feMerge>
                    <feMergeNode in="blur" />
                    <feMergeNode in="SourceGraphic" />
                  </feMerge>
                </filter>
              </defs>

              {/* Client -> Router Beam */}
              <path
                d={inboundPath}
                fill="none"
                stroke={routerAnimating ? 'rgba(56, 189, 248, 0.35)' : 'rgba(148, 163, 184, 0.22)'}
                strokeWidth={2}
              />
              {routerAnimating && (
                <>
                  <path
                    d={inboundPath}
                    fill="none"
                    stroke={hasActive ? '#34D399' : '#38BDF8'}
                    strokeWidth={2}
                    strokeDasharray="6 6"
                    className={hasActive ? 'cpa-flow-active' : 'cpa-flow-recent'}
                  />
                  <circle
                    r={hasActive ? 4 : 3}
                    fill={hasActive ? '#34D399' : '#38BDF8'}
                    filter="url(#cpa-glow)"
                  >
                    <animateMotion
                      dur={hasActive ? '1s' : '2s'}
                      repeatCount="indefinite"
                      path={inboundPath}
                    />
                  </circle>
                </>
              )}

              {/* Router -> Provider Beams */}
              {visibleNodes.map((node, idx) => {
                const ny = topOffset + idx * (rowH + rowGap) + rowH / 2;
                const c1x = hubRightX + (rightAnchorX - hubRightX) * 0.48;
                const c2x = hubRightX + (rightAnchorX - hubRightX) * 0.52;
                const pathD = `M ${hubRightX} ${centerY} C ${c1x} ${centerY}, ${c2x} ${ny}, ${rightAnchorX} ${ny}`;
                const brand = getProviderBrand(node.name);
                const isActive = node.state === 'active';
                const isRecent = node.state === 'recent';

                return (
                  <g key={node.name}>
                    <path
                      d={pathD}
                      fill="none"
                      stroke={isActive ? brand.glow : isRecent ? brand.glow : 'rgba(148, 163, 184, 0.22)'}
                      strokeWidth={isActive ? 3 : 1.75}
                    />
                    {(isActive || isRecent) && (
                      <>
                        <path
                          d={pathD}
                          fill="none"
                          stroke={brand.accent}
                          strokeWidth={isActive ? 2.5 : 2}
                          strokeDasharray="6 6"
                          className={isActive ? 'cpa-flow-active' : 'cpa-flow-recent'}
                          filter="url(#cpa-glow)"
                        />
                        <circle
                          r={isActive ? 4 : 3}
                          fill={brand.accent}
                          filter="url(#cpa-glow)"
                        >
                          <animateMotion
                            dur={isActive ? '1.1s' : '2.2s'}
                            repeatCount="indefinite"
                            path={pathD}
                          />
                        </circle>
                      </>
                    )}
                    <circle
                      cx={rightAnchorX}
                      cy={ny}
                      r={isActive ? 4 : 3}
                      fill={isActive || isRecent ? brand.accent : '#475569'}
                    />
                  </g>
                );
              })}
            </svg>

            {/* Left: Coding Clients Node */}
            <div
              style={{ width: leftColW }}
              className="relative z-10 shrink-0 rounded-xl border border-[#334155] bg-[#0F172A]/95 p-3 shadow-lg"
            >
              <div className="flex items-center justify-between mb-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-white">
                  <Terminal className="w-3.5 h-3.5 text-[#38BDF8]" />
                  {t('flow.clients')}
                </span>
                <span className="w-2 h-2 rounded-full bg-[#10B981]" />
              </div>
              <div className="flex flex-wrap gap-1">
                {['Claude', 'Codex', 'OpenCode', 'Pi', 'DSH'].map((tag) => (
                  <span
                    key={tag}
                    className="px-1.5 py-0.5 text-[10px] font-mono rounded bg-[#1E293B] text-[#CBD5E1] border border-[#334155]"
                  >
                    {tag}
                  </span>
                ))}
              </div>
            </div>

            {/* Center: CPA Router Hub */}
            <div
              style={{ width: hubW }}
              className={`relative z-10 shrink-0 rounded-xl border px-3 py-3 text-center transition-all bg-[#0F172A] ${
                hasActive
                  ? 'border-[#10B981] cpa-router-pulse'
                  : routerAnimating
                    ? 'border-[#38BDF8]/70 shadow-[0_0_24px_rgba(56,189,248,0.22)]'
                    : 'border-[#334155]'
              }`}
            >
              <div className="inline-flex items-center justify-center gap-1.5 text-xs font-semibold text-white">
                <Cpu className={`w-4 h-4 ${hasActive ? 'text-[#34D399]' : 'text-[#38BDF8]'}`} />
                {t('flow.router')}
              </div>
              <div className="text-[10px] font-mono text-[#94A3B8] mt-1">
                {t('flow.gatewaySub')}
              </div>
            </div>

            {/* Right: Provider Nodes */}
            <div
              style={{ width: rightColW }}
              className="relative z-10 shrink-0 flex flex-col justify-center"
            >
              <div className="flex flex-col gap-[10px]">
                {visibleNodes.map((node) => {
                  const brand = getProviderBrand(node.name);
                  const isActive = node.state === 'active';
                  const isRecent = node.state === 'recent';

                  return (
                    <div
                      key={node.name}
                      style={{
                        height: rowH,
                        boxShadow: isActive ? `0 0 18px ${brand.glow}` : undefined,
                        borderColor: isActive || isRecent ? brand.accent : undefined,
                      }}
                      className={`px-3 rounded-lg border flex items-center justify-between gap-2 transition-all ${
                        isActive || isRecent ? 'bg-[#0F172A]' : 'border-[#334155] bg-[#0F172A]/85'
                      }`}
                    >
                      <div className="min-w-0 flex items-center gap-2">
                        <span
                          className={`w-6 h-6 rounded-md flex items-center justify-center shrink-0 ${brand.badgeBg} ${brand.badgeText}`}
                        >
                          {isActive ? (
                            <Activity className="w-3.5 h-3.5 animate-pulse" />
                          ) : (
                            <Server className="w-3.5 h-3.5" />
                          )}
                        </span>
                        <div className="min-w-0">
                          <div className="text-xs font-mono font-semibold text-white truncate">
                            {node.name}
                          </div>
                          <div className="text-[10px] font-mono text-[#94A3B8] truncate">
                            {node.activeModel || t('flow.reqs', { count: node.requests })}
                          </div>
                        </div>
                      </div>
                      <span className="shrink-0 px-1.5 py-0.5 rounded bg-[#1E293B] border border-[#334155] text-[10px] font-mono text-[#CBD5E1] tabular-nums">
                        {node.requests}
                      </span>
                    </div>
                  );
                })}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Recent Hops Ticker */}
      {(activeList.length > 0 || recentList.length > 0) && (
        <div className="px-5 py-2.5 border-t border-[#1E293B] bg-[#0F172A]/60 flex flex-wrap items-center gap-2 text-[11px] font-mono">
          <span className="text-[#94A3B8] font-sans font-medium">{t('flow.recentTitle')}:</span>
          {activeList.slice(0, 2).map((a) => (
            <span
              key={a.trace_id}
              className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded bg-[#064E3B]/50 border border-[#10B981]/40 text-[#34D399]"
            >
              <span className="w-1.5 h-1.5 rounded-full bg-[#34D399] animate-ping" />
              {a.provider || a.protocol} → {a.model || '...'}
            </span>
          ))}
          {recentList.slice(0, 4).map((r, i) => (
            <span
              key={i}
              className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded bg-[#1E293B] border border-[#334155] text-[#CBD5E1]"
            >
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  r.status_code >= 200 && r.status_code < 300 ? 'bg-[#10B981]' : 'bg-[#F43F5E]'
                }`}
              />
              <span className="text-white font-medium">{r.provider || r.protocol}</span>
              <span className="text-[#94A3B8]">→ {r.model}</span>
              <span className="text-[#94A3B8]">· {formatLatency(r.latency_ms)}</span>
              {r.cost_usd > 0 && <span className="text-[#38BDF8]">· {formatUSD(r.cost_usd)}</span>}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
