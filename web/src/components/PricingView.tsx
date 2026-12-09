import { useEffect, useState } from 'react';
import { Plus, Calculator, RefreshCw, Pencil, Trash2, X, Search } from 'lucide-react';
import {
  deletePricing,
  getPricing,
  recalculateCosts,
  syncModelsDevPricing,
  upsertPricing,
} from '../api';
import type { ModelPricing, SyncStatus } from '../types';
import { useI18n } from '../i18n';
import { formatTimestamp } from '../utils/format';

interface Props {
  onPricingChanged: () => void;
}

const EMPTY_FORM = {
  model_pattern: '',
  display_name: '',
  provider: 'anthropic',
  input_per_1m: 0,
  output_per_1m: 0,
  cache_read_per_1m: 0,
  cache_write_per_1m: 0,
};

export function PricingView({ onPricingChanged }: Props) {
  const { t } = useI18n();
  const [rules, setRules] = useState<ModelPricing[]>([]);
  const [syncInfo, setSyncInfo] = useState<SyncStatus | undefined>(undefined);
  const [filter, setFilter] = useState('');
  const [loading, setLoading] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [banner, setBanner] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const [editing, setEditing] = useState<typeof EMPTY_FORM | null>(null);

  const load = async () => {
    setLoading(true);
    try {
      const res = await getPricing();
      setRules(res.items);
      setSyncInfo(res.sync);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing || !editing.model_pattern.trim()) return;
    await upsertPricing(editing);
    setEditing(null);
    setBanner({
      kind: 'ok',
      text: `Saved custom pricing rule for "${editing.model_pattern}" (protected from models.dev overwrite).`,
    });
    await load();
  };

  const handleDelete = async (pattern: string) => {
    await deletePricing(pattern);
    setBanner({ kind: 'ok', text: `Deleted pricing rule "${pattern}".` });
    await load();
  };

  const handleSyncModelsDev = async () => {
    setSyncing(true);
    try {
      const res = await syncModelsDevPricing();
      setSyncInfo(res.sync);
      setBanner({
        kind: 'ok',
        text: `Synced ${res.fetched} models from models.dev (${res.synced} updated/added, ${res.recalculated} historical logs recalculated).`,
      });
      await load();
      onPricingChanged();
    } catch (err) {
      setBanner({
        kind: 'err',
        text: err instanceof Error ? err.message : 'Failed to sync models.dev pricing',
      });
    } finally {
      setSyncing(false);
    }
  };

  const handleRecalculate = async () => {
    const res = await recalculateCosts();
    setBanner({ kind: 'ok', text: `Recalculated costs across ${res.updated} historical request logs.` });
    onPricingChanged();
  };

  const filtered = rules.filter((r) => {
    if (!filter.trim()) return true;
    const q = filter.trim().toLowerCase();
    return (
      r.model_pattern.toLowerCase().includes(q) ||
      r.display_name.toLowerCase().includes(q) ||
      r.provider.toLowerCase().includes(q) ||
      r.source.toLowerCase().includes(q)
    );
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-[#121826]">{t('pricing.title')}</h1>
          <p className="text-xs text-[#5A6577]">
            {t('pricing.subtitle')}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void handleSyncModelsDev()}
            disabled={syncing}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-[#ECFDF5] border border-[#A7F3D0] rounded-md text-[#047857] hover:bg-[#D1FAE5] disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${syncing ? 'animate-spin' : ''}`} />
            {syncing ? t('pricing.syncing') : t('pricing.sync')}
          </button>
          <button
            type="button"
            onClick={() => void handleRecalculate()}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-white border border-[#E2E6EC] rounded-md text-[#121826] hover:bg-[#F6F7F9]"
          >
            <Calculator className="w-3.5 h-3.5 text-[#1D4ED8]" />
            {t('pricing.recalculate')}
          </button>
          <button
            type="button"
            onClick={() => setEditing({ ...EMPTY_FORM })}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-[#1D4ED8] text-white rounded-md hover:bg-[#1E40AF]"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('pricing.addRule')}
          </button>
        </div>
      </div>

      {/* Sync status bar & search */}
      <div className="bg-white border border-[#E2E6EC] rounded-lg p-3 flex flex-wrap items-center justify-between gap-3">
        <div className="relative flex-1 min-w-[220px]">
          <Search className="w-3.5 h-3.5 text-[#5A6577] absolute left-3 top-1/2 -translate-y-1/2" />
          <input
            type="text"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={t('pricing.filterPlaceholder')}
            className="w-full pl-8 pr-3 py-1.5 text-xs bg-[#F6F7F9] border border-[#E2E6EC] rounded-md focus:outline-none focus:border-[#1D4ED8]"
          />
        </div>
        <div className="text-xs font-mono text-[#5A6577] flex flex-wrap items-center gap-3">
          <span>{t('pricing.rulesCount', { count: filtered.length })}</span>
          {syncInfo?.last_sync_at && (
            <span>{t('pricing.lastSync')} {formatTimestamp(syncInfo.last_sync_at)}</span>
          )}
          {syncInfo?.last_sync_error && (
            <span className="text-[#BE123C]">{t('pricing.syncError')} {syncInfo.last_sync_error}</span>
          )}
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

      <div className="bg-white border border-[#E2E6EC] rounded-lg overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-[#E2E6EC] bg-[#F6F7F9] text-[11px] font-medium text-[#5A6577]">
                <th className="py-2.5 px-4">{t('pricing.col.pattern')}</th>
                <th className="py-2.5 px-3">{t('pricing.col.displayName')}</th>
                <th className="py-2.5 px-3">{t('pricing.col.provider')}</th>
                <th className="py-2.5 px-3">{t('pricing.col.source')}</th>
                <th className="py-2.5 px-3 text-right">{t('pricing.col.input1m')}</th>
                <th className="py-2.5 px-3 text-right">{t('pricing.col.output1m')}</th>
                <th className="py-2.5 px-3 text-right">{t('pricing.col.cacheRead1m')}</th>
                <th className="py-2.5 px-3 text-right">{t('pricing.col.cacheWrite1m')}</th>
                <th className="py-2.5 px-4 text-right">{t('pricing.col.actions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#E2E6EC] text-xs">
              {loading && rules.length === 0 ? (
                <tr>
                  <td colSpan={9} className="py-8 text-center text-[#5A6577]">
                    {t('pricing.loading')}
                  </td>
                </tr>
              ) : (
                filtered.map((r) => (
                  <tr key={r.model_pattern} className="hover:bg-[#F6F7F9]">
                    <td className="py-2.5 px-4 font-mono font-medium text-[#121826]">
                      {r.model_pattern}
                    </td>
                    <td className="py-2.5 px-3 text-[#121826]">{r.display_name || '—'}</td>
                    <td className="py-2.5 px-3 text-[#5A6577]">{r.provider || '—'}</td>
                    <td className="py-2.5 px-3">
                      <span
                        className={`px-1.5 py-0.5 text-[10px] font-mono rounded ${
                          r.source === 'custom'
                            ? 'bg-[#EFF6FF] text-[#1D4ED8]'
                            : r.source === 'models.dev'
                              ? 'bg-[#ECFDF5] text-[#047857]'
                              : 'bg-[#F6F7F9] text-[#5A6577]'
                        }`}
                      >
                        {r.source || 'default'}
                      </span>
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums">
                      ${r.input_per_1m.toFixed(3)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums">
                      ${r.output_per_1m.toFixed(3)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#047857]">
                      ${r.cache_read_per_1m.toFixed(3)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[#B45309]">
                      ${r.cache_write_per_1m.toFixed(3)}
                    </td>
                    <td className="py-2.5 px-4 text-right whitespace-nowrap">
                      <button
                        type="button"
                        onClick={() =>
                          setEditing({
                            model_pattern: r.model_pattern,
                            display_name: r.display_name,
                            provider: r.provider,
                            input_per_1m: r.input_per_1m,
                            output_per_1m: r.output_per_1m,
                            cache_read_per_1m: r.cache_read_per_1m,
                            cache_write_per_1m: r.cache_write_per_1m,
                          })
                        }
                        className="p-1 text-[#5A6577] hover:text-[#1D4ED8]"
                        title="Edit"
                      >
                        <Pencil className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleDelete(r.model_pattern)}
                        className="p-1 ml-1 text-[#5A6577] hover:text-[#BE123C]"
                        title="Delete"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Add/Edit Modal */}
      {editing && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 p-4">
          <form
            onSubmit={(e) => void handleSave(e)}
            className="bg-white border border-[#E2E6EC] rounded-lg w-full max-w-md p-5 space-y-4 shadow-xl"
          >
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-[#121826]">{t('pricing.modalTitle')}</h2>
              <button
                type="button"
                onClick={() => setEditing(null)}
                className="text-[#5A6577] hover:text-[#121826]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="space-y-3 text-xs">
              <div>
                <label className="block text-[#5A6577] mb-1">{t('pricing.patternLabel')}</label>
                <input
                  type="text"
                  required
                  value={editing.model_pattern}
                  onChange={(e) => setEditing({ ...editing, model_pattern: e.target.value })}
                  placeholder="e.g. gpt-6.1-sol"
                  className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                />
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-[#5A6577] mb-1">Display Name</label>
                  <input
                    type="text"
                    value={editing.display_name}
                    onChange={(e) => setEditing({ ...editing, display_name: e.target.value })}
                    placeholder="GPT 6.1 Sol"
                    className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md"
                  />
                </div>
                <div>
                  <label className="block text-[#5A6577] mb-1">Provider</label>
                  <input
                    type="text"
                    value={editing.provider}
                    onChange={(e) => setEditing({ ...editing, provider: e.target.value })}
                    placeholder="openai"
                    className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-[#5A6577] mb-1">Input ($ / 1M)</label>
                  <input
                    type="number"
                    step="0.0001"
                    min="0"
                    value={editing.input_per_1m}
                    onChange={(e) => setEditing({ ...editing, input_per_1m: Number(e.target.value) })}
                    className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                  />
                </div>
                <div>
                  <label className="block text-[#5A6577] mb-1">Output ($ / 1M)</label>
                  <input
                    type="number"
                    step="0.0001"
                    min="0"
                    value={editing.output_per_1m}
                    onChange={(e) => setEditing({ ...editing, output_per_1m: Number(e.target.value) })}
                    className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                  />
                </div>
                <div>
                  <label className="block text-[#5A6577] mb-1">Cache Read ($ / 1M)</label>
                  <input
                    type="number"
                    step="0.0001"
                    min="0"
                    value={editing.cache_read_per_1m}
                    onChange={(e) =>
                      setEditing({ ...editing, cache_read_per_1m: Number(e.target.value) })
                    }
                    className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                  />
                </div>
                <div>
                  <label className="block text-[#5A6577] mb-1">Cache Write ($ / 1M)</label>
                  <input
                    type="number"
                    step="0.0001"
                    min="0"
                    value={editing.cache_write_per_1m}
                    onChange={(e) =>
                      setEditing({ ...editing, cache_write_per_1m: Number(e.target.value) })
                    }
                    className="w-full px-3 py-1.5 border border-[#E2E6EC] rounded-md font-mono"
                  />
                </div>
              </div>
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setEditing(null)}
                className="px-3 py-1.5 text-xs border border-[#E2E6EC] rounded-md text-[#5A6577]"
              >
                {t('pricing.cancel')}
              </button>
              <button
                type="submit"
                className="px-3 py-1.5 text-xs bg-[#1D4ED8] text-white rounded-md font-medium"
              >
                {t('pricing.saveRule')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
