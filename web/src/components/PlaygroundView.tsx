import { useEffect, useRef, useState } from 'react';
import { FlaskConical, GitCompareArrows, Play, Plus, Square, Trash2 } from 'lucide-react';
import { getAvailableModels, getCombos, getPlaygroundTrace, runPlayground } from '../api';
import type { PlaygroundMessage, PlaygroundPayload } from '../api';
import type { AvailableModel } from '../types';
import { useI18n, type I18nKey } from '../i18n';
import { ModelCombobox } from './ModelCombobox';
import { PlaygroundResult, type PlaygroundRun } from './PlaygroundResult';

type DraftMessage = PlaygroundMessage & { id: number };
const field = 'w-full rounded-md border border-[#E2E6EC] bg-white px-3 py-2 text-sm focus:outline-none focus:border-[#1D4ED8]';
const roleLabel: Record<PlaygroundMessage['role'], I18nKey> = {
  system: 'playground.system', user: 'playground.user', assistant: 'playground.assistant',
};
const fixtureTools = JSON.stringify([{
  type: 'function',
  function: {
    name: 'read_file',
    description: 'Read a file from the example workspace',
    parameters: { type: 'object', properties: { path: { type: 'string' } }, required: ['path'] },
  },
}], null, 2);
const templates = [
  { label: 'playground.templateDebug', system: 'Identify the root cause and propose the smallest fix with a regression test.', prompt: 'Debug this function. An empty array is incorrectly treated as a successful input.\n\n```ts\nfunction average(values: number[]) {\n  return values.reduce((sum, value) => sum + value, 0) / values.length;\n}\n```' },
  { label: 'playground.templateReview', system: 'Review for behavioral regressions. Rank concrete findings and suggest the smallest correction.', prompt: 'Review this change. A timeout now resolves as success. Identify what the caller would observe.\n\n```diff\n- throw new Error("request timed out");\n+ return [];\n```' },
  { label: 'playground.templateTool', system: 'Use the read_file function when asked to inspect a file.', prompt: 'Read src/main.ts before proposing any edits.', tools: fixtureTools },
] as const;

function mergeRunTools(run: PlaygroundRun, tools: PlaygroundRun['tools']) {
  const merged = new Map(run.tools.map((tool) => [tool.index, tool]));
  for (const tool of tools) {
    const current = merged.get(tool.index);
    merged.set(tool.index, {
      index: tool.index,
      name: (current?.name ?? '') + tool.name,
      arguments: (current?.arguments ?? '') + tool.arguments,
    });
  }
  return [...merged.values()].sort((a, b) => a.index - b.index);
}

