// Выбор записи провайдера и модели (пусто = цепочка/первая модель).
// Модели живут в настройках записи (⚙, поле «Модели» или кнопка Check);
// здесь же можно вписать свою id разово + подсказка, если моделей нет.
import { useEffect, useState } from 'react';
import { api } from '../api/client';
import type { ProviderRecord } from '../api/pricing';
import { useT } from '../i18n';
import { useUI } from '../store/ui';

export function RecordPicker({
  kind,
  recordId,
  model,
  onRecord,
  onModel,
}: {
  kind: 'speech' | 'image' | 'text' | 'transcription';
  recordId: string;
  model: string;
  onRecord: (id: string) => void;
  onModel: (m: string) => void;
}) {
  const t = useT();
  const setProv = useUI((s) => s.setProv);
  const [recs, setRecs] = useState<ProviderRecord[]>([]);
  const [custom, setCustom] = useState(false);

  useEffect(() => {
    api<{ items: ProviderRecord[] }>(`/api/v1/providers?kind=${kind}`)
      .then((d) => setRecs(d.items.filter((r) => r.enabled && r.hasKey)))
      .catch(() => {});
  }, [kind]);

  const rec = recs.find((r) => r.id === recordId);
  const models = rec ? rec.models : [...new Set(recs.flatMap((r) => r.models))];
  const inp = 'w-full rounded border border-edge bg-panel2 px-1.5 py-1 text-xs outline-none';

  return (
    <div className="space-y-1.5">
      <div className="grid grid-cols-2 gap-1.5">
        <label className="text-xs text-gray-500">
          {t('voice.record')}
          <select value={recordId} onChange={(e) => { onRecord(e.target.value); onModel(''); setCustom(false); }} className={`${inp} mt-0.5`}>
            <option value="">{t('voice.auto')}</option>
            {recs.map((r) => (
              <option key={r.id} value={r.id}>{r.name}</option>
            ))}
          </select>
        </label>
        <label className="text-xs text-gray-500">
          {t('voice.model')}{' '}
          <button
            type="button"
            onClick={() => { setCustom(!custom); onModel(''); }}
            title={t('voice.modelCustom')}
            className="rounded border border-edge px-1 text-[10px] hover:border-accent"
          >
            ✎
          </button>
          {custom ? (
            <input
              value={model}
              onChange={(e) => onModel(e.target.value)}
              placeholder="model-id…"
              className={`${inp} mt-0.5 font-mono`}
            />
          ) : (
            <select
              value={model}
              onChange={(e) => onModel(e.target.value)}
              disabled={models.length === 0}
              className={`${inp} mt-0.5 font-mono`}
            >
              <option value="">{t('voice.modelAuto')}</option>
              {models.map((m) => (
                <option key={m} value={m}>{m}</option>
              ))}
            </select>
          )}
        </label>
      </div>
      {models.length === 0 && (
        <p className="text-[11px] text-warn">
          {t('voice.noModels')}{' '}
          <button type="button" onClick={() => setProv(true)} className="underline hover:text-accent">
            {t('onb.openProviders')}
          </button>
        </p>
      )}
    </div>
  );
}
