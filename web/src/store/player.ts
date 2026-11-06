// Плеер: скраб кадров + воспроизведение сегментов от курсора.
import { create } from 'zustand';
import { api, getToken } from '../api/client';
import { clipsOf, toBase, type Clip, type Document } from '../api/types';
import { t } from '../i18n';
import { useJobs, type Job } from './jobs';
import { useLibrary } from './library';
import { useProject } from './project';
import { useUI } from './ui';
import { useView } from './view';

export type PlayerMode = 'scrub' | 'rendering' | 'play';

/** Прямой play исходника без рендера (только строго простые случаи). */
export interface DirectPlay {
  assetId: string;
  kind: 'proxy' | 'original';
  offsetSec: number; // старт в исходнике
}

function ratNum(s: unknown): number {
  if (typeof s !== 'string') return NaN;
  const [a, b] = s.split('/');
  const d = Number(b);
  return d ? Number(a) / d : NaN;
}

/**
 * Можно ли играть напрямую (<video> исходника) вместо рендера.
 * Условия строгие — кадр должен совпасть с рендером: один видеоклип
 * на всё [cursor, end), всё остальное по нулям/умолчанию, дорожка не
 * приглушена. Мастеринг громкости (LUFS/лимитер) осознанно не проверяем:
 * расхождение только в громкости, бейдж «прямой» об этом говорит.
 */
function directTarget(doc: Document, cursor: number): DirectPlay | null {
  const seq = doc.sequences[0];
  if (!seq) return null;
  let end = 0;
  for (const tr of seq.tracks) {
    for (const c of clipsOf(tr)) {
      const e = toBase(c.range.start) + toBase(c.range.dur);
      if (e > end) end = e;
    }
  }
  if (end <= cursor) return null;
  let found: { clip: Clip; muted?: boolean; volume?: number } | null = null;
  for (const tr of seq.tracks) {
    for (const c of clipsOf(tr)) {
      const s = toBase(c.range.start);
      const e = s + toBase(c.range.dur);
      if (e <= cursor || s >= end) continue;
      if (tr.kind !== 'video' && tr.kind !== 'overlay') return null;
      if (found || c.kind !== 'video' || !c.assetId) return null;
      if (s > cursor || e < end) return null;
      found = { clip: c, muted: tr.muted, volume: tr.volume };
    }
  }
  if (!found) return null;
  const c = found.clip;
  if (!c.assetId) return null;
  if (c.effects?.length || c.transition || c.fadeInTicks || c.fadeOutTicks) return null;
  if (c.speed !== '1/1' || c.opacity !== 1 || c.gain !== 1) return null;
  if (c.envelope?.length || c.keyframes?.length) return null;
  const t = c.transform;
  if (!['', 'cover', 'auto'].includes(t.fit)) return null;
  if (t.anchor[0] !== 1 || t.anchor[1] !== 1) return null;
  if (ratNum(t.scale) !== 1 || ratNum(t.offset[0]) !== 0 || ratNum(t.offset[1]) !== 0) return null;
  if (t.rotate !== 0 || t.crop || t.kenBurns) return null;
  if ((found.volume || 1) !== 1 || found.muted) return null;
  const asset = useLibrary.getState().items.find((a) => a.id === c.assetId);
  if (!asset) return null;
  const srcOffsetTicks = toBase(c.sourceIn) + (cursor - toBase(c.range.start));
  return {
    assetId: c.assetId,
    kind: asset.proxyPath ? 'proxy' : 'original',
    offsetSec: srcOffsetTicks / 60000,
  };
}

interface PlayerState {
  mode: PlayerMode;
  jobId: string | null;
  segKey: string | null;
  direct: DirectPlay | null;
  segFrom: number;
  segTo: number;
  scale: number;
  safeZones: boolean;
  manipMode: 'move' | 'crop';
  play: () => Promise<void>;
  stop: () => void;
  setScale: (w: number) => void;
  setSafeZones: (on: boolean) => void;
  setManipMode: (m: 'move' | 'crop') => void;
  /** Вызывается при событиях задач — подхватить готовый сегмент. */
  onJobsChanged: () => void;
}

