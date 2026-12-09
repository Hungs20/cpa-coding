import { useEffect, useState } from 'react';
import { ChevronDown } from 'lucide-react';
import { getCacheComparison } from '../api';
import { useI18n } from '../i18n';
import type { CacheDiagnostic } from '../types';
import { formatPercent } from '../utils/format';

function rate(row: CacheDiagnostic): string {
  const total = row.input_tokens + row.cache_read_tokens + row.cache_write_tokens;
  return total > 0 ? formatPercent(row.cache_read_tokens / total) : '—';
}

export function RequestCacheComparison({ id }: { id: number }) {
  const { t } = useI18n();
  const [requested, setRequested] = useState(false);
  const [result, setResult] = useState<{ current?: CacheDiagnostic; previous?: CacheDiagnostic }>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!requested) return;
    const controller = new AbortController();
    void getCacheComparison(id, controller.signal).then((data) => {
      if (!controller.signal.aborted) setResult(data);
    }).catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    });
    return () => controller.abort();
  }, [id, requested]);

  const { current, previous } = result ?? {};
  return (
    <details className="group text-xs" onToggle={(event) => {
      if (event.currentTarget.open) setRequested(true);
    }}>
      <summary className="inline-flex cursor-pointer list-none items-center gap-1 text-[#1D4ED8] hover:underline">
        <ChevronDown className="h-3.5 w-3.5 transition-transform group-open:rotate-180" aria-hidden="true" />
        {t('cache.compare')}
      </summary>
      <div className="mt-2 space-y-1 rounded-md border border-[#E2E6EC] bg-white p-3 text-[#5A6577]">
        {failed ? <p role="status">{t('cache.compareError')}</p> :
          !result ? <p role="status">{t('cache.loading')}</p> :
            !current || !previous ? <p>{t('cache.noComparison')}</p> : (
              <>
                <p className="flex flex-wrap items-baseline gap-x-2">
                  <span>{t('cache.previousRequest', { id: previous.id })}</span>
                  <span className="font-mono font-medium text-[#121826]">{rate(previous)} → {rate(current)}</span>
                  {current.cache_drop && <span className="font-semibold text-[#BE123C]">{t('cache.drop')}</span>}
                </p>
                {current.session_source === 'inferred' && <p>{t('cache.inferred')}</p>}
                {!!current.signals?.length && (
                  <ul className="list-disc space-y-0.5 pl-4">
                    {current.signals.map((signal) => <li key={signal}>{t(`cache.${signal}`)}</li>)}
                  </ul>
                )}
              </>
            )}
      </div>
    </details>
  );
}
