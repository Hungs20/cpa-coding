import { useCallback, useEffect, useState } from 'react';
import {
  Plus,
  Pencil,
  Trash2,
  ArrowUp,
  ArrowDown,
  ArrowRight,
  X,
  GitMerge,
  RefreshCw,
  FlaskConical,
  RotateCcw,
  KeyRound,
  Eye,
  GripVertical,
  Terminal,
} from 'lucide-react';
import { ModelCombobox } from './ModelCombobox';
import { ConfirmDialog } from './ConfirmDialog';
import {
  createCombo,
  deleteCombo,
  fetchModelsWithApiKey,
  getAvailableModels,
  getCombos,
  getVisionConfig,
  resetComboCooldown,
  saveVisionConfig,
  upsertCombo,
} from '../api';
import type {
  AvailableModel,
  ComboRoute,
  ComboStrategy,
  ComboTarget,
  TargetHealth,
  VisionConfig,
} from '../types';
import { useI18n, type I18nKey } from '../i18n';

interface Props {
  knownModels: string[];
  onOpenPlayground: (model: string) => void;
  onOpenSetup?: (model: string) => void;
}

const CLIENT_KEY_STORAGE = 'cpa-coding.client-api-key';

const STRATEGIES: { id: ComboStrategy; labelKey: I18nKey; hintKey: I18nKey }[] = [
  { id: 'priority', labelKey: 'combo.strategy.priority', hintKey: 'combo.strategy.priority.hint' },
  { id: 'round-robin', labelKey: 'combo.strategy.round-robin', hintKey: 'combo.strategy.round-robin.hint' },
  { id: 'weighted', labelKey: 'combo.strategy.weighted', hintKey: 'combo.strategy.weighted.hint' },
  { id: 'random', labelKey: 'combo.strategy.random', hintKey: 'combo.strategy.random.hint' },
  { id: 'least-cost', labelKey: 'combo.strategy.least-cost', hintKey: 'combo.strategy.least-cost.hint' },
  { id: 'fill-first', labelKey: 'combo.strategy.fill-first', hintKey: 'combo.strategy.fill-first.hint' },
];

const EMPTY_TARGET: ComboTarget = { model: '', weight: 100, enabled: true };

const EMPTY_ROUTE: ComboRoute = {
  name: '',
  description: '',
  strategy: 'priority',
  targets: [{ ...EMPTY_TARGET }],
  max_attempts: 3,
  retry_statuses: [403, 429, 500, 502, 503],
  cooldown_seconds: 60,
  enabled: true,
};

const DEFAULT_VISION: VisionConfig = {
  enabled: false,
  strategy: 'priority',
  targets: [],
  bypass_models: [],
  max_attempts: 3,
  retry_statuses: [403, 429, 500, 502, 503],
  cooldown_seconds: 60,
};

interface TargetListEditorProps {
  targets: ComboTarget[];
  strategy: ComboStrategy;
  mergedModels: AvailableModel[];
  onChange: (next: ComboTarget[]) => void;
}

