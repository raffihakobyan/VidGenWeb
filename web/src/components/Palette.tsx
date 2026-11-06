// Палитра команд Ctrl+K (§4.4). Недоступные — с причиной, а не скрыты.
// Навигация: стрелки + Enter, Esc закрывает.
import { useEffect, useMemo, useRef, useState } from 'react';
import { formatShortcut, resolvedShortcuts, useKeymap } from '../commands/keymaps';
import { listCommands, runCommand } from '../commands/registry';
import { useT } from '../i18n';
import { useUI } from '../store/ui';
import { useEsc } from './useEsc';

export function Palette() {
  const open = useUI((s) => s.paletteOpen);
  return open ? <PaletteBody /> : null;
}

// Тело живёт, только пока палитра открыта: запрос и выбор начинаются с нуля,
// а окно стоит в стеке оверлеев — Esc закрывает его при любом фокусе, и
// клавиши монтажа под ним молчат.
function PaletteBody() {
  const t = useT();
  const kmRev = useKeymap((s) => s.preset + JSON.stringify(s.custom));
  const setOpen = useUI((s) => s.setPalette);
  const [query, setQuery] = useState('');
  const [sel, setSel] = useState(0);
  const listRef = useRef<HTMLUListElement>(null);
  useEsc(() => setOpen(false));

  const items = useMemo(() => {
    const q = query.trim().toLowerCase();
    return listCommands()
      .filter((cmd) => cmd.palette !== false)
      .map((cmd) => ({
        cmd,
        reason: cmd.available?.() ?? null,
        title: t(cmd.longTitleKey ?? cmd.titleKey),
        keys: resolvedShortcuts(cmd.id, cmd.shortcuts)[0],
      }))
      .filter((x) => !q || x.title.toLowerCase().includes(q) || x.cmd.id.toLowerCase().includes(q));
    // kmRev — свои клавиши читаются мимо React (resolvedShortcuts).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query, t, kmRev]);

  useEffect(() => {
    listRef.current?.children[sel]?.scrollIntoView({ block: 'nearest' });
  }, [sel]);

  const launch = (index: number) => {
    const it = items[index];
    if (it && !it.reason) {
      setOpen(false);
      void runCommand(it.cmd.id);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24"
      onClick={() => setOpen(false)}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t('palette.title')}
        className="w-[480px] max-w-[calc(100vw-2rem)] rounded-lg border border-edge bg-panel shadow-xl"
        onClick={(e) => e.stopPropagation()}
        // Стрелки — на всём окне: после клика по списку фокус уходит из поля.
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') {
            e.preventDefault();
            setSel((s) => Math.min(items.length - 1, s + 1));
          } else if (e.key === 'ArrowUp') {
            e.preventDefault();
            setSel((s) => Math.max(0, s - 1));
          }
        }}
      >
        <div className="border-b border-edge p-2">
          <input
            autoFocus
            value={query}
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-activedescendant={items[sel] ? `palette-${items[sel].cmd.id}` : undefined}
            onChange={(e) => {
              setQuery(e.target.value);
              setSel(0);
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') launch(sel);
            }}
            placeholder={t('palette.placeholder')}
            className="w-full bg-transparent px-2 py-1 outline-none placeholder:text-gray-500"
          />
        </div>
        <ul id="palette-list" role="listbox" ref={listRef} className="max-h-72 overflow-auto p-1">
          {items.length === 0 && <li className="px-3 py-2 text-gray-500">{t('palette.empty')}</li>}
          {items.map(({ cmd, reason, title, keys }, i) => (
            <li key={cmd.id} id={`palette-${cmd.id}`} role="option" aria-selected={i === sel}>
              <button
                type="button"
                disabled={!!reason}
                onClick={() => launch(i)}
                onMouseEnter={() => setSel(i)}
                className={`flex w-full items-center justify-between rounded px-3 py-2 text-left disabled:opacity-50 disabled:hover:bg-transparent ${i === sel ? 'bg-panel2' : 'hover:bg-panel2'}`}
              >
                <span>
                  {title}
                  {reason && (
                    <span className="ml-2 text-xs text-gray-500">
                      {t('palette.unavailable')}: {reason}
                    </span>
                  )}
                </span>
                {keys && (
                  <kbd className="ml-2 shrink-0 rounded border border-edge bg-panel2 px-1.5 py-0.5 font-mono text-[11px] text-gray-400">
                    {formatShortcut(keys)}
                  </kbd>
                )}
              </button>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
