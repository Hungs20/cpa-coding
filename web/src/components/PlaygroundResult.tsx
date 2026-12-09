import { useMemo, useState } from 'react';
import { Check, Copy, GitBranch } from 'lucide-react';
import { useI18n } from '../i18n';
import type { PlaygroundAttempt, PlaygroundPayload, PlaygroundToolCall, PlaygroundUsage } from '../api';
import type { ModelPricing } from '../types';
import { formatLatency, formatTokens, prettyJSON } from '../utils/format';

export interface PlaygroundRun {
  id: string;
  payload: PlaygroundPayload;
  model: string;
  output: string;
  tools: PlaygroundToolCall[];
  attempts: PlaygroundAttempt[];
  error?: string;
  elapsed?: number;
  firstOutput?: number;
  finishReason?: string;
  usage?: PlaygroundUsage;
  price?: ModelPricing;
  stopped?: boolean;
}

type Panel = 'result' | 'tools' | 'attempts' | 'payload';

export function PlaygroundResult({ run, pending, title }: { run: PlaygroundRun | null; pending?: boolean; title: string }) {
  const { t } = useI18n();
  const [panel, setPanel] = useState<Panel>('result');
  const [copyStatus, setCopyStatus] = useState<'copied' | 'failed'>();
  const usage = run?.usage;
  const price = run?.price;
  const cached = Math.min(usage?.prompt_tokens ?? 0, usage?.prompt_tokens_details?.cached_tokens ?? 0);
  const cost = usage?.prompt_tokens !== undefined && usage.completion_tokens !== undefined && price
    ? ((usage.prompt_tokens - cached) * price.input_per_1m + cached * price.cache_read_per_1m +
       usage.completion_tokens * price.output_per_1m) / 1_000_000
    : undefined;
  const metrics = [
    [t('playground.firstOutput'), run?.firstOutput === undefined ? '—' : `${run.firstOutput} ms`],
    [t('playground.duration'), run?.elapsed === undefined ? '—' : formatLatency(run.elapsed)],
    [t('playground.input'), usage?.prompt_tokens === undefined ? '—' : formatTokens(usage.prompt_tokens)],
    [t('playground.output'), usage?.completion_tokens === undefined ? '—' : formatTokens(usage.completion_tokens)],
    [t('playground.estimate'), cost === undefined ? '—' : `$${cost.toFixed(6)}`],
  ];
  const panels = [
    ['result', t('playground.result'), undefined],
    ['tools', t('playground.tools'), run?.tools.length],
    ['attempts', t('playground.fallback'), run?.attempts.length],
    ['payload', t('playground.payload'), undefined],
  ] as const;
  const payload = run?.payload;
  const rawPayload = useMemo(() => panel === 'payload' && payload ? JSON.stringify(payload, null, 2) : '', [panel, payload]);
  const copyValue = panel === 'payload' ? rawPayload : panel === 'result' ? run?.output : '';

  const copy = async () => {
    if (!copyValue) return;
    try {
      await navigator.clipboard.writeText(copyValue);
      setCopyStatus('copied');
    } catch {
      setCopyStatus('failed');
    }
  };

  return (
    <section className="min-w-0 overflow-hidden rounded-lg border border-[#E2E6EC] bg-white">
      <header className="flex items-start justify-between gap-3 border-b border-[#E2E6EC] px-4 py-3">
        <div className="min-w-0">
          <h2 className="text-sm font-semibold">{title}</h2>
          {run && <p className="mt-0.5 break-all font-mono text-xs text-[#5A6577]">
            {run.payload.model}{run.model !== run.payload.model ? ` → ${run.model}` : ''}
          </p>}
        </div>
        {run && (
          <span className={`shrink-0 rounded-full px-2 py-1 text-[10px] font-medium ${pending
            ? 'bg-[#EFF6FF] text-[#1D4ED8]'
            : run.error ? 'bg-[#FFF1F2] text-[#BE123C]' : 'bg-[#F6F7F9] text-[#5A6577]'}`}>
            {pending ? t('playground.runningStatus') : run.error ? t('playground.failed') : run.stopped ? t('playground.stoppedStatus') : t('playground.completed')}
          </span>
        )}
      </header>
      {run && (
        <dl className="grid grid-cols-3 gap-px border-b border-[#E2E6EC] bg-[#E2E6EC] sm:grid-cols-5">
          {metrics.map(([label, value]) => (
            <div key={label} className="min-w-0 bg-[#F6F7F9] px-2.5 py-2.5">
              <dt className="text-[10px] leading-4 text-[#5A6577]">{label}</dt>
              <dd className="break-all font-mono text-xs font-semibold tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
      )}
      <div className="flex flex-wrap items-center justify-between gap-1 border-b border-[#E2E6EC] px-2">
        <nav className="flex flex-wrap gap-0.5" aria-label={title}>
          {panels.map(([id, label, count]) => (
            <button key={id} type="button" aria-pressed={panel === id} onClick={() => { setPanel(id); setCopyStatus(undefined); }}
              className={`border-b-2 px-2 py-2.5 text-[11px] font-medium ${panel === id
                ? 'border-[#1D4ED8] text-[#1D4ED8]' : 'border-transparent text-[#5A6577] hover:text-[#121826]'}`}>
              {label}{count ? ` (${count})` : ''}
            </button>
          ))}
        </nav>
        {copyValue && <button type="button" onClick={() => void copy()}
          className="inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] font-medium text-[#5A6577] hover:bg-[#F6F7F9]">
          {copyStatus === 'copied' ? <Check size={13} aria-hidden="true" /> : <Copy size={13} aria-hidden="true" />}
          {t(copyStatus === 'copied' ? 'playground.copied' : copyStatus === 'failed' ? 'playground.copyFailed' : 'playground.copy')}
        </button>}
      </div>
      {(panel === 'result' || panel === 'payload') && (
        <pre className="min-h-56 max-h-[60vh] overflow-auto whitespace-pre-wrap break-words bg-[#121826] p-4 text-[13px] leading-6 text-[#E8EDF6]">
          {panel === 'payload' ? rawPayload || t('playground.empty') :
            run?.output || (pending ? t('playground.running') : run?.stopped ? t('playground.stopped') : run?.tools.length ? t('playground.toolOnly') : run ? t('playground.noText') : t('playground.empty'))}
        </pre>
      )}
      {panel === 'tools' && (
        <div className="min-h-56 max-h-[60vh] space-y-3 overflow-auto p-4">
          <p className="text-xs text-[#5A6577]">{t('playground.toolPreview')}</p>
          {run?.tools.length ? run.tools.map((tool) => (
            <article key={tool.index} className="rounded-md border border-[#E2E6EC]">
              <h3 className="break-all px-3 py-2 font-mono text-xs font-semibold">{tool.name || `#${tool.index + 1}`}</h3>
              <pre className="overflow-auto whitespace-pre-wrap break-words bg-[#F6F7F9] px-3 py-2 text-xs">{prettyJSON(tool.arguments)}</pre>
            </article>
          )) : <p className="text-sm text-[#5A6577]">{t('playground.noTools')}</p>}
        </div>
      )}
      {panel === 'attempts' && (
        <div className="min-h-56 max-h-[60vh] overflow-auto p-4">
          {run?.attempts.length ? (
            <ol className="divide-y divide-[#E2E6EC]">
              {run.attempts.map((attempt, index) => (
                <li key={index} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 py-3 text-xs">
                  <GitBranch className="h-3.5 w-3.5 shrink-0 self-center text-[#1D4ED8]" aria-hidden="true" />
                  <span className="min-w-0 break-all font-mono font-medium">{attempt.model}</span>
                  {attempt.provider && <span className="text-[#5A6577]">{attempt.provider}</span>}
                  <span className="ml-auto font-mono text-[#5A6577]">{attempt.status || '—'} · {attempt.latency_ms} ms</span>
                  {attempt.code && <span className="break-all text-[#BE123C]">{attempt.code}</span>}
                </li>
              ))}
            </ol>
          ) : <p className="text-sm text-[#5A6577]">{t('playground.noAttempts')}</p>}
        </div>
      )}
      {run?.error && <p role="alert" className="break-words bg-[#FFF1F2] p-3 text-sm text-[#BE123C]">{run.error}</p>}
      {(run?.finishReason || usage?.total_tokens !== undefined) && (
        <footer className="flex flex-wrap gap-x-3 gap-y-1 border-t border-[#E2E6EC] px-4 py-2 text-[11px] text-[#5A6577]">
          {run?.finishReason && <span className="font-mono">{run.finishReason}</span>}
          {usage?.total_tokens !== undefined && <span>{formatTokens(usage.total_tokens)} tokens</span>}
          {usage?.prompt_tokens_details?.cached_tokens !== undefined && <span>{t('playground.cached', { count: formatTokens(cached) })}</span>}
        </footer>
      )}
    </section>
  );
}
