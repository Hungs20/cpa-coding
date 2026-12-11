import { useCallback, useEffect, useRef, useState } from 'react';
import { BarChart3, ListFilter, Tag, GitMerge, KeyRound, Trash2, X, Globe, Terminal, FlaskConical } from 'lucide-react';
import { clearRequests, getOverview, UnauthorizedError } from './api';
import type { OverviewResponse, TimeRange } from './types';
import { storeManagementKey } from './utils/auth';
import { useI18n, type Lang } from './i18n';
import { OverviewView } from './components/OverviewView';
import { RequestsView } from './components/RequestsView';
import { ComboRouterView } from './components/ComboRouterView';
import { CliSetupView } from './components/CliSetupView';
import { PricingView } from './components/PricingView';
import { PlaygroundView } from './components/PlaygroundView';
import { ConfirmDialog } from './components/ConfirmDialog';

type NavTab = 'overview' | 'requests' | 'combos' | 'playground' | 'setup' | 'pricing';

const LANG_OPTIONS: { id: Lang; label: string }[] = [
  { id: 'en', label: 'EN' },
  { id: 'zh', label: '中文' },
  { id: 'vi', label: 'VI' },
];

export function App() {
  const { lang, setLang, t } = useI18n();
  const [tab, setTab] = useState<NavTab>('overview');
  const [range, setRange] = useState<TimeRange>('24h');
  const [overview, setOverview] = useState<OverviewResponse | null>(null);
  const [loadingOverview, setLoadingOverview] = useState(false);

  const [modelFilter, setModelFilter] = useState('');
  const [providerFilter, setProviderFilter] = useState('');
  const [setupModel, setSetupModel] = useState('');
  const [playgroundModel, setPlaygroundModel] = useState('');
  const [playgroundOpened, setPlaygroundOpened] = useState(false);
  const [pollTick, setPollTick] = useState(0);
  const [connected, setConnected] = useState(false);

  const [needsAuth, setNeedsAuth] = useState(false);
  const [keyInput, setKeyInput] = useState('');
  const [authErr, setAuthErr] = useState('');
  const [showManageMenu, setShowManageMenu] = useState(false);
  const [confirmClear, setConfirmClear] = useState(false);

  const overviewRequest = useRef(0);
  const fetchOverview = useCallback(async () => {
    const request = ++overviewRequest.current;
    setLoadingOverview(true);
    try {
      const ov = await getOverview(range);
      if (request !== overviewRequest.current) return;
      setOverview(ov);
      setConnected(true);
      setNeedsAuth(false);
      setAuthErr('');
    } catch (err) {
      if (request !== overviewRequest.current) return;
      if (err instanceof UnauthorizedError) {
        setNeedsAuth(true);
        setConnected(false);
      } else {
        setConnected(false);
      }
    } finally {
      if (request === overviewRequest.current) setLoadingOverview(false);
    }
  }, [range]);

  useEffect(() => {
    void fetchOverview();
  }, [fetchOverview]);

  useEffect(() => {
    if (needsAuth) return;
    const refreshActiveTab = () => {
      if (document.hidden) return;
      if (tab === 'overview') {
        void fetchOverview();
      } else if (tab === 'requests') {
        setPollTick((t) => t + 1);
      }
    };
    const id = window.setInterval(refreshActiveTab, 15000);
    const onVisibilityChange = () => {
      if (!document.hidden) {
        refreshActiveTab();
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      window.clearInterval(id);
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [needsAuth, tab, fetchOverview]);

  const handleSaveKey = (e: React.FormEvent) => {
    e.preventDefault();
    if (!keyInput.trim()) {
      setAuthErr(t('auth.required'));
      return;
    }
    storeManagementKey(keyInput);
    setKeyInput('');
    setNeedsAuth(false);
    void fetchOverview();
  };

  const handleResetKey = () => {
    setShowManageMenu(false);
    ++overviewRequest.current;
    storeManagementKey('');
    setNeedsAuth(true);
  };

  const handleClearLogs = async () => {
    await clearRequests();
    setConfirmClear(false);
    setShowManageMenu(false);
    void fetchOverview();
  };

  const availableModels = (overview?.model_breakdown ?? [])
    .map((m) => m.model)
    .filter((m) => m && m !== '(unknown)');

  const availableProviders = (overview?.provider_breakdown ?? [])
    .map((p) => p.provider)
    .filter((p) => p && p !== '(unknown)');

  const handleSelectModelFromOverview = (model: string) => {
    setModelFilter(model);
    setProviderFilter('');
    setTab('requests');
  };

  const handleSelectProviderFromOverview = (provider: string) => {
    setProviderFilter(provider);
    setModelFilter('');
    setTab('requests');
  };

  return (
    <div className="min-h-screen flex flex-col bg-[#F6F7F9] text-[#121826]">
      <header className="sticky top-0 z-30 flex min-h-14 flex-wrap items-center justify-between gap-2 border-b border-[#E2E6EC] bg-white py-2 pl-4 pr-16 sm:pl-6">
        <div className="flex shrink-0 items-center gap-2">
          <span className="h-2.5 w-2.5 rounded-sm bg-[#1D4ED8]" />
          <span className="text-sm font-semibold tracking-tight">CPACoding</span>
        </div>
        <div className="relative flex items-center gap-2 text-xs">
          <span
            className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[11px] font-mono font-medium ${
              connected
                ? 'bg-[#ECFDF5] text-[#047857]'
                : 'bg-[#FFF1F2] text-[#BE123C]'
            }`}
          >
            <span
              className={`w-1.5 h-1.5 rounded-full ${
                connected ? 'bg-[#047857]' : 'bg-[#BE123C]'
              }`}
            />
            {connected ? t('status.live') : needsAuth ? t('status.auth') : t('status.offline')}
          </span>

          {tab === 'overview' && !needsAuth && (
            <select
              aria-label={t('header.range')}
              value={range}
              onChange={(event) => setRange(event.target.value as TimeRange)}
              className="rounded-md border border-[#E2E6EC] bg-[#F6F7F9] px-2 py-1 text-[11px] font-medium"
            >
              {(['1h', '24h', '7d', '30d', 'all'] as const).map((period) => (
                <option key={period} value={period}>{t(`overview.range.${period}`)}</option>
              ))}
            </select>
          )}

          {/* Compact Language Dropdown */}
          <div className="relative flex items-center" title="Language">
            <Globe className="w-3.5 h-3.5 text-[#5A6577] absolute left-2 pointer-events-none" />
            <select
              aria-label="Language"
              value={lang}
              onChange={(e) => setLang(e.target.value as Lang)}
              className="pl-7 pr-2 py-1 text-[11px] font-medium bg-[#F6F7F9] border border-[#E2E6EC] rounded-md text-[#121826] hover:bg-white focus:outline-none focus:border-[#1D4ED8] cursor-pointer"
            >
              {LANG_OPTIONS.map((opt) => (
                <option key={opt.id} value={opt.id}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>

          {!needsAuth && (
            <div className="relative">
              <button
                type="button"
                onClick={() => setShowManageMenu((v) => !v)}
                className="px-2.5 py-1 text-[11px] font-medium border border-[#E2E6EC] rounded-md text-[#5A6577] hover:text-[#121826] hover:bg-[#F6F7F9]"
              >
                {t('header.manage')}
              </button>

              {showManageMenu && (
                <div className="absolute left-0 top-9 w-56 bg-white border border-[#E2E6EC] rounded-lg shadow-lg p-1.5 font-sans z-40">
                  <div className="flex items-center justify-between px-2.5 py-1 text-[11px] text-[#5A6577] border-b border-[#E2E6EC] mb-1">
                    <span>{t('header.pluginActions')}</span>
                    <button type="button" onClick={() => setShowManageMenu(false)}>
                      <X className="w-3 h-3" />
                    </button>
                  </div>
                  <button
                    type="button"
                    onClick={handleResetKey}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 text-xs text-left rounded hover:bg-[#F6F7F9] text-[#121826]"
                  >
                    <KeyRound className="w-3.5 h-3.5 text-[#5A6577]" />
                    {t('header.changeKey')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmClear(true)}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 text-xs text-left rounded hover:bg-[#FFF1F2] text-[#BE123C]"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    {t('header.clearLogs')}
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      </header>

      <div className="flex flex-1">
        <aside className="w-12 shrink-0 border-r border-[#E2E6EC] bg-white sm:w-44">
          <nav aria-label={t('header.navigation')} className="sticky top-24 space-y-1 p-1.5 sm:top-16 sm:p-3">
            {([
              ['overview', t('nav.overview'), BarChart3],
              ['requests', t('nav.requests'), ListFilter],
              ['combos', t('nav.combos'), GitMerge],
              ['playground', 'Playground', FlaskConical],
              ['pricing', t('nav.pricing'), Tag],
              ['setup', t('nav.setup'), Terminal],
            ] as const).map(([id, label, Icon]) => (
              <button
                key={id}
                type="button"
                onClick={() => {
                  if (id === 'playground') setPlaygroundOpened(true);
                  setTab(id);
                }}
                aria-current={tab === id ? 'page' : undefined}
                title={label}
                className={`flex w-full items-center justify-center gap-2 rounded-md px-2 py-2.5 text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[#1D4ED8] sm:justify-start ${tab === id
                  ? 'bg-[#EFF6FF] text-[#1D4ED8]'
                  : 'text-[#5A6577] hover:bg-[#F6F7F9] hover:text-[#121826]'}`}
              >
                <Icon className="h-4 w-4 shrink-0" aria-hidden="true" />
                <span className="sr-only sm:not-sr-only">{label}</span>
              </button>
            ))}
          </nav>
        </aside>
        <main className="mx-auto w-full min-w-0 max-w-[1440px] flex-1 px-3 py-6 sm:px-6">
        {needsAuth ? (
          <div className="max-w-md mx-auto mt-12 bg-white border border-[#E2E6EC] rounded-lg p-6 space-y-4">
            <div className="flex items-center gap-2.5">
              <KeyRound className="w-5 h-5 text-[#1D4ED8]" />
              <div>
                <h1 className="text-sm font-semibold text-[#121826]">
                  {t('auth.title')}
                </h1>
                <p className="text-xs text-[#5A6577]">
                  {t('auth.subtitle')}
                </p>
              </div>
            </div>

            <form onSubmit={handleSaveKey} className="space-y-3">
              <input
                type="password"
                value={keyInput}
                onChange={(e) => setKeyInput(e.target.value)}
                placeholder={t('auth.placeholder')}
                autoFocus
                className="w-full px-3 py-2 text-xs font-mono border border-[#E2E6EC] rounded-md focus:outline-none focus:border-[#1D4ED8]"
              />
              {authErr && <p className="text-xs text-[#BE123C]">{authErr}</p>}
              <button
                type="submit"
                className="w-full py-2 text-xs font-medium bg-[#1D4ED8] text-white rounded-md hover:bg-[#1E40AF]"
              >
                {t('auth.connect')}
              </button>
            </form>
          </div>
        ) : (
          <>
            {tab === 'overview' && (
              <OverviewView
                data={overview}
                loading={loadingOverview}
                onRefresh={() => void fetchOverview()}
                onSelectModel={handleSelectModelFromOverview}
                onSelectProvider={handleSelectProviderFromOverview}
              />
            )}

            {tab === 'requests' && (
              <RequestsView
                initialModelFilter={modelFilter}
                initialProviderFilter={providerFilter}
                availableModels={availableModels}
                availableProviders={availableProviders}
                pollTick={pollTick}
                onDataChanged={() => void fetchOverview()}
              />
            )}

            {tab === 'combos' && (
              <ComboRouterView
                knownModels={availableModels}
                onOpenPlayground={(m) => {
                  setPlaygroundModel(m);
                  setPlaygroundOpened(true);
                  setTab('playground');
                }}
                onOpenSetup={(m) => {
                  setSetupModel(m);
                  setTab('setup');
                }}
              />
            )}

            {playgroundOpened && (
              <div hidden={tab !== 'playground'}>
                <PlaygroundView model={playgroundModel} onModelChange={setPlaygroundModel} knownModels={availableModels} />
              </div>
            )}

            {tab === 'setup' && (
              <CliSetupView
                knownModels={availableModels}
                initialModel={setupModel}
              />
            )}

            {tab === 'pricing' && (
              <PricingView onPricingChanged={() => void fetchOverview()} />
            )}
          </>
        )}
        </main>
      </div>
      {confirmClear && (
        <ConfirmDialog title={t('header.clearLogs')} description={t('header.clearLogsConfirm')}
          onCancel={() => setConfirmClear(false)} onConfirm={handleClearLogs} />
      )}
    </div>
  );
}

export default App;
