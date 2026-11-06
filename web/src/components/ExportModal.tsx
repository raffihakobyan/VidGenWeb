// Экспорт: пресеты, предполётка, очередь, скачивание (§13).
import { useEffect, useState } from 'react';
import { api, downloadExport } from '../api/client';
import { useT } from '../i18n';
import { useJobs } from '../store/jobs';
import { useProject } from '../store/project';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';

interface Preset {
  id: string;
  name: string;
  width: number;
  height: number;
  videoCodec: string;
  audioCodec: string;
  container: string;
  lufsTarget: number;
  lufsOff: boolean;
  limitSec: number;
}

interface Preflight {
  ok: boolean;
  errors: string[];
  warnings: string[];
  sizeBytes: number;
  durSec: number;
}

function humanSize(n: number, t: (k: 'common.byte' | 'common.kb' | 'common.mb') => string): string {
  if (n < 1024) return `${n} ${t('common.byte')}`;
  if (n < 1 << 20) return `${Math.round(n / 1024)} ${t('common.kb')}`;
  return `${(n / (1 << 20)).toFixed(1)} ${t('common.mb')}`;
}

const PRESET_NAME: Record<string, 'exp.preset.shorts' | 'exp.preset.tiktok' | 'exp.preset.reels' | 'exp.preset.youtube1080' | 'exp.preset.youtube4k' | 'exp.preset.master' | 'exp.preset.master-h264' | 'exp.preset.audio'> = {
  shorts: 'exp.preset.shorts',
  tiktok: 'exp.preset.tiktok',
  reels: 'exp.preset.reels',
  youtube1080: 'exp.preset.youtube1080',
  youtube4k: 'exp.preset.youtube4k',
  master: 'exp.preset.master',
  'master-h264': 'exp.preset.master-h264',
  audio: 'exp.preset.audio',
};

