// Диагностика: предпросмотр содержимого + скачивание архива (§17/§18).
// Ключей в архиве нет никогда.
import { useEffect, useState } from 'react';
import { api, getToken } from '../api/client';
import { useT } from '../i18n';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';

export function DiagnosticsModal() {
  const t = useT();
  const setDiag = useUI((s) => s.setDiag);
  const pushToast = useUI((s) => s.pushToast);
  const [files, setFiles] = useState<{ name: string; size: number }[]>([]);
  useEsc(() => setDiag(false));
  const dialog = useDialog<HTMLDivElement>(t('help.diag'));

  useEffect(() => {
    api<{ items: { name: string; size: number }[] }>('/api/v1/diagnostics/preview')
      .then((d) => setFiles(d.items))
      .catch((e: Error) => pushToast({ message: e.message }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const download = () => {
    fetch('/api/v1/diagnostics/export', {
      method: 'POST',
      headers: { Authorization: `Bearer ${getToken()}` },
    })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const blob = await res.blob();
        const a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = 'vidgen-diagnostics.zip';
        a.click();
        URL.revokeObjectURL(a.href);
      })
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24" onClick={() => setDiag(false)}>
      <div {...dialog} className="w-[420px] rounded-lg border border-edge bg-panel p-4 outline-none" onClick={(e) => e.stopPropagation()}>
        <div className="mb-2 flex items-center">
          <h3 className="font-semibold">🩺 {t('help.diag')}</h3>
          <span className="flex-1" />
          <button onClick={() => setDiag(false)} aria-label={t('common.close')} className="text-gray-500 hover:text-gray-300">✕</button>
        </div>
        <p className="mb-1 text-xs text-gray-500">{t('diag.preview')}:</p>
        <ul className="mb-2 max-h-48 space-y-0.5 overflow-y-auto rounded border border-edge p-2 font-mono text-[11px]">
          {files.map((f) => (
            <li key={f.name} className="flex justify-between gap-2">
              <span className="truncate">{f.name}</span>
              <span className="text-gray-500">{f.size >= 1024 ? `${(f.size / 1024).toFixed(1)} ${t('common.kb')}` : `${f.size} ${t('common.byte')}`}</span>
            </li>
          ))}
        </ul>
        <p className="mb-3 text-[11px] text-ok">{t('diag.nokeys')}</p>
        <button onClick={download} className="w-full rounded border border-accent px-3 py-1.5 text-sm text-accent">
          {t('diag.export')}
        </button>
      </div>
    </div>
  );
}
