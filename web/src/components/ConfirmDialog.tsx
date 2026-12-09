import { useEffect, useRef, useState } from 'react';
import { Trash2 } from 'lucide-react';
import { useI18n } from '../i18n';

interface Props {
  title: string;
  description: string;
  onCancel: () => void;
  onConfirm: () => Promise<void>;
}

export function ConfirmDialog({ title, description, onCancel, onConfirm }: Props) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);

  const confirm = async () => {
    setPending(true);
    setError('');
    try {
      await onConfirm();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setPending(false);
    }
  };

  return (
    <dialog
      ref={dialog}
      aria-label={title}
      onCancel={(event) => {
        event.preventDefault();
        if (!pending) onCancel();
      }}
      className="m-auto max-h-[90dvh] w-[calc(100%_-_2rem)] max-w-sm overflow-auto rounded-xl border border-[#E2E6EC] bg-white p-0 text-[#121826] shadow-xl backdrop:bg-[#121826]/45"
    >
      <div className="flex items-start gap-3 p-5">
        <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-[#FFF1F2] text-[#BE123C]">
          <Trash2 className="h-4 w-4" aria-hidden="true" />
        </span>
        <div className="min-w-0">
          <h2 className="font-semibold">{title}</h2>
          <p className="mt-1 break-words text-sm text-[#5A6577]">{description}</p>
          {error && <p className="mt-2 break-words text-xs text-[#BE123C]" role="alert">{error}</p>}
        </div>
      </div>
      <div className="flex flex-wrap justify-end gap-2 border-t border-[#E2E6EC] bg-[#F6F7F9] px-5 py-3">
        <button type="button" autoFocus disabled={pending} onClick={onCancel}
          className="rounded-md border border-[#E2E6EC] bg-white px-3 py-2 text-xs font-medium hover:bg-[#F6F7F9] disabled:opacity-50">
          {t('combo.cancel')}
        </button>
        <button type="button" disabled={pending} aria-busy={pending} onClick={() => void confirm()}
          className="rounded-md bg-[#BE123C] px-3 py-2 text-xs font-medium text-white hover:bg-[#9F1239] disabled:opacity-50">
          {pending ? t('confirm.deleting') : title}
        </button>
      </div>
    </dialog>
  );
}
