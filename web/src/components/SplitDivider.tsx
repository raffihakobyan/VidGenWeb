// Ручка-разделитель панелей: тянуть мышью, двойной клик — размер по умолчанию.
import { useRef } from 'react';
import { useT } from '../i18n';

export function SplitDivider({
  dir,
  onDrag,
  onReset,
}: {
  /** v — тянем по горизонтали (ширины), h — по вертикали (высоты). */
  dir: 'v' | 'h';
  onDrag: (deltaPx: number) => void;
  onReset: () => void;
}) {
  const t = useT();
  const drag = useRef<{ x: number; y: number } | null>(null);
  return (
    <div
      role="separator"
      aria-label={t('layout.reset')}
      title={t('layout.reset')}
      onDoubleClick={onReset}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        drag.current = { x: e.clientX, y: e.clientY };
      }}
      onPointerMove={(e) => {
        const d = drag.current;
        if (!d) return;
        onDrag(dir === 'v' ? e.clientX - d.x : e.clientY - d.y);
        drag.current = { x: e.clientX, y: e.clientY };
      }}
      onPointerUp={() => {
        drag.current = null;
      }}
      onPointerCancel={() => {
        drag.current = null;
      }}
      className={
        dir === 'v'
          ? 'w-[5px] shrink-0 cursor-col-resize hover:bg-accent/40 active:bg-accent/60'
          : 'h-[5px] shrink-0 cursor-row-resize hover:bg-accent/40 active:bg-accent/60'
      }
    />
  );
}
