import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { X, ChevronDown, Check } from 'lucide-react';
import type { AvailableModel } from '../types';
import { useI18n } from '../i18n';

export interface ModelComboboxProps {
  value: string;
  models: AvailableModel[];
  onChange: (val: string) => void;
  placeholder?: string;
  required?: boolean;
}

export function ModelCombobox({
  value,
  models,
  onChange,
  placeholder,
  required,
}: ModelComboboxProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [filtering, setFiltering] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);
  const [menuPos, setMenuPos] = useState<{
    top: number;
    left: number;
    width: number;
    openUp: boolean;
  } | null>(null);

  const containerRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  const query = filtering ? value.trim().toLowerCase() : '';
  const filtered =
    query === ''
      ? models
      : models.filter(
          (m) =>
            m.model.toLowerCase().includes(query) ||
            m.providers.join(' ').toLowerCase().includes(query),
        );

  const updatePos = useCallback(() => {
    const el = containerRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const spaceBelow = window.innerHeight - rect.bottom;
    const openUp = spaceBelow < 220 && rect.top > spaceBelow;
    setMenuPos({
      top: openUp ? rect.top - 4 : rect.bottom + 4,
      left: rect.left,
      width: Math.max(rect.width, 260),
      openUp,
    });
  }, []);

  useEffect(() => {
    if (!open) return;
    updatePos();
    const onScrollOrResize = () => updatePos();
    window.addEventListener('scroll', onScrollOrResize, true);
    window.addEventListener('resize', onScrollOrResize);
    return () => {
      window.removeEventListener('scroll', onScrollOrResize, true);
      window.removeEventListener('resize', onScrollOrResize);
    };
  }, [open, updatePos]);

  useEffect(() => {
    if (!open) return;
    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (
        containerRef.current?.contains(target) ||
        menuRef.current?.contains(target)
      ) {
        return;
      }
      setOpen(false);
      setFiltering(false);
    };
    document.addEventListener('mousedown', onMouseDown);
    return () => document.removeEventListener('mousedown', onMouseDown);
  }, [open]);

  useEffect(() => {
    setActiveIdx(0);
  }, [value, filtering]);

  const select = (val: string) => {
    onChange(val);
    setOpen(false);
    setFiltering(false);
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (!open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      setOpen(true);
      setFiltering(false);
      e.preventDefault();
      return;
    }
    if (!open) return;

    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (filtered.length > 0) {
        setActiveIdx((i) => (i + 1) % filtered.length);
      }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (filtered.length > 0) {
        setActiveIdx((i) => (i - 1 + filtered.length) % filtered.length);
      }
    } else if (e.key === 'Enter') {
      if (filtered.length > 0 && activeIdx >= 0 && activeIdx < filtered.length) {
        e.preventDefault();
        select(filtered[activeIdx].model);
      } else {
        setOpen(false);
        setFiltering(false);
      }
    } else if (e.key === 'Escape') {
      e.preventDefault();
      setOpen(false);
      setFiltering(false);
    }
  };

  return (
    <div ref={containerRef} className="relative flex-1 min-w-[220px]">
      <input
        ref={inputRef}
        type="text"
        required={required}
        value={value}
        onFocus={() => {
          setOpen(true);
          setFiltering(false);
        }}
        onClick={() => {
          if (!open) {
            setOpen(true);
            setFiltering(false);
          }
        }}
        onChange={(e) => {
          onChange(e.target.value);
          setOpen(true);
          setFiltering(true);
        }}
        onKeyDown={handleKeyDown}
        placeholder={placeholder}
        autoComplete="off"
        className="w-full pl-2.5 pr-12 py-1.5 bg-white border border-[#E2E6EC] rounded font-mono text-xs focus:outline-none focus:border-[#1D4ED8]"
      />
      <div className="absolute right-1 top-1/2 -translate-y-1/2 flex items-center gap-0.5">
        {value !== '' && (
          <button
            type="button"
            tabIndex={-1}
            onMouseDown={(e) => {
              e.preventDefault();
              onChange('');
              setOpen(true);
              setFiltering(true);
              inputRef.current?.focus();
            }}
            title="Clear model"
            className="p-1 text-[#8C96A5] hover:text-[#121826]"
          >
            <X className="w-3 h-3" />
          </button>
        )}
        <button
          type="button"
          tabIndex={-1}
          onMouseDown={(e) => {
            e.preventDefault();
            if (open) {
              setOpen(false);
              setFiltering(false);
            } else {
              setOpen(true);
              setFiltering(false);
              inputRef.current?.focus();
            }
          }}
          title="Toggle models list"
          className="p-1 text-[#5A6577] hover:text-[#121826]"
        >
          <ChevronDown
            className={`w-3.5 h-3.5 transition-transform ${open ? 'rotate-180' : ''}`}
          />
        </button>
      </div>

      {open &&
        menuPos &&
        createPortal(
          <div
            ref={menuRef}
            style={{
              top: menuPos.top,
              left: menuPos.left,
              width: menuPos.width,
              transform: menuPos.openUp ? 'translateY(-100%)' : undefined,
            }}
            className="fixed z-[60] bg-white border border-[#E2E6EC] rounded-md shadow-lg max-h-60 overflow-y-auto text-xs py-1"
          >
            {filtered.length > 0 ? (
              filtered.map((m, idx) => {
                const isSelected = m.model === value;
                const isActive = idx === activeIdx;
                return (
                  <button
                    key={m.model}
                    type="button"
                    onMouseDown={(e) => {
                      e.preventDefault();
                      select(m.model);
                    }}
                    onMouseEnter={() => setActiveIdx(idx)}
                    className={`w-full px-2.5 py-1.5 flex items-center justify-between gap-2 text-left ${
                      isActive ? 'bg-[#EEF2FF]' : 'hover:bg-[#F6F7F9]'
                    }`}
                  >
                    <div className="min-w-0 flex items-center gap-1.5">
                      <span className="font-mono text-[#121826] truncate">
                        {m.model}
                      </span>
                      {m.providers.length > 0 && (
                        <span className="shrink-0 px-1.5 py-0.5 rounded bg-[#F1F4F8] text-[#5A6577] text-[10px]">
                          {m.providers.join('/')}
                        </span>
                      )}
                    </div>
                    {isSelected && (
                      <Check className="w-3.5 h-3.5 text-[#1D4ED8] shrink-0" />
                    )}
                  </button>
                );
              })
            ) : value.trim() !== '' ? (
              <button
                type="button"
                onMouseDown={(e) => {
                  e.preventDefault();
                  select(value.trim());
                }}
                className="w-full px-2.5 py-1.5 text-left text-[#5A6577] hover:bg-[#F6F7F9]"
              >
                {t('combo.useCustomModel', { model: value.trim() })}
              </button>
            ) : (
              <div className="px-2.5 py-2 text-[#8C96A5]">
                {t('combo.noModelsLoaded')}
              </div>
            )}
          </div>,
          document.body,
        )}
    </div>
  );
}