function TargetListEditor({
  targets,
  strategy,
  mergedModels,
  onChange,
}: TargetListEditorProps) {
  const { t } = useI18n();
  const [dragIdx, setDragIdx] = useState<number | null>(null);
  const [overIdx, setOverIdx] = useState<number | null>(null);

  const move = (idx: number, dir: -1 | 1) => {
    const nextIdx = idx + dir;
    if (nextIdx < 0 || nextIdx >= targets.length) return;
    const copy = [...targets];
    const tmp = copy[idx];
    copy[idx] = copy[nextIdx];
    copy[nextIdx] = tmp;
    onChange(copy);
  };

  const reorder = (from: number, to: number) => {
    if (from === to || from < 0 || to < 0 || from >= targets.length || to >= targets.length) return;
    const copy = [...targets];
    const [item] = copy.splice(from, 1);
    copy.splice(to, 0, item);
    onChange(copy);
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <span className="text-xs font-medium text-[#5A6577]">
          {t('combo.targetModels', { count: mergedModels.length })}
        </span>
        <button
          type="button"
          onClick={() =>
            onChange([...targets, { ...EMPTY_TARGET, model: mergedModels[0]?.model ?? '' }])
          }
          className="inline-flex items-center gap-1 text-xs text-[#1D4ED8] hover:underline"
        >
          <Plus className="w-3.5 h-3.5" /> {t('combo.addModel')}
        </button>
      </div>

      <div className="space-y-2">
        {targets.map((tItem, idx) => {
          const isDropTarget = overIdx === idx && dragIdx !== null && dragIdx !== idx;
          const isDragging = dragIdx === idx;
          return (
          <div
            key={idx}
            draggable={targets.length > 1}
            onDragStart={(e) => {
              setDragIdx(idx);
              e.dataTransfer.effectAllowed = 'move';
              e.dataTransfer.setData('text/plain', String(idx));
            }}
            onDragOver={(e) => {
              if (dragIdx === null) return;
              e.preventDefault();
              e.dataTransfer.dropEffect = 'move';
              if (overIdx !== idx) setOverIdx(idx);
            }}
            onDrop={(e) => {
              e.preventDefault();
              if (dragIdx !== null) {
                reorder(dragIdx, idx);
              }
              setDragIdx(null);
              setOverIdx(null);
            }}
            onDragEnd={() => {
              setDragIdx(null);
              setOverIdx(null);
            }}
            className={`flex flex-wrap sm:flex-nowrap items-center gap-2 border rounded-md p-2 text-xs transition-all ${
              isDropTarget
                ? 'border-[#1D4ED8] ring-2 ring-[#1D4ED8]/30 bg-[#EFF6FF]/60'
                : 'border-[#E2E6EC] bg-[#F6F7F9]'
            } ${isDragging ? 'opacity-50' : ''}`}
          >
            <span
              title={t('combo.dragToReorder')}
              className={`text-[#8C96A5] hover:text-[#121826] ${
                targets.length > 1 ? 'cursor-grab active:cursor-grabbing' : 'opacity-30'
              }`}
            >
              <GripVertical className="w-3.5 h-3.5" />
            </span>
            <input
              type="checkbox"
              checked={tItem.enabled !== false}
              onChange={(e) => {
                const next = [...targets];
                next[idx] = { ...next[idx], enabled: e.target.checked };
                onChange(next);
              }}
              title="Enable/disable target"
              className="accent-[#047857]"
            />
            <span className="font-mono text-[11px] text-[#5A6577] w-5">#{idx + 1}</span>

            <ModelCombobox
              value={tItem.model}
              models={mergedModels}
              required
              placeholder={t('combo.searchPlaceholder')}
              onChange={(model) => {
                if (model === tItem.model) return;
                const next = [...targets];
                next[idx] = { model, weight: tItem.weight, enabled: tItem.enabled };
                onChange(next);
              }}
            />

            {strategy === 'weighted' && (
              <div className="flex items-center gap-1">
                <span className="text-[11px] text-[#5A6577]">W:</span>
                <input
                  type="number"
                  min={1}
                  max={1000}
                  value={tItem.weight || 100}
                  onChange={(e) => {
                    const next = [...targets];
                    next[idx] = {
                      ...next[idx],
                      weight: Math.max(1, Number(e.target.value) || 1),
                    };
                    onChange(next);
                  }}
                  className="w-16 px-2 py-1.5 bg-white border border-[#E2E6EC] rounded font-mono"
                />
              </div>
            )}

            <div className="flex items-center gap-0.5 ml-auto">
              <button
                type="button"
                disabled={idx === 0}
                onClick={() => move(idx, -1)}
                className="p-1 text-[#5A6577] hover:text-[#121826] disabled:opacity-30"
              >
                <ArrowUp className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                disabled={idx === targets.length - 1}
                onClick={() => move(idx, 1)}
                className="p-1 text-[#5A6577] hover:text-[#121826] disabled:opacity-30"
              >
                <ArrowDown className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                disabled={targets.length <= 1}
                onClick={() => onChange(targets.filter((_, i) => i !== idx))}
                className="p-1 text-[#5A6577] hover:text-[#BE123C] disabled:opacity-30"
              >
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
          );
        })}
      </div>
    </div>
  );
}

