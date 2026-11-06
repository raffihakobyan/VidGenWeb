// Мастер первого запуска (§19): окружение → провайдеры → готово.
import { useEffect, useState } from 'react';
import { api, fetchHealth, type Health } from '../api/client';
import { useT } from '../i18n';
import { useUI } from '../store/ui';

export function OnboardingModal({ onDone }: { onDone: () => void }) {
  const t = useT();
  const setProv = useUI((s) => s.setProv);
  const [step, setStep] = useState(0);
  const [health, setHealth] = useState<Health | null>(null);
  const [provCount, setProvCount] = useState(-1);

  useEffect(() => {
    fetchHealth()
      .then(setHealth)
      .catch(() => {});
    api<{ items: { hasKey: boolean; enabled: boolean }[] }>('/api/v1/providers')
      .then((d) => setProvCount(d.items.filter((r) => r.hasKey && r.enabled).length))
      .catch(() => setProvCount(0));
  }, []);

  const row = (label: string, ok: boolean, ver?: string) => (
    <li className="flex items-center gap-2 rounded border border-edge px-2 py-1.5 text-xs">
      <span className={ok ? 'text-ok' : 'text-bad'}>●</span>
      <span className="flex-1">{label}</span>
      <span className="font-mono text-[11px] text-gray-500">
        {ok ? `${t('onb.ok')} ${ver || ''}` : t('onb.missing')}
      </span>
    </li>
  );

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24">
      <div role="dialog" aria-modal="true" aria-label={t('onb.title')} className="w-[440px] rounded-lg border border-edge bg-panel p-4">
        <h3 className="mb-1 font-semibold">👋 {t('onb.title')}</h3>
        <p className="mb-3 text-xs text-gray-500">
          {[t('onb.step1'), t('onb.step2'), t('onb.step3')][step]} · {step + 1}/3
        </p>
        {step === 0 && (
          <ul className="space-y-1.5">
            {row('ffmpeg', !!health?.ffmpeg, health?.ffmpeg)}
            {row('yt-dlp', !!health?.ytdlp, health?.ytdlp)}
          </ul>
        )}
        {step === 1 && (
          <div className="space-y-2 text-xs text-gray-300">
            <p>
              {provCount < 0 ? '…' : provCount === 0 ? t('voice.noRecord') : `● ${provCount}`}
            </p>
            <button
              onClick={() => setProv(true)}
              className="w-full rounded border border-edge px-2 py-1.5 hover:border-accent"
            >
              ⚙ {t('onb.openProviders')}
            </button>
          </div>
        )}
        {step === 2 && <p className="text-sm">{t('onb.step3')} ✓</p>}
        <div className="mt-4 flex justify-between">
          <button
            disabled={step === 0}
            onClick={() => setStep(step - 1)}
            className="rounded border border-edge px-3 py-1 text-sm disabled:opacity-40"
          >
            {t('onb.back')}
          </button>
          {step < 2 ? (
            <button onClick={() => setStep(step + 1)} className="rounded border border-accent px-3 py-1 text-sm text-accent">
              {t('onb.next')}
            </button>
          ) : (
            <button onClick={onDone} className="rounded border border-accent px-3 py-1 text-sm text-accent">
              {t('onb.done')}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