export function ExportModal({ onClose }: { onClose: () => void }) {
  const t = useT();
  const projectId = useProject((s) => s.projectId);
  const doc = useProject((s) => s.doc);
  const pushToast = useUI((s) => s.pushToast);
  const jobs = useJobs((s) => s.jobs);
  const refreshJobs = useJobs((s) => s.refresh);

  const [presets, setPresets] = useState<Preset[]>([]);
  const [checked, setChecked] = useState<Record<string, boolean>>({ shorts: true });
  const [outPath, setOutPath] = useState('');
  const [title, setTitle] = useState('');
  const [cover, setCover] = useState(true);
  const [checks, setChecks] = useState<Record<string, Preflight>>({});
  const [checking, setChecking] = useState(false);
  const [queueing, setQueueing] = useState(false);
  useEsc(onClose);
  const dialog = useDialog<HTMLDivElement>(t('exp.title'));

  useEffect(() => {
    api<{ items: Preset[] }>('/api/v1/exports/presets')
      .then((d) => setPresets(d.items))
      .catch((e: Error) => pushToast({ message: e.message }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!projectId || presets.length === 0) return;
    setChecking(true);
    const id = setTimeout(() => {
      const seqId = doc?.sequences[0]?.id;
      Promise.all(
        presets
          .filter((p) => checked[p.id])
          .map((p) =>
            api<Preflight>('/api/v1/exports/preflight', {
              method: 'POST',
              body: JSON.stringify({ projectId, seqId, preset: p.id, outPath: outPath || undefined }),
            })
              // Старый сервер отдавал null вместо [] — .length ронял весь интерфейс.
              .then((c) => [p.id, { ...c, errors: c.errors ?? [], warnings: c.warnings ?? [] }] as const)
              .catch(
                (e: Error) =>
                  // Причина сбоя проверки — словами, а не «?».
                  [p.id, { ok: false, errors: [e.message], warnings: [], sizeBytes: 0, durSec: 0 } as Preflight] as const,
              ),
          ),
      )
        .then((pairs) => {
          const m: Record<string, Preflight> = {};
          for (const [pid, c] of pairs) m[pid] = c;
          setChecks(m);
          setChecking(false);
        })
        .catch(() => setChecking(false));
    }, 400);
    return () => clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, presets, checked, outPath]);

  if (!projectId) {
    return (
      <div className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24" onClick={onClose}>
        <p className="rounded border border-edge bg-panel p-4 text-sm">{t('exp.noProject')}</p>
      </div>
    );
  }

  const queue = () => {
    const seqId = doc?.sequences[0]?.id;
    const sel = presets.filter((p) => checked[p.id] && checks[p.id]?.ok);
    if (!sel.length || queueing) return;
    setQueueing(true); // двойной клик не ставит экспорт дважды
    Promise.all(
      sel.map((p) =>
        api('/api/v1/exports', {
          method: 'POST',
          body: JSON.stringify({
            projectId,
            seqId,
            preset: p.id,
            outPath: outPath || undefined,
            title: title || undefined,
            cover,
          }),
        }),
      ),
    )
      .then(() => {
        pushToast({ message: t('exp.queued') });
        void refreshJobs();
      })
      .catch((e: Error) => pushToast({ message: e.message }))
      .finally(() => setQueueing(false));
  };

  const download = (path: string) => {
    downloadExport(path).catch((e: Error) =>
      pushToast({ message: e.message === 'not_found' ? t('exp.fileGone') : e.message }),
    );
  };

  const exports = jobs.filter((j) => j.kind === 'export').slice(0, 8);
  const canQueue = presets.some((p) => checked[p.id] && checks[p.id]?.ok);

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/60 p-4" onClick={onClose}>
      <div {...dialog} className="w-[560px] rounded-lg border border-edge bg-panel p-4 outline-none" onClick={(e) => e.stopPropagation()}>
        <div className="mb-3 flex items-center">
          <h3 className="font-semibold">⤴ {t('exp.title')}</h3>
          <span className="flex-1" />
          <button onClick={onClose} aria-label={t('common.close')} className="text-gray-500 hover:text-gray-300">✕</button>
        </div>
        <p className="mb-1 text-xs text-gray-500">{t('exp.presets')}</p>
        <ul className="mb-2 max-h-44 space-y-1 overflow-y-auto">
          {presets.map((p) => (
            <li key={p.id}>
              <label className="flex cursor-pointer items-center gap-2 rounded border border-edge px-2 py-1.5 text-xs">
                <input
                  type="checkbox"
                  checked={!!checked[p.id]}
                  onChange={() => setChecked({ ...checked, [p.id]: !checked[p.id] })}
                />
                <span className="font-medium">{PRESET_NAME[p.id] ? t(PRESET_NAME[p.id]) : p.name}</span>
                <span className="font-mono text-[11px] text-gray-500">
                  {p.videoCodec}/{p.audioCodec} · {p.lufsOff ? t('exp.noLufs') : `${p.lufsTarget} LUFS`}
                </span>
                <span className="flex-1" />
                {checked[p.id] && checks[p.id] && (
                  <span className={checks[p.id].ok ? 'text-ok' : 'text-bad'}>
                    {checks[p.id].ok ? '✓' : '✕'} {humanSize(checks[p.id].sizeBytes, t)}
                  </span>
                )}
              </label>
              {checked[p.id] && checks[p.id] && (checks[p.id].errors.length > 0 || checks[p.id].warnings.length > 0) && (
                <div className="ml-6 mt-0.5 text-[11px]">
                  {checks[p.id].errors.map((e, i) => (
                    <p key={i} className="text-bad">✕ {e}</p>
                  ))}
                  {checks[p.id].warnings.map((e, i) => (
                    <p key={i} className="text-warn">⚠ {e}</p>
                  ))}
                </div>
              )}
            </li>
          ))}
        </ul>
        <div className="mb-2 grid grid-cols-2 gap-2">
          <label className="text-xs text-gray-500">
            {t('exp.outPath')}
            <input value={outPath} onChange={(e) => setOutPath(e.target.value)} placeholder="…" className="mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1 font-mono text-[11px] outline-none" />
          </label>
          <label className="text-xs text-gray-500">
            {t('exp.title2')}
            <input value={title} onChange={(e) => setTitle(e.target.value)} className="mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none" />
          </label>
        </div>
        <div className="mb-3 flex items-center gap-2">
          <label className="flex items-center gap-1 text-xs">
            <input type="checkbox" checked={cover} onChange={(e) => setCover(e.target.checked)} />
            {t('exp.cover')}
          </label>
          <span className="flex-1" />
          <button onClick={queue} disabled={!canQueue || checking || queueing} className="rounded border border-accent px-4 py-1.5 text-sm text-accent disabled:opacity-40">
            {checking ? t('exp.checking') : t('exp.queue')}
          </button>
        </div>
        {exports.length > 0 && (
          <div>
            <p className="mb-1 text-xs text-gray-500">{t('exp.active')}</p>
            <ul className="max-h-36 space-y-1 overflow-y-auto">
              {exports.map((j) => {
                let path = '';
                try {
                  path = (JSON.parse(j.result || '{}') as { path?: string }).path || '';
                } catch { /* noop */ }
                return (
                  <li key={j.id} className="flex items-center gap-2 rounded border border-edge px-2 py-1 text-xs">
                    <span className={j.state === 'done' ? 'text-ok' : j.state === 'failed' ? 'text-bad' : 'text-warn'}>●</span>
                    <span className="min-w-0 flex-1 truncate">{j.message || j.state} {j.state === 'running' ? `${Math.round(j.progress * 100)}%` : ''}</span>
                    {j.state === 'done' && path && (
                      <button onClick={() => download(path)} className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent">
                        {t('exp.download')}
                      </button>
                    )}
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    </div>
  );
}
