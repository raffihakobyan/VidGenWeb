// Контекстное меню (правый клик): пункты из реестра команд (§4.4).
// Закрытие: выбор, клик мимо, Esc, скролл.
import { useLayoutEffect, useRef, useState } from 'react';
import { useEsc } from './useEsc';

export interface CtxItem {
  id: string;
  label: string;
  shortcut?: string;
  /** Причина недоступности — пункт серый, причина в подсказке. */
  disabled?: string | null;
  danger?: boolean;
  sepBefore?: boolean;
}

interface Props {
  x: number;
  y: number;
  items: CtxItem[];
  onAction: (id: string) => void;
  onClose: () => void;
}

export function ContextMenu({ x, y, items, onAction, onClose }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ x, y });
  useEsc(onClose);

  // Отзеркалить от краёв экрана.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    setPos({
      x: Math.max(8, Math.min(x, window.innerWidth - r.width - 8)),
      y: Math.max(8, Math.min(y, window.innerHeight - r.height - 8)),
    });
  }, [x, y]);

  useLayoutEffect(() => {
    const outside = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) onClose();
    };
    const scroll = () => onClose();
    window.addEventListener('mousedown', outside);
    window.addEventListener('wheel', scroll, true);
    window.addEventListener('resize', scroll);
    return () => {
      window.removeEventListener('mousedown', outside);
      window.removeEventListener('wheel', scroll, true);
      window.removeEventListener('resize', scroll);
    };
  }, [onClose]);

  return (
    <div
      ref={ref}
      role="menu"
      className="fixed z-50 min-w-56 rounded-md border border-edge bg-panel py-1 shadow-xl"
      style={{ left: pos.x, top: pos.y }}
    >
      {items.map((it) => (
        <div key={it.id}>
          {it.sepBefore && <div className="mx-2 my-1 border-t border-edge" />}
          <button
            role="menuitem"
            disabled={!!it.disabled}
            title={it.disabled ?? undefined}
            onClick={() => onAction(it.id)}
            className={`flex w-full items-center gap-3 px-3 py-1.5 text-left text-xs ${
              it.disabled
                ? 'cursor-default text-gray-600'
                : it.danger
                  ? 'text-bad hover:bg-panel2'
                  : 'hover:bg-panel2'
            }`}
          >
            <span className="flex-1">{it.label}</span>
            {it.shortcut && <span className="font-mono text-[10px] text-gray-500">{it.shortcut}</span>}
          </button>
        </div>
      ))}
    </div>
  );
}
