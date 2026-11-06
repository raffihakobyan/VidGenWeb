// Генерация картинки: промпт → задача → ассет в библиотеке (§10).
import { useEffect, useState } from 'react';
import { api } from '../api/client';
import {
  estimateImage,
  fmtCost,
  imageRecords,
  priced,
  type ProviderRecord,
} from '../api/pricing';
import { useT } from '../i18n';
import { useJobs } from '../store/jobs';
import { useUI, type ImageInsert } from '../store/ui';
import { RecordPicker } from './RecordPicker';
import { useDialog, useEsc } from './useEsc';

const SIZES: [string, number, number][] = [
  ['9:16', 1080, 1920],
  ['1:1', 1024, 1024],
  ['16:9', 1920, 1080],
];

export function ImageGenModal({
  onClose,
  insert,
}: {
  onClose: () => void;
  /** Точка вставки (из меню таймлайна); без неё — только в библиотеку. */
  insert?: ImageInsert | null;
}) {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const refreshJobs = useJobs((s) => s.refresh);
  const [prompt, setPrompt] = useState('');
  const [negative, setNegative] = useState('');
  const [size, setSize] = useState(0);
  const [recs, setRecs] = useState<ProviderRecord[]>([]);
  const [recId, setRecId] = useState('');
  const [model, setModel] = useState('');
  useEsc(onClose);
  const dialog = useDialog<HTMLDivElement>(t('img.generate'));

  useEffect(() => {
    imageRecords()
      .then(setRecs)
      .catch(() => {});
  }, []);

  const priceRec = (recId && recs.find((r) => r.id === recId)) || priced(recs);
  const [, w, h] = SIZES[size];

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24"
      onClick={onClose}
    >
      <div
        {...dialog}
        className="w-[420px] space-y-2 rounded-lg border border-edge bg-panel p-4 outline-none"
        onClick={(e) => e.stopPropagation()}
      >
        <h3 className="font-semibold">🖼 {t('img.generate')}</h3>
        <label className="block text-xs text-gray-500">
          {t('img.prompt')}
          <textarea
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            rows={3}
            autoFocus
            className="mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1.5 text-sm outline-none focus:border-accent"
          />
        </label>
        <label className="block text-xs text-gray-500">
          {t('img.negative')}
          <input
            value={negative}
            onChange={(e) => setNegative(e.target.value)}
            className="mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none"
          />
        </label>
        <RecordPicker kind="image" recordId={recId} model={model} onRecord={setRecId} onModel={setModel} />
        <div className="flex items-center gap-2">
          <label className="text-xs text-gray-500">
            {t('img.size')}
            <select
              value={size}
              onChange={(e) => setSize(Number(e.target.value))}
              className="ml-1 rounded border border-edge bg-panel2 px-1 py-1"
            >
              {SIZES.map(([label], i) => (
                <option key={label} value={i}>
                  {label}
                </option>
              ))}
            </select>
          </label>
          <span className="flex-1" />
          <span className="text-[11px] text-gray-500">
            {priceRec
              ? `${t('voice.estimate')}: ${fmtCost(estimateImage(priceRec), priceRec.currency)} · ${priceRec.name}`
              : t('img.noRecord')}
          </span>
        </div>
        {insert && <p className="text-[11px] text-accent">{t('img.insertNote')}</p>}
        <div className="flex justify-end gap-2">
          <button
            onClick={onClose}
            className="rounded border border-edge px-3 py-1 text-sm hover:border-accent"
          >
            {t('proj.cancel')}
          </button>
          <button
            disabled={!prompt.trim()}
            onClick={() =>
              api('/api/v1/jobs', {
                method: 'POST',
                body: JSON.stringify({
                  kind: 'image.generate',
                  params: {
                    prompt: prompt.trim(), negative, width: w, height: h,
                    recordId: recId || undefined, model: model || undefined,
                    ...(insert ? { insert } : {}),
                  },
                }),
              })
                .then(() => {
                  pushToast({ message: t('img.queued') });
                  void refreshJobs();
                  onClose();
                })
                .catch((e: Error) => pushToast({ message: e.message }))
            }
            className="rounded border border-accent px-3 py-1 text-sm text-accent disabled:opacity-40"
          >
            {t('img.generate')}
          </button>
        </div>
      </div>
    </div>
  );
}
