// Тосты ошибок: что случилось + действие, детали — под раскрытием (§18).
import { useEffect, useState } from 'react';
import { useT } from '../i18n';
import { useUI, type Toast } from '../store/ui';

function Item({ toast }: { toast: Toast }) {
  const t = useT();
  const dismiss = useUI((s) => s.dismissToast);
  const [open, setOpen] = useState(false);
  const [hover, setHover] = useState(false);
  // Простое уведомление уходит само; сообщение с действием или деталями
  // (обычно это ошибка) ждёт, пока его закроют, и не уходит из-под курсора.
  const sticky = !!toast.action || !!toast.details || hover;
  useEffect(() => {
    if (sticky) return;
    const id = setTimeout(() => dismiss(toast.id), 8000);
    return () => clearTimeout(id);
  }, [sticky, toast.id, dismiss]);
  return (
    <div
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      className="w-80 rounded border border-edge bg-panel2 p-2 shadow-lg"
    >
      <p className="text-xs">{toast.message}</p>
      {toast.action && <p className="mt-1 text-xs text-accent">{toast.action}</p>}
      {toast.details && (
        <button
          onClick={() => setOpen(!open)}
          className="mt-1 font-mono text-[11px] text-gray-500 hover:text-gray-300"
        >
          {open ? '▲' : '▼'} {t('common.details')}
        </button>
      )}
      {open && toast.details && (
        <pre className="mt-1 max-h-24 overflow-auto whitespace-pre-wrap font-mono text-[11px] text-gray-400">
          {toast.details}
        </pre>
      )}
      <button
        onClick={() => dismiss(toast.id)}
        aria-label={t('common.close')}
        className="mt-1 text-[11px] text-gray-500 hover:text-gray-300"
      >
        ✕
      </button>
    </div>
  );
}

export function Toasts() {
  const toasts = useUI((s) => s.toasts);
  return (
    <div className="fixed bottom-3 right-3 z-[70] space-y-2">
      {toasts.map((x) => (
        <Item key={x.id} toast={x} />
      ))}
    </div>
  );
}
