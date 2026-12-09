import { useEffect, useState } from 'react';
import { Copy, Check, Terminal, FileCode2, RefreshCw } from 'lucide-react';
import { fetchModelsWithApiKey, getAvailableModels, getCombos } from '../api';
import type { AvailableModel } from '../types';
import { useI18n } from '../i18n';
import { ModelCombobox } from './ModelCombobox';

interface Props {
  knownModels: string[];
  initialModel?: string;
}

type ToolId = 'claude' | 'codex' | 'opencode' | 'pi' | 'dsh' | 'cursor';

const CLIENT_KEY_STORAGE = 'cpa-coding.client-api-key';

const TOOLS: { id: ToolId; label: string }[] = [
  { id: 'claude', label: 'Claude Code' },
  { id: 'codex', label: 'Codex CLI' },
  { id: 'opencode', label: 'OpenCode' },
  { id: 'pi', label: 'Pi Agent' },
  { id: 'dsh', label: 'DeepSeek Harness (dsh)' },
  { id: 'cursor', label: 'Cursor / Cline' },
];

export function CliSetupView({ knownModels, initialModel = '' }: Props) {
  const { t } = useI18n();
  const [tool, setTool] = useState<ToolId>('claude');
  const [baseUrl, setBaseUrl] = useState(() =>
    typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:8317',
  );
  const [apiKey, setApiKey] = useState(() => {
    try {
      return localStorage.getItem(CLIENT_KEY_STORAGE) ?? '';
    } catch {
      return '';
    }
  });
  const [model, setModel] = useState(initialModel);
  const [comboNames, setComboNames] = useState<string[]>([]);
  const [hostModels, setHostModels] = useState<AvailableModel[]>([]);
  const [keyModels, setKeyModels] = useState<string[]>([]);
  const [fetchingModels, setFetchingModels] = useState(false);
  const [copied, setCopied] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    Promise.all([
      getCombos().catch(() => ({ items: [] })),
      getAvailableModels().catch(() => ({ items: [] })),
    ]).then(([comboRes, modRes]) => {
      if (!active) return;
      const combos = comboRes.items.filter((r) => r.enabled).map((r) => r.name).filter(Boolean);
      const live = modRes.items.filter((m) => m.model);
      setComboNames(combos);
      setHostModels(live);
      setModel((cur) => cur || initialModel || combos[0] || live[0]?.model || knownModels[0] || 'claude-sonnet-4-6');
    });
    return () => {
      active = false;
    };
  }, [initialModel, knownModels]);

  useEffect(() => {
    if (initialModel) {
      setModel(initialModel);
    }
  }, [initialModel]);

  const handleApiKeyChange = (val: string) => {
    setApiKey(val);
    try {
      localStorage.setItem(CLIENT_KEY_STORAGE, val);
    } catch {
      // ignore storage errors
    }
  };

  const handleFetchWithKey = async () => {
    if (!apiKey.trim()) return;
    setFetchingModels(true);
    try {
      const ids = await fetchModelsWithApiKey(apiKey);
      setKeyModels(ids);
      if (!model && ids.length > 0) {
        setModel(ids[0]);
      }
    } catch {
      // ignore errors; manual entry still works
    } finally {
      setFetchingModels(false);
    }
  };

  const cleanBase = (baseUrl.trim() || 'http://127.0.0.1:8317').replace(/\/+$/, '');
  const cleanKey = apiKey.trim() || 'YOUR_CPA_API_KEY';
  const cleanModel = model.trim() || comboNames[0] || hostModels[0]?.model || knownModels[0] || 'claude-sonnet-4-6';

  const copy = (id: string, text: string) => {
    navigator.clipboard.writeText(text);
    setCopied(id);
    setTimeout(() => setCopied(null), 1500);
  };

  const selectableModels: AvailableModel[] = (() => {
    const out: AvailableModel[] = [];
    const seen = new Set<string>();
    for (const c of comboNames) {
      if (!seen.has(c.toLowerCase())) {
        seen.add(c.toLowerCase());
        out.push({ model: c, providers: ['combo'] });
      }
    }
    for (const hm of hostModels) {
      if (!seen.has(hm.model.toLowerCase())) {
        seen.add(hm.model.toLowerCase());
        out.push(hm);
      }
    }
    for (const km of keyModels) {
      if (!seen.has(km.toLowerCase())) {
        seen.add(km.toLowerCase());
        out.push({ model: km, providers: [] });
      }
    }
    for (const m of knownModels) {
      if (!seen.has(m.toLowerCase())) {
        seen.add(m.toLowerCase());
        out.push({ model: m, providers: [] });
      }
    }
    return out;
  })();

  const buildSnippet = (): {
    configPath: string;
    configBody: string;
    command: string;
    guiFields?: { label: string; value: string }[];
  } => {
    switch (tool) {
      case 'claude': {
        const cfg = JSON.stringify(
          {
            env: {
              ANTHROPIC_BASE_URL: cleanBase,
              ANTHROPIC_AUTH_TOKEN: cleanKey,
              ANTHROPIC_MODEL: cleanModel,
            },
          },
          null,
          2,
        );
        return {
          configPath: '~/.claude/settings.json',
          configBody: cfg,
          command: `ANTHROPIC_BASE_URL="${cleanBase}" ANTHROPIC_AUTH_TOKEN="${cleanKey}" claude --model "${cleanModel}"`,
        };
      }
      case 'codex': {
        const cfg = [
          `model = "${cleanModel}"`,
          `model_provider = "cpa"`,
          ``,
          `[model_providers.cpa]`,
          `name = "CLIProxyAPI"`,
          `base_url = "${cleanBase}/v1"`,
          `wire_api = "responses"`,
          `env_key = "CPA_API_KEY"`,
        ].join('\n');
        return {
          configPath: '~/.codex/config.toml',
          configBody: cfg,
          command: `export CPA_API_KEY="${cleanKey}" && mkdir -p ~/.codex && cat <<'EOF' > ~/.codex/config.toml\n${cfg}\nEOF\ncodex`,
        };
      }
      case 'opencode': {
        const cfg = JSON.stringify(
          {
            $schema: 'https://opencode.ai/config.json',
            provider: {
              cpa: {
                npm: '@ai-sdk/openai-compatible',
                name: 'CLIProxyAPI',
                options: {
                  baseURL: `${cleanBase}/v1`,
                  apiKey: cleanKey,
                },
                models: {
                  [cleanModel]: {
                    name: cleanModel,
                  },
                },
              },
            },
            model: `cpa/${cleanModel}`,
          },
          null,
          2,
        );
        return {
          configPath: '~/.config/opencode/opencode.json',
          configBody: cfg,
          command: `mkdir -p ~/.config/opencode && cat <<'EOF' > ~/.config/opencode/opencode.json\n${cfg}\nEOF\nopencode`,
        };
      }
      case 'pi': {
        const cfg = JSON.stringify(
          {
            providers: {
              cpa: {
                baseUrl: `${cleanBase}/v1`,
                api: 'openai-completions',
                apiKey: cleanKey,
                models: [{ id: cleanModel }],
              },
            },
          },
          null,
          2,
        );
        return {
          configPath: '~/.pi/agent/models.json',
          configBody: cfg,
          command: `mkdir -p ~/.pi/agent && cat <<'EOF' > ~/.pi/agent/models.json\n${cfg}\nEOF\npi --provider cpa --model "${cleanModel}"`,
        };
      }
      case 'dsh': {
        const cfg = [
          `- id: llm-pi-ai`,
          `  config:`,
          `    providers:`,
          `      cpa:`,
          `        displayName: "CLIProxyAPI"`,
          `        apiKeyEnv: "CPA_API_KEY"`,
          `        api: openai-completions`,
          `        baseURL: "${cleanBase}/v1"`,
          `        models:`,
          `          - id: ${cleanModel}`,
          `            name: "${cleanModel}"`,
          `            contextWindow: 200000`,
        ].join('\n');
        return {
          configPath: '~/.dsh/profiles/web/cordis.patch.yml',
          configBody: cfg,
          command: `export CPA_API_KEY="${cleanKey}" && mkdir -p ~/.dsh/profiles/web && cat <<'EOF' > ~/.dsh/profiles/web/cordis.patch.yml\n${cfg}\nEOF\nnpx @deepseek-ai/dsh web`,
          guiFields: [
            { label: 'Provider ID (dsh web)', value: 'cpa' },
            { label: 'API Protocol', value: 'openai-completions' },
            { label: 'Base URL', value: `${cleanBase}/v1` },
            { label: 'API Key', value: cleanKey },
            { label: 'Model ID', value: cleanModel },
          ],
        };
      }
      case 'cursor': {
        return {
          configPath: 'Cursor / Cline / Roo Code Settings',
          configBody: `Base URL: ${cleanBase}/v1\nAPI Key:  ${cleanKey}\nModel ID: ${cleanModel}`,
          command: `export OPENAI_BASE_URL="${cleanBase}/v1" OPENAI_API_KEY="${cleanKey}"`,
          guiFields: [
            { label: 'OpenAI / Compatible Base URL', value: `${cleanBase}/v1` },
            { label: 'Anthropic Base URL', value: cleanBase },
            { label: 'API Key', value: cleanKey },
            { label: 'Model ID', value: cleanModel },
          ],
        };
      }
    }
  };

  const snippet = buildSnippet();

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-[#121826]">{t('setup.title')}</h1>
          <p className="text-xs text-[#5A6577]">{t('setup.subtitle')}</p>
        </div>
      </div>

      {/* Interactive Configuration Bar */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg p-4 space-y-3">
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
          <div>
            <label className="block text-[#5A6577] mb-1 font-medium">{t('setup.baseUrl')}</label>
            <input
              type="text"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              className="w-full px-3 py-1.5 bg-[#F6F7F9] border border-[#E2E6EC] rounded-md font-mono focus:outline-none focus:border-[#1D4ED8] focus:bg-white"
            />
          </div>
          <div>
            <label className="block text-[#5A6577] mb-1 font-medium">{t('setup.apiKey')}</label>
            <div className="flex gap-1.5">
              <input
                type="password"
                value={apiKey}
                onChange={(e) => handleApiKeyChange(e.target.value)}
                placeholder="YOUR_CPA_API_KEY"
                className="flex-1 min-w-0 px-3 py-1.5 bg-[#F6F7F9] border border-[#E2E6EC] rounded-md font-mono focus:outline-none focus:border-[#1D4ED8] focus:bg-white"
              />
              <button
                type="button"
                onClick={() => void handleFetchWithKey()}
                disabled={fetchingModels || !apiKey.trim()}
                title={t('combo.fetchModels')}
                className="px-2.5 py-1.5 border border-[#E2E6EC] rounded-md bg-white text-[#121826] hover:bg-[#F6F7F9] disabled:opacity-40 shrink-0"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${fetchingModels ? 'animate-spin' : ''}`} />
              </button>
            </div>
          </div>
          <div>
            <label className="block text-[#5A6577] mb-1 font-medium">{t('setup.model')}</label>
            <ModelCombobox
              value={model}
              models={selectableModels}
              onChange={setModel}
              placeholder={t('combo.searchPlaceholder')}
            />
          </div>
        </div>
      </div>

      {/* Tool Tabs + Snippets Card */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg overflow-hidden">
        <div className="px-4 pt-2 border-b border-[#E2E6EC] flex items-center gap-1 overflow-x-auto bg-[#F6F7F9]/50">
          {TOOLS.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => setTool(item.id)}
              className={`px-3.5 py-2.5 text-xs font-medium border-b-2 whitespace-nowrap transition-colors ${
                tool === item.id
                  ? 'border-[#1D4ED8] text-[#1D4ED8] bg-white rounded-t-md'
                  : 'border-transparent text-[#5A6577] hover:text-[#121826]'
              }`}
            >
              {item.label}
            </button>
          ))}
        </div>

        <div className="p-5 space-y-4">
          {snippet.guiFields && (
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
              {snippet.guiFields.map((f, idx) => (
                <div
                  key={f.label}
                  className="px-3 py-2 rounded-md border border-[#E2E6EC] bg-[#F6F7F9] flex items-center justify-between gap-2"
                >
                  <div className="min-w-0">
                    <div className="text-[11px] text-[#5A6577]">{f.label}</div>
                    <div className="text-xs font-mono text-[#121826] truncate">{f.value}</div>
                  </div>
                  <button
                    type="button"
                    onClick={() => copy(`gui-${idx}`, f.value)}
                    className="p-1.5 rounded border border-[#E2E6EC] bg-white text-[#5A6577] hover:text-[#121826] shrink-0"
                  >
                    {copied === `gui-${idx}` ? (
                      <Check className="w-3.5 h-3.5 text-[#047857]" />
                    ) : (
                      <Copy className="w-3.5 h-3.5" />
                    )}
                  </button>
                </div>
              ))}
            </div>
          )}

          {/* Config File Block */}
          <div className="rounded-lg overflow-hidden border border-[#1E293B] bg-[#0F172A] text-[#E2E8F0]">
            <div className="px-3.5 py-2 bg-[#1E293B] flex items-center justify-between text-xs font-mono">
              <span className="inline-flex items-center gap-1.5 text-[#94A3B8]">
                <FileCode2 className="w-3.5 h-3.5 text-[#38BDF8]" />
                {snippet.configPath}
              </span>
              <button
                type="button"
                onClick={() => copy('cfg', snippet.configBody)}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#0F172A] border border-[#334155] text-[#CBD5E1] hover:text-white"
              >
                {copied === 'cfg' ? (
                  <Check className="w-3 h-3 text-[#34D399]" />
                ) : (
                  <Copy className="w-3 h-3" />
                )}
                {copied === 'cfg' ? t('setup.copied') : t('setup.copyConfig')}
              </button>
            </div>
            <pre className="p-4 text-xs font-mono overflow-x-auto leading-relaxed">
              {snippet.configBody}
            </pre>
          </div>

          {/* 1-Line Terminal Command */}
          <div className="rounded-lg overflow-hidden border border-[#1E293B] bg-[#0F172A] text-[#E2E8F0]">
            <div className="px-3.5 py-2 bg-[#1E293B] flex items-center justify-between text-xs font-mono">
              <span className="inline-flex items-center gap-1.5 text-[#94A3B8]">
                <Terminal className="w-3.5 h-3.5 text-[#34D399]" />
                {t('setup.quickRun')}
              </span>
              <button
                type="button"
                onClick={() => copy('cmd', snippet.command)}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#0F172A] border border-[#334155] text-[#CBD5E1] hover:text-white"
              >
                {copied === 'cmd' ? (
                  <Check className="w-3 h-3 text-[#34D399]" />
                ) : (
                  <Copy className="w-3 h-3" />
                )}
                {copied === 'cmd' ? t('setup.copied') : t('setup.copyCommand')}
              </button>
            </div>
            <pre className="p-4 text-xs font-mono overflow-x-auto leading-relaxed text-[#34D399]">
              {snippet.command}
            </pre>
          </div>
        </div>
      </div>
    </div>
  );
}