export const usePlayer = create<PlayerState>((set, get) => ({
  mode: 'scrub',
  jobId: null,
  segKey: null,
  direct: null,
  segFrom: 0,
  segTo: 0,
  scale: 540,
  safeZones: false,
  manipMode: 'move',
  setScale: (scale) => set({ scale }),
  setSafeZones: (safeZones) => set({ safeZones }),
  setManipMode: (manipMode) => set({ manipMode }),
  play: async () => {
    const { projectId, doc } = useProject.getState();
    if (!projectId || !doc?.sequences[0]) {
      useUI.getState().pushToast({ message: t('err.noProject') });
      return;
    }
    const cursor = toBase(useView.getState().cursor);
    // Конец секвенции.
    let end = 0;
    for (const tr of doc.sequences[0].tracks) {
      for (const c of clipsOf(tr)) {
        const e = toBase(c.range.start) + toBase(c.range.dur);
        if (e > end) end = e;
      }
    }
    if (end <= cursor) {
      useUI.getState().pushToast({ message: t('err.cursorEnd') });
      return;
    }
    // Быстрый путь: один простой клип — сразу play исходника.
    const direct = directTarget(doc, cursor);
    if (direct) {
      set({
        mode: 'play',
        jobId: null,
        segKey: `direct-${direct.assetId}-${cursor}`,
        direct,
        segFrom: cursor - Math.round(direct.offsetSec * 60000),
        segTo: end,
      });
      return;
    }
    try {
      const job = await api<{ id: string }>(`/api/v1/projects/${projectId}/preview/render`, {
        method: 'POST',
        body: JSON.stringify({
          seqId: doc.sequences[0].id,
          fromTicks: cursor,
          toTicks: Math.min(end, cursor + 10 * 60 * 60000),
          width: get().scale,
        }),
      });
      set({ mode: 'rendering', jobId: job.id, segKey: null, direct: null, segFrom: cursor, segTo: end });
      await useJobs.getState().refresh();
    } catch (e) {
      useUI.getState().pushToast({ message: (e as Error).message });
    }
  },
  stop: () => {
    // Рендер, который уже не нужен, отменяем: иначе он продолжал грузить
    // процессор до конца, хотя результат никто не ждёт.
    const { mode, jobId } = get();
    if (mode === 'rendering' && jobId) {
      void api(`/api/v1/jobs/${jobId}`, { method: 'DELETE' }).catch(() => {});
    }
    set({ mode: 'scrub', jobId: null, segKey: null, direct: null });
  },
  onJobsChanged: () => {
    const { mode, jobId } = get();
    if (mode !== 'rendering' || !jobId) return;
    const job = useJobs.getState().jobs.find((j) => j.id === jobId);
    if (!job) return;
    if (job.state === 'done') {
      // Быстрый путь: ключ уже в списке.
      const direct = parseSegKey(job.result);
      if (direct) {
        set({ mode: 'play', segKey: direct });
        return;
      }
      // WS несёт только state: result со списком отстаёт — догрузить задачу.
      // Охрана: за время запроса могли нажать стоп или запустить новый рендер.
      void api<Job>(`/api/v1/jobs/${jobId}`).then(
        (fresh) => {
          if (get().jobId !== jobId || get().mode !== 'rendering') return;
          const key = fresh.state === 'done' ? parseSegKey(fresh.result) : null;
          if (key) set({ mode: 'play', segKey: key });
          else if (fresh.state === 'done') set({ mode: 'scrub', jobId: null });
          // Иначе задача ещё идёт — ждём следующих событий.
        },
        () => {
          if (get().jobId === jobId && get().mode === 'rendering') {
            set({ mode: 'scrub', jobId: null });
          }
        },
      );
    } else if (job.state === 'failed' || job.state === 'cancelled' || job.state === 'interrupted') {
      // Провал — словами (молча вернуться в покадровый режим — значит
      // оставить человека гадать, почему не играет). «Прервана» — тоже финал.
      if (job.state !== 'cancelled') {
        useUI.getState().pushToast({ message: t('player.renderFailed', { err: job.message }) });
      }
      set({ mode: 'scrub', jobId: null });
    }
  },
}));

/** Ключ сегмента из result задачи (null — нет/битый). */
function parseSegKey(result?: string): string | null {
  try {
    const res = JSON.parse(result || '{}') as { key?: string };
    return res.key || null;
  } catch {
    return null;
  }
}

/** URL видеосегмента для <video>. */
export function segUrl(projectId: string, key: string): string {
  return `/api/v1/projects/${projectId}/preview/file?key=${key}&token=${encodeURIComponent(getToken())}`;
}