function TargetChainPills({
  targets,
  strategy,
  health,
}: {
  targets: ComboTarget[];
  strategy: ComboStrategy;
  health: Record<string, TargetHealth>;
}) {
  const totalWeight = targets.reduce(
    (acc, t) => acc + (t.enabled !== false ? Math.max(1, t.weight || 100) : 0),
    0,
  );
  return (
    <div className="flex flex-wrap items-center gap-2">
      {targets.map((t, idx) => {
        const targetKey = [t.model, t.provider ?? '', t.protocol ?? ''].map((value) => value.trim().toLowerCase());
        const th = health[targetKey[1] || targetKey[2] ? targetKey.join('\u001f') : targetKey[0]];
        const cooling = th && th.cooldown_remaining_sec > 0;
        const pct =
          strategy === 'weighted' && totalWeight > 0 && t.enabled !== false
            ? Math.round(((t.weight || 100) / totalWeight) * 100)
            : null;

        return (
          <div key={idx} className="flex items-center gap-2">
            <div
              title={th?.last_error || undefined}
              className={`px-2.5 py-1.5 rounded-md border text-xs font-mono flex items-center gap-1.5 ${
                t.enabled === false
                  ? 'border-[#E2E6EC] bg-[#F6F7F9] opacity-50'
                  : cooling
                    ? 'border-[#FCD34D] bg-[#FFFBEB]'
                    : 'border-[#E2E6EC] bg-[#F6F7F9]'
              }`}
            >
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  t.enabled === false
                    ? 'bg-[#94A3B8]'
                    : cooling
                      ? 'bg-[#D97706]'
                      : 'bg-[#047857]'
                }`}
              />
              <span className="text-[10px] text-[#5A6577]">#{idx + 1}</span>
              <span className="font-medium text-[#121826]">{t.model}</span>
              {pct !== null && (
                <span className="px-1 py-0.5 text-[10px] rounded bg-white border border-[#E2E6EC] text-[#1D4ED8]">
                  {pct}%
                </span>
              )}
              {cooling && (
                <span className="px-1 py-0.5 text-[10px] rounded bg-[#FEF3C7] text-[#B45309]">
                  cd {th.cooldown_remaining_sec}s
                </span>
              )}
              {th && (th.success_count > 0 || th.failure_count > 0) && (
                <span className="text-[10px] text-[#5A6577]">
                  ({th.success_count}✓/{th.failure_count}✗)
                </span>
              )}
            </div>
            {idx < targets.length - 1 && <ArrowRight className="w-3.5 h-3.5 text-[#94A3B8]" />}
          </div>
        );
      })}
    </div>
  );
}

export function ComboRouterView({ knownModels, onOpenPlayground, onOpenSetup }: Props) {
  const { t } = useI18n();
  const [deletingCombo, setDeletingCombo] = useState<string | null>(null);
  const [routes, setRoutes] = useState<ComboRoute[]>([]);
  const [healthMap, setHealthMap] = useState<Record<string, Record<string, TargetHealth>>>({});
  const [visionCfg, setVisionCfg] = useState<VisionConfig>(DEFAULT_VISION);
  const [visionHealth, setVisionHealth] = useState<Record<string, TargetHealth>>({});
  const [hostModels, setHostModels] = useState<AvailableModel[]>([]);
  const [keyModels, setKeyModels] = useState<string[]>([]);

  const [apiKey, setApiKey] = useState(() => {
    try {
      return localStorage.getItem(CLIENT_KEY_STORAGE) ?? '';
    } catch {
      return '';
    }
  });
  const [fetchingModels, setFetchingModels] = useState(false);

  const [loading, setLoading] = useState(false);
  const [editing, setEditing] = useState<ComboRoute | null>(null);
  const [originalName, setOriginalName] = useState<string>();
  const [retryInput, setRetryInput] = useState('403, 429, 500, 502, 503');

  const [editingVision, setEditingVision] = useState<VisionConfig | null>(null);
  const [visionRetryInput, setVisionRetryInput] = useState('403, 429, 500, 502, 503');
  const [visionBypassInput, setVisionBypassInput] = useState('');

  const [banner, setBanner] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [comboRes, modRes, visRes] = await Promise.all([
        getCombos(),
        getAvailableModels().catch(() => ({ items: [] as AvailableModel[] })),
        getVisionConfig().catch(() => ({ config: DEFAULT_VISION, health: {} })),
      ]);
      setRoutes(comboRes.items);
      setHealthMap(comboRes.health ?? {});
      setHostModels(modRes.items ?? []);
      setVisionCfg(visRes.config ?? DEFAULT_VISION);
      setVisionHealth(visRes.health ?? {});
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleFetchModelsWithKey = async () => {
    if (!apiKey.trim()) {
      setBanner({ kind: 'err', text: 'Enter a CLIProxyAPI client API key to fetch /v1/models.' });
      return;
    }
    setFetchingModels(true);
    try {
      localStorage.setItem(CLIENT_KEY_STORAGE, apiKey.trim());
      const ids = await fetchModelsWithApiKey(apiKey);
      setKeyModels(ids);
      setBanner({ kind: 'ok', text: `Loaded ${ids.length} models from /v1/models.` });
    } catch (err) {
      setBanner({
        kind: 'err',
        text: err instanceof Error ? err.message : 'Failed to fetch models with API key',
      });
    } finally {
      setFetchingModels(false);
    }
  };

  const comboNames = new Set(routes.map((r) => r.name.toLowerCase()));
  const mergedModels: AvailableModel[] = (() => {
    const map = new Map<string, string[]>();
    for (const hm of hostModels) {
      if (!comboNames.has(hm.model.toLowerCase())) {
        map.set(hm.model, hm.providers ?? []);
      }
    }
    for (const km of keyModels) {
      if (!comboNames.has(km.toLowerCase()) && !map.has(km)) {
        map.set(km, []);
      }
    }
    for (const om of knownModels) {
      if (!comboNames.has(om.toLowerCase()) && !map.has(om)) {
        map.set(om, []);
      }
    }
    return Array.from(map.entries())
      .map(([model, providers]) => ({ model, providers }))
      .sort((a, b) => a.model.localeCompare(b.model));
  })();

  const openEditor = (route?: ComboRoute) => {
    setOriginalName(route?.name);
    if (route) {
      setEditing({
        ...route,
        description: route.description ?? '',
        strategy: route.strategy || 'priority',
        cooldown_seconds: route.cooldown_seconds ?? 60,
        targets:
          route.targets.length > 0
            ? route.targets.map((t) => ({
                ...t,
                weight: t.weight > 0 ? t.weight : 100,
                enabled: t.enabled ?? true,
              }))
            : [{ ...EMPTY_TARGET }],
      });
      setRetryInput((route.retry_statuses ?? [403, 429, 500, 502, 503]).join(', '));
    } else {
      setEditing({
        ...EMPTY_ROUTE,
        targets: [{ ...EMPTY_TARGET, model: mergedModels[0]?.model ?? '' }],
      });
      setRetryInput('403, 429, 500, 502, 503');
    }
  };

  const openVisionEditor = () => {
    setEditingVision({
      ...visionCfg,
      strategy: visionCfg.strategy || 'priority',
      cooldown_seconds: visionCfg.cooldown_seconds ?? 60,
      targets:
        visionCfg.targets.length > 0
          ? visionCfg.targets.map((t) => ({
              ...t,
              weight: t.weight > 0 ? t.weight : 100,
              enabled: t.enabled ?? true,
            }))
          : [{ ...EMPTY_TARGET, model: mergedModels[0]?.model ?? '' }],
    });
    setVisionRetryInput((visionCfg.retry_statuses ?? [403, 429, 500, 502, 503]).join(', '));
    setVisionBypassInput((visionCfg.bypass_models ?? []).join(', '));
  };

  const handleToggle = async (route: ComboRoute) => {
    try {
      await upsertCombo({ ...route, enabled: !route.enabled }, route.name);
      await load();
    } catch (err) {
      setBanner({ kind: 'err', text: err instanceof Error ? err.message : 'Failed to update combo route' });
    }
  };

  const handleToggleVision = async () => {
    if (!visionCfg.enabled && visionCfg.targets.length === 0) {
      openVisionEditor();
      return;
    }
    await saveVisionConfig({ ...visionCfg, enabled: !visionCfg.enabled });
    await load();
  };

  const parseStatuses = (raw: string) => {
    const arr = raw
      .split(/[\s,]+/)
      .map((s) => Number(s.trim()))
      .filter((n) => Number.isInteger(n) && n >= 100 && n < 600);
    return arr.length > 0 ? arr : [403, 429, 500, 502, 503];
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing) return;
    const cleanedTargets = editing.targets
      .map((t) => ({
        ...t,
        model: t.model.trim(),
        weight: t.weight > 0 ? Math.round(t.weight) : 100,
        enabled: t.enabled !== false,
      }))
      .filter((t) => t.model !== '');

    if (!editing.name.trim() || cleanedTargets.length === 0) {
      setBanner({ kind: 'err', text: 'Combo alias name and at least one target model are required.' });
      return;
    }

    try {
      const route = {
        ...editing,
        name: editing.name.trim(),
        description: editing.description.trim(),
        targets: cleanedTargets,
        retry_statuses: parseStatuses(retryInput),
      };
      if (originalName) {
        await upsertCombo(route, originalName);
      } else {
        await createCombo(route);
      }
      setBanner({
        kind: 'ok',
        text: t('combo.savedHint', {
          name: editing.name.trim(),
          strategy: editing.strategy,
          count: cleanedTargets.length,
        }),
      });
      setEditing(null);
      await load();
    } catch (err) {
      setBanner({
        kind: 'err',
        text: err instanceof Error ? err.message : 'Failed to save combo route',
      });
    }
  };

  const handleSaveVision = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingVision) return;
    const cleanedTargets = editingVision.targets
      .map((t) => ({
        ...t,
        model: t.model.trim(),
        weight: t.weight > 0 ? Math.round(t.weight) : 100,
        enabled: t.enabled !== false,
      }))
      .filter((t) => t.model !== '');

    if (editingVision.enabled && cleanedTargets.length === 0) {
      setBanner({ kind: 'err', text: 'Select at least one vision target model when enabling.' });
      return;
    }

    const bypass = visionBypassInput
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean);

    try {
      await saveVisionConfig({
        ...editingVision,
        targets: cleanedTargets,
        bypass_models: bypass,
        retry_statuses: parseStatuses(visionRetryInput),
      });
      setBanner({
        kind: 'ok',
        text: `Saved Auto Vision Routing (${editingVision.enabled ? 'enabled' : 'paused'}, ${cleanedTargets.length} vision models).`,
      });
      setEditingVision(null);
      await load();
    } catch (err) {
      setBanner({
        kind: 'err',
        text: err instanceof Error ? err.message : 'Failed to save vision routing config',
      });
    }
  };

  const handleDelete = async (name: string) => {
    await deleteCombo(name);
    setDeletingCombo(null);
    setBanner({ kind: 'ok', text: `Deleted combo route "${name}".` });
    await load();
  };

  const handleResetCooldown = async (name: string) => {
    await resetComboCooldown(name);
    setBanner({
      kind: 'ok',
      text: `Cleared target cooldowns for "${name === '__vision__' ? 'Auto Vision' : name}".`,
    });
    await load();
  };

  const visionHasCooldown = Object.values(visionHealth).some((h) => h.cooldown_remaining_sec > 0);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-[#121826]">{t('combo.title')}</h1>
          <p className="text-xs text-[#5A6577]">
            {t('combo.subtitle')}
          </p>
        </div>

        <button
          type="button"
          onClick={() => openEditor()}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-[#1D4ED8] text-white rounded-md hover:bg-[#1E40AF]"
        >
          <Plus className="w-3.5 h-3.5" />
          {t('combo.newCombo')}
        </button>
      </div>

      {/* Live Model Source & API Key Bar */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg p-3 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2 text-xs">
          <span className="px-2 py-0.5 rounded bg-[#ECFDF5] text-[#047857] font-mono font-medium">
            {t('combo.liveModels', { count: mergedModels.length })}
          </span>
          <span className="text-[#5A6577]">
            {t('combo.autoDiscovered')}{keyModels.length > 0 ? ' + /v1/models' : ''}
          </span>
        </div>

        <div className="flex items-center gap-2 flex-1 max-w-md justify-end">
          <div className="relative flex-1 min-w-[180px]">
            <KeyRound className="w-3.5 h-3.5 text-[#5A6577] absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              type="password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={t('combo.apiKeyPlaceholder')}
              className="w-full pl-8 pr-3 py-1.5 text-xs font-mono bg-[#F6F7F9] border border-[#E2E6EC] rounded-md focus:outline-none focus:border-[#1D4ED8]"
            />
          </div>
          <button
            type="button"
            onClick={() => void handleFetchModelsWithKey()}
            disabled={fetchingModels}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-white border border-[#E2E6EC] rounded-md text-[#121826] hover:bg-[#F6F7F9] disabled:opacity-50 whitespace-nowrap"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${fetchingModels ? 'animate-spin' : ''}`} />
            {t('combo.fetchModels')}
          </button>
        </div>
      </div>

      {banner && (
        <div
          className={`px-4 py-2.5 border rounded-md text-xs flex items-center justify-between ${
            banner.kind === 'err'
              ? 'bg-[#FFF1F2] border-[#FECDD3] text-[#BE123C]'
              : 'bg-[#ECFDF5] border-[#A7F3D0] text-[#047857]'
          }`}
        >
          <span>{banner.text}</span>
          <button type="button" onClick={() => setBanner(null)} className="hover:opacity-70">
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* Auto Vision Routing Card */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              onClick={() => void handleToggleVision()}
              className={`px-2 py-0.5 text-[11px] font-mono font-medium rounded border ${
                visionCfg.enabled
                  ? 'bg-[#ECFDF5] text-[#047857] border-[#A7F3D0]'
                  : 'bg-[#F6F7F9] text-[#5A6577] border-[#E2E6EC]'
              }`}
            >
              {visionCfg.enabled ? t('combo.enabled') : t('combo.paused')}
            </button>
            <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-[#121826]">
              <Eye className="w-4 h-4 text-[#1D4ED8]" />
              {t('vision.title')}
            </span>
            <span className="px-2 py-0.5 text-[11px] font-mono rounded bg-[#EFF6FF] text-[#1D4ED8] font-medium">
              {visionCfg.strategy || 'priority'}
            </span>
            <span className="text-xs font-mono text-[#5A6577]">
              attempts: {visionCfg.max_attempts} · cooldown: {visionCfg.cooldown_seconds}s
              {visionCfg.bypass_models?.length > 0 &&
                ` · bypass: [${visionCfg.bypass_models.join(', ')}]`}
            </span>
          </div>

          <div className="flex items-center gap-1.5">
            {visionHasCooldown && (
              <button
                type="button"
                onClick={() => void handleResetCooldown('__vision__')}
                className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded border border-[#FDE68A] bg-[#FFFBEB] text-[#B45309] hover:bg-[#FEF3C7]"
              >
                <RotateCcw className="w-3 h-3" />
                {t('combo.resetCooldown')}
              </button>
            )}
            <button
              type="button"
              onClick={openVisionEditor}
              className="inline-flex items-center gap-1.5 px-3 py-1 text-xs font-medium rounded border border-[#E2E6EC] bg-white text-[#121826] hover:bg-[#F6F7F9]"
            >
              <Pencil className="w-3 h-3" />
              {t('vision.configure')}
            </button>
          </div>
        </div>

        <p className="text-xs text-[#5A6577]">
          {t('vision.desc')}
        </p>

        {visionCfg.targets.length > 0 ? (
          <TargetChainPills
            targets={visionCfg.targets}
            strategy={visionCfg.strategy}
            health={visionHealth}
          />
        ) : (
          <div className="text-xs text-[#5A6577] italic">
            {t('vision.empty')}
          </div>
        )}
      </div>

      {/* Combo Routes List */}
      {loading && routes.length === 0 ? (
        <div className="bg-white border border-[#E2E6EC] rounded-lg p-8 text-center text-sm text-[#5A6577]">
          {t('combo.loading')}
        </div>
      ) : routes.length === 0 ? (
        <div className="bg-white border border-[#E2E6EC] rounded-lg p-8 text-center space-y-2">
          <GitMerge className="w-6 h-6 text-[#5A6577] mx-auto" />
          <div className="text-sm font-medium text-[#121826]">{t('combo.emptyTitle')}</div>
          <p className="text-xs text-[#5A6577] max-w-md mx-auto">
            {t('combo.emptyDesc')}
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {routes.map((r) => {
            const comboHealth = healthMap[r.name.toLowerCase()] ?? {};
            const hasCooldown = Object.values(comboHealth).some(
              (h) => h.cooldown_remaining_sec > 0,
            );

            return (
              <div
                key={r.name}
                className="bg-white border border-[#E2E6EC] rounded-lg p-4 flex flex-col gap-3"
              >
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2.5">
                    <button
                      type="button"
                      onClick={() => void handleToggle(r)}
                      className={`px-2 py-0.5 text-[11px] font-mono font-medium rounded border ${
                        r.enabled
                          ? 'bg-[#ECFDF5] text-[#047857] border-[#A7F3D0]'
                          : 'bg-[#F6F7F9] text-[#5A6577] border-[#E2E6EC]'
                      }`}
                    >
                      {r.enabled ? t('combo.enabled') : t('combo.paused')}
                    </button>
                    <span className="font-mono text-sm font-semibold text-[#121826]">{r.name}</span>
                    <span className="px-2 py-0.5 text-[11px] font-mono rounded bg-[#EFF6FF] text-[#1D4ED8] font-medium">
                      {r.strategy || 'priority'}
                    </span>
                    <span className="text-xs font-mono text-[#5A6577]">
                      attempts: {r.max_attempts} · cooldown: {r.cooldown_seconds}s · retry: [
                      {(r.retry_statuses ?? []).join(', ')}]
                    </span>
                  </div>

                  <div className="flex items-center gap-1.5">
                    {hasCooldown && (
                      <button
                        type="button"
                        onClick={() => void handleResetCooldown(r.name)}
                        className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded border border-[#FDE68A] bg-[#FFFBEB] text-[#B45309] hover:bg-[#FEF3C7]"
                        title={t('combo.resetCooldown')}
                      >
                        <RotateCcw className="w-3 h-3" />
                        {t('combo.resetCooldown')}
                      </button>
                    )}
                    {onOpenSetup && (
                      <button
                        type="button"
                        onClick={() => onOpenSetup(r.name)}
                        className="inline-flex items-center gap-1 px-2.5 py-1 text-[11px] font-medium rounded border border-[#E2E6EC] bg-white text-[#121826] hover:bg-[#F6F7F9]"
                        title={t('setup.buttonLabel')}
                      >
                        <Terminal className="w-3 h-3 text-[#1D4ED8]" />
                        {t('setup.cardButton')}
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={!r.enabled || !r.targets.some((target) => target.enabled !== false)}
                      onClick={() => onOpenPlayground(r.name)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 text-[11px] font-medium rounded border border-[#E2E6EC] bg-white text-[#121826] hover:bg-[#F6F7F9] disabled:opacity-50"
                      title={t('playground.open')}
                    >
                      <FlaskConical className="w-3 h-3 text-[#1D4ED8]" />
                      {t('playground.open')}
                    </button>
                    <button
                      type="button"
                      onClick={() => openEditor(r)}
                      className="p-1.5 text-[#5A6577] hover:text-[#1D4ED8] rounded hover:bg-[#F6F7F9]"
                      title="Edit"
                    >
                      <Pencil className="w-3.5 h-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => setDeletingCombo(r.name)}
                      className="p-1.5 text-[#5A6577] hover:text-[#BE123C] rounded hover:bg-[#FFF1F2]"
                      title={t('combo.delete')}
                      aria-label={t('combo.delete')}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {r.description && <p className="text-xs text-[#5A6577]">{r.description}</p>}

                <TargetChainPills targets={r.targets} strategy={r.strategy} health={comboHealth} />
              </div>
            );
          })}
        </div>
      )}

      {/* Combo Route Modal Editor */}
      {deletingCombo !== null && (
        <ConfirmDialog title={t('combo.delete')} description={t('combo.deleteConfirm', { name: deletingCombo })}
          onCancel={() => setDeletingCombo(null)}
          onConfirm={() => handleDelete(deletingCombo)} />
      )}

      {editing && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 p-4">
          <form
            onSubmit={(e) => void handleSave(e)}
            className="bg-white border border-[#E2E6EC] rounded-lg w-full max-w-2xl p-5 space-y-4 shadow-xl max-h-[90vh] overflow-y-auto"
          >
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[#121826]">{t('combo.modalTitle')}</h2>
              <button
                type="button"
                onClick={() => setEditing(null)}
                className="text-[#5A6577] hover:text-[#121826]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.aliasLabel')}</label>
                <input
                  type="text"
                  required
                  value={editing.name}
                  onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                  placeholder={t('combo.aliasPlaceholder')}
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.strategyLabel')}</label>
                <select
                  value={editing.strategy}
                  onChange={(e) =>
                    setEditing({ ...editing, strategy: e.target.value as ComboStrategy })
                  }
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md bg-white"
                >
                  {STRATEGIES.map((s) => (
                    <option key={s.id} value={s.id}>
                      {t(s.labelKey)}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <p className="text-[11px] text-[#5A6577] -mt-2">
              {(() => {
                const st = STRATEGIES.find((s) => s.id === editing.strategy);
                return st ? t(st.hintKey) : '';
              })()}
            </p>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.maxAttempts')}</label>
                <input
                  type="number"
                  min={1}
                  max={20}
                  value={editing.max_attempts}
                  onChange={(e) =>
                    setEditing({ ...editing, max_attempts: Number(e.target.value) || 1 })
                  }
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.cooldownSec')}</label>
                <input
                  type="number"
                  min={0}
                  max={3600}
                  value={editing.cooldown_seconds}
                  onChange={(e) =>
                    setEditing({
                      ...editing,
                      cooldown_seconds: Math.max(0, Number(e.target.value) || 0),
                    })
                  }
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.retryStatuses')}</label>
                <input
                  type="text"
                  value={retryInput}
                  onChange={(e) => setRetryInput(e.target.value)}
                  placeholder="403, 429, 500, 502, 503"
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
            </div>

            <div className="text-xs">
              <label className="block text-[#5A6577] mb-1">{t('combo.descriptionLabel')}</label>
              <input
                type="text"
                value={editing.description}
                onChange={(e) => setEditing({ ...editing, description: e.target.value })}
                placeholder={t('combo.descriptionPlaceholder')}
                className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md"
              />
            </div>

            <TargetListEditor
              targets={editing.targets}
              strategy={editing.strategy}
              mergedModels={mergedModels}
              onChange={(next) => setEditing({ ...editing, targets: next })}
            />

            <div className="flex items-center justify-between pt-2">
              <label className="inline-flex items-center gap-2 text-xs text-[#121826] cursor-pointer">
                <input
                  type="checkbox"
                  checked={editing.enabled}
                  onChange={(e) => setEditing({ ...editing, enabled: e.target.checked })}
                  className="accent-[#047857]"
                />
                {t('combo.enableRoute')}
              </label>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setEditing(null)}
                  className="px-3 py-1.5 text-xs border border-[#E2E6EC] rounded-md text-[#5A6577]"
                >
                  {t('combo.cancel')}
                </button>
                <button
                  type="submit"
                  className="px-3 py-1.5 text-xs bg-[#1D4ED8] text-white rounded-md font-medium"
                >
                  {t('combo.saveCombo')}
                </button>
              </div>
            </div>
          </form>
        </div>
      )}

      {/* Auto Vision Modal Editor */}
      {editingVision && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 p-4">
          <form
            onSubmit={(e) => void handleSaveVision(e)}
            className="bg-white border border-[#E2E6EC] rounded-lg w-full max-w-2xl p-5 space-y-4 shadow-xl max-h-[90vh] overflow-y-auto"
          >
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[#121826]">
                {t('vision.modalTitle')}
              </h2>
              <button
                type="button"
                onClick={() => setEditingVision(null)}
                className="text-[#5A6577] hover:text-[#121826]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
              <div>
                <label className="block text-[#5A6577] mb-1">{t('vision.strategyLabel')}</label>
                <select
                  value={editingVision.strategy}
                  onChange={(e) =>
                    setEditingVision({
                      ...editingVision,
                      strategy: e.target.value as ComboStrategy,
                    })
                  }
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md bg-white"
                >
                  {STRATEGIES.map((s) => (
                    <option key={s.id} value={s.id}>
                      {t(s.labelKey)}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-[#5A6577] mb-1">
                  {t('vision.bypassLabel')}
                </label>
                <input
                  type="text"
                  value={visionBypassInput}
                  onChange={(e) => setVisionBypassInput(e.target.value)}
                  placeholder="e.g. claude-, gemini-, gpt-4o"
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.maxAttempts')}</label>
                <input
                  type="number"
                  min={1}
                  max={20}
                  value={editingVision.max_attempts}
                  onChange={(e) =>
                    setEditingVision({
                      ...editingVision,
                      max_attempts: Number(e.target.value) || 1,
                    })
                  }
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.cooldownSec')}</label>
                <input
                  type="number"
                  min={0}
                  max={3600}
                  value={editingVision.cooldown_seconds}
                  onChange={(e) =>
                    setEditingVision({
                      ...editingVision,
                      cooldown_seconds: Math.max(0, Number(e.target.value) || 0),
                    })
                  }
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
              <div>
                <label className="block text-[#5A6577] mb-1">{t('combo.retryStatuses')}</label>
                <input
                  type="text"
                  value={visionRetryInput}
                  onChange={(e) => setVisionRetryInput(e.target.value)}
                  placeholder="403, 429, 500, 502, 503"
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>
            </div>

            <TargetListEditor
              targets={editingVision.targets}
              strategy={editingVision.strategy}
              mergedModels={mergedModels}
              onChange={(next) => setEditingVision({ ...editingVision, targets: next })}
            />

            <div className="flex items-center justify-between pt-2">
              <label className="inline-flex items-center gap-2 text-xs text-[#121826] cursor-pointer">
                <input
                  type="checkbox"
                  checked={editingVision.enabled}
                  onChange={(e) =>
                    setEditingVision({ ...editingVision, enabled: e.target.checked })
                  }
                  className="accent-[#047857]"
                />
                {t('vision.enableLabel')}
              </label>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setEditingVision(null)}
                  className="px-3 py-1.5 text-xs border border-[#E2E6EC] rounded-md text-[#5A6577]"
                >
                  {t('combo.cancel')}
                </button>
                <button
                  type="submit"
                  className="px-3 py-1.5 text-xs bg-[#1D4ED8] text-white rounded-md font-medium"
                >
                  {t('vision.saveConfig')}
                </button>
              </div>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