export function PlaygroundView({ model, onModelChange, knownModels }: {
  model: string;
  onModelChange: (model: string) => void;
  knownModels: string[];
}) {
  const { t } = useI18n();
  const [messages, setMessages] = useState<DraftMessage[]>([{ id: 1, role: 'user', content: '' }]);
  const nextMessage = useRef(2);
  const [toolJSON, setToolJSON] = useState('');
  const [temperature, setTemperature] = useState('');
  const [maxTokens, setMaxTokens] = useState('');
  const [apiKey, setApiKey] = useState(() => {
    try { return localStorage.getItem('cpa-coding.client-api-key') ?? ''; } catch { return ''; }
  });
  const [stream, setStream] = useState(true);
  const [catalog, setCatalog] = useState<AvailableModel[]>([]);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [run, setRun] = useState<PlaygroundRun | null>(null);
  const [previous, setPrevious] = useState<PlaygroundRun | null>(null);
  const [compare, setCompare] = useState(false);
  const active = useRef<AbortController | null>(null);

  useEffect(() => {
    let ignore = false;
    void Promise.allSettled([getAvailableModels(), getCombos()]).then(([models, combos]) => {
      if (ignore) return;
      setCatalog([
        ...(models.status === 'fulfilled' ? models.value.items : []),
        ...(combos.status === 'fulfilled' ? combos.value.items
          .filter((route) => route.enabled && route.targets.some((target) => target.enabled !== false))
          .map((route) => ({ model: route.name, providers: ['Combo'] })) : []),
      ]);
    });
    return () => {
      ignore = true;
      active.current?.abort();
      active.current = null;
    };
  }, []);

  const models = Array.from(new Map(
    [...knownModels.map((name) => ({ model: name, providers: [] })), ...catalog]
      .map((item) => [item.model, item]),
  ).values());

  const useTemplate = (template: typeof templates[number]) => {
    setMessages([
      { id: nextMessage.current++, role: 'system', content: template.system },
      { id: nextMessage.current++, role: 'user', content: template.prompt },
    ]);
    setToolJSON('tools' in template ? template.tools : '');
  };

  const updateMessage = (id: number, update: Partial<PlaygroundMessage>) => {
    setMessages((prev) => prev.map((message) => message.id === id ? { ...message, ...update } : message));
  };

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (active.current) return;
    setError('');
    const inputMessages = messages.filter((message) => message.content.trim()).map(({ role, content }) => ({ role, content }));
    if (!model.trim() || !apiKey.trim() || !inputMessages.some((message) => message.role === 'user')) {
      setError(t('playground.required'));
      return;
    }
    let tools: unknown[] | undefined;
    if (toolJSON.trim()) {
      try {
        const parsed: unknown = JSON.parse(toolJSON);
        if (!Array.isArray(parsed) || parsed.some((tool) => !tool || typeof tool !== 'object' || Array.isArray(tool))) {
          throw new Error('Invalid tools JSON');
        }
        if (parsed.length > 0) tools = parsed;
      } catch {
        setError(t('playground.invalidTools'));
        return;
      }
    }
    const payload: PlaygroundPayload = {
      model: model.trim(),
      messages: inputMessages,
      stream,
      ...(stream ? { stream_options: { include_usage: true } } : {}),
      ...(temperature !== '' ? { temperature: Number(temperature) } : {}),
      ...(maxTokens !== '' ? { max_completion_tokens: Number(maxTokens) } : {}),
      ...(tools ? { tools } : {}),
    };
    const controller = new AbortController();
    active.current = controller;
    const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, '0')).join('');
    if (run) setPrevious(run);
    const result: PlaygroundRun = { id, payload, model: payload.model, output: '', tools: [], attempts: [] };
    setRun({ ...result });
    setPending(true);
    const start = performance.now();
    try {
      const response = await runPlayground({ id, payload, apiKey }, controller.signal, (chunk, toolUpdates) => {
        if (stream) result.firstOutput ??= Math.round(performance.now() - start);
        result.output += chunk;
        if (toolUpdates.length) result.tools = mergeRunTools(result, toolUpdates);
        if (active.current === controller) setRun({ ...result });
      });
      result.usage = response.usage;
      result.finishReason = response.finishReason;
      result.model = response.model || payload.model;
    } catch (err) {
      result.stopped = controller.signal.aborted;
      if (!result.stopped) result.error = err instanceof Error ? err.message : String(err);
    } finally {
      result.elapsed = Math.round(performance.now() - start);
      if (active.current === controller) setRun({ ...result });
      if (!controller.signal.aborted) {
        try {
          const detail = await getPlaygroundTrace(id, result.model, controller.signal);
          result.attempts = detail.attempts;
          result.price = detail.pricing;
          const final = detail.attempts.at(-1);
          if (final && final.status >= 200 && final.status < 300) result.model = final.model;
        } catch { /* Keep the response available if routing telemetry is unavailable. */ }
      }
      if (active.current === controller) {
        setRun({ ...result });
        setPending(false);
        active.current = null;
      }
    }
  };

  return (
    <section className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <FlaskConical className="w-5 h-5 text-[#1D4ED8]" aria-hidden="true" />
          <div>
            <h1 className="text-xl font-semibold tracking-tight">Playground</h1>
            <p className="mt-0.5 font-mono text-[11px] text-[#5A6577]">POST /v1/chat/completions</p>
          </div>
        </div>
        <button type="button" disabled={!previous} aria-pressed={compare} onClick={() => setCompare(!compare)}
          className={`inline-flex items-center gap-1.5 rounded-md border px-3 py-2 text-xs font-medium disabled:opacity-40 ${compare ? 'border-[#BFDBFE] bg-[#EFF6FF] text-[#1D4ED8]' : 'border-[#E2E6EC] bg-white'}`}>
          <GitCompareArrows size={14} aria-hidden="true" />{t('playground.compare')}
        </button>
      </div>

      <div className={`grid min-w-0 items-start gap-4 ${compare && previous ? '' : 'xl:grid-cols-[minmax(21rem,0.8fr)_minmax(0,1.2fr)]'}`}>
        <form onSubmit={(event) => void submit(event)}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
              event.preventDefault();
              event.currentTarget.requestSubmit();
            }
          }}
          className="min-w-0 rounded-lg border border-[#E2E6EC] bg-white">
          <fieldset disabled={pending} className="min-w-0">
            <div className="grid gap-3 border-b border-[#E2E6EC] bg-[#F6F7F9] p-4 sm:grid-cols-2 xl:grid-cols-1 2xl:grid-cols-2">
              <div className="min-w-0 space-y-1.5">
                <p className="text-xs font-medium">{t('playground.model')}</p>
                <ModelCombobox value={model} models={models} onChange={onModelChange} required placeholder={t('playground.model')} />
              </div>
              <label className="min-w-0 space-y-1.5 text-xs font-medium">
                <span>{t('playground.apiKey')}</span>
                <input type="password" autoComplete="off" required value={apiKey} onChange={(event) => setApiKey(event.target.value)} className={field} />
              </label>
            </div>

            <div className="space-y-3 p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold">{t('playground.messages')}</h2>
                <button type="button" onClick={() => setMessages([...messages, { id: nextMessage.current++, role: 'user', content: '' }])}
                  className="inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium text-[#1D4ED8] hover:bg-[#EFF6FF]">
                  <Plus size={14} aria-hidden="true" />{t('playground.addMessage')}
                </button>
              </div>
              {!messages.some((message) => message.content.trim()) && (
                <div className="flex flex-wrap gap-2">
                  {templates.map((template) => (
                    <button key={template.label} type="button" onClick={() => useTemplate(template)}
                      className="rounded-md border border-[#E2E6EC] px-2.5 py-1.5 text-[11px] font-medium text-[#5A6577] hover:border-[#BFDBFE] hover:text-[#1D4ED8]">
                      {t(template.label)}
                    </button>
                  ))}
                </div>
              )}
              <div className="max-h-[55vh] space-y-2 overflow-y-auto">
                {messages.map((message, index) => (
                  <div key={message.id} className="overflow-hidden rounded-md border border-[#E2E6EC] focus-within:border-[#93C5FD]">
                    <div className="flex items-center justify-between border-b border-[#E2E6EC] bg-[#F6F7F9] px-2 py-1">
                      <select value={message.role} aria-label={t('playground.role', { number: index + 1 })}
                        onChange={(event) => updateMessage(message.id, { role: event.target.value as PlaygroundMessage['role'] })}
                        className="rounded bg-white px-2 py-1 text-[11px] font-medium">
                        {Object.entries(roleLabel).map(([role, label]) => <option key={role} value={role}>{t(label)}</option>)}
                      </select>
                      <button type="button" disabled={messages.length === 1} aria-label={t('playground.removeMessage', { number: index + 1 })}
                        onClick={() => setMessages(messages.filter((item) => item.id !== message.id))}
                        className="rounded p-1.5 text-[#5A6577] hover:bg-[#FFF1F2] hover:text-[#BE123C] disabled:opacity-30">
                        <Trash2 size={13} aria-hidden="true" />
                      </button>
                    </div>
                    <textarea aria-label={t('playground.message', { number: index + 1 })} value={message.content}
                      onChange={(event) => updateMessage(message.id, { content: event.target.value })}
                      rows={messages.length === 1 ? 8 : 4}
                      className="block w-full resize-y px-3 py-2 font-mono text-xs leading-6 focus:outline-none" />
                  </div>
                ))}
              </div>
              <details open={toolJSON ? true : undefined}
                className="rounded-md border border-[#E2E6EC] bg-[#F6F7F9]">
                <summary className="cursor-pointer px-3 py-2 text-xs font-medium">{t('playground.options')}</summary>
                <div className="grid grid-cols-2 gap-3 border-t border-[#E2E6EC] p-3">
                  <label className="space-y-1 text-xs">
                    <span>{t('playground.temperature')}</span>
                    <input type="number" inputMode="decimal" min="0" max="2" step="0.1" value={temperature}
                      onChange={(event) => setTemperature(event.target.value)} placeholder={t('playground.default')} className={field} />
                  </label>
                  <label className="space-y-1 text-xs">
                    <span>{t('playground.maxTokens')}</span>
                    <input type="number" inputMode="numeric" min="1" step="1" value={maxTokens}
                      onChange={(event) => setMaxTokens(event.target.value)} placeholder={t('playground.default')} className={field} />
                  </label>
                  <label className="col-span-2 block space-y-1 text-xs">
                    <span>{t('playground.toolJSON')}</span>
                    <textarea value={toolJSON} onChange={(event) => setToolJSON(event.target.value)} rows={toolJSON ? 7 : 3}
                      placeholder="[]" spellCheck={false} className={`${field} resize-y font-mono text-xs`} />
                  </label>
                </div>
              </details>
            </div>
          </fieldset>

          {error && <p role="alert" className="px-4 pb-3 text-xs text-[#BE123C]">{error}</p>}
          <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-[#E2E6EC] px-4 py-3">
            <label className="inline-flex items-center gap-2 text-xs font-medium">
              <input type="checkbox" checked={stream} disabled={pending} onChange={(event) => setStream(event.target.checked)} className="accent-[#1D4ED8]" /> Streaming
            </label>
            {pending ? (
              <button type="button" onClick={() => active.current?.abort()} className="inline-flex items-center gap-2 rounded-md border border-[#E2E6EC] px-3 py-2 text-xs font-medium">
                <Square size={13} aria-hidden="true" />{t('playground.stop')}
              </button>
            ) : (
              <button type="submit" title="Ctrl/⌘ + Enter" className="inline-flex items-center gap-2 rounded-md bg-[#1D4ED8] px-3 py-2 text-xs font-medium text-white hover:bg-[#1E40AF]">
                <Play size={13} aria-hidden="true" />{t('playground.run')}
              </button>
            )}
          </footer>
        </form>
        <div className={`grid min-w-0 gap-4 ${compare && previous ? 'xl:grid-cols-2' : ''}`}>
          <PlaygroundResult key={run?.id ?? 'empty'} run={run} pending={pending} title={t('playground.current')} />
          {compare && previous && <PlaygroundResult key={previous.id} run={previous} title={t('playground.previous')} />}
        </div>
      </div>
    </section>
  );
}
