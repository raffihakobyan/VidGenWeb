// Распознавание в субтитры: сбор клипов со звуком, постановка задач,
// итог тостом (задача идёт в облаке секунды — без итога клик «молчит»).
import { api } from '../api/client';
import { clipsOf, toBase, type Clip } from '../api/types';
import type { JobEvent } from '../api/jobsSocket';
import { t } from '../i18n';
import { useJobs, type Job } from '../store/jobs';
import { useLibrary } from '../store/library';
import { useProject } from '../store/project';
import { useUI, type SttPrompt, type TranscribeTarget } from '../store/ui';
import { useView } from '../store/view';
import { readVoiceSetup } from './insert';

export interface SttSetup {
  /** hy | ru | en, пусто — авто. */
  lang: string;
  rec: string;
  model: string;
}

const STT_KEY = 'vidgen_stt';

/** Последний выбор распознавания; до первого выбора язык — как у озвучки. */
export function readSttSetup(): SttSetup {
  const def: SttSetup = { lang: readVoiceSetup().lang, rec: '', model: '' };
  try {
    const raw = localStorage.getItem(STT_KEY);
    if (raw) return { ...def, ...JSON.parse(raw) };
  } catch {
    /* битый кэш — умолчания */
  }
  return def;
}

export function saveSttSetup(v: SttSetup): void {
  try {
    localStorage.setItem(STT_KEY, JSON.stringify(v));
  } catch {
    /* приватный режим — молча */
  }
}

type Targets = Pick<SttPrompt, 'targets' | 'seqId'>;

/** Окно клипа; связанные видео+звук одного файла дают одно окно, не два. */
function addClip(byAsset: Map<string, TranscribeTarget>, c: Clip): void {
  if (!c.assetId) return;
  const w = {
    startTicks: toBase(c.range.start),
    durTicks: toBase(c.range.dur),
    sourceInTicks: toBase(c.sourceIn),
    speed: c.speed || '1/1',
  };
  let tg = byAsset.get(c.assetId);
  if (!tg) byAsset.set(c.assetId, (tg = { assetId: c.assetId, clips: [] }));
  const dup = tg.clips.some(
    (x) => x.startTicks === w.startTicks && x.durTicks === w.durTicks && x.sourceInTicks === w.sourceInTicks,
  );
  if (!dup) tg.clips.push(w);
}

/** Клипы со звуком: выбранные клипы, иначе все клипы выбранных дорожек. */
export function selectedAudioTargets(): Targets {
  const doc = useProject.getState().doc;
  if (!doc) return { targets: [] };
  const v = useView.getState();
  const byId = new Map(useLibrary.getState().items.map((a) => [a.id, a]));
  for (const seq of doc.sequences) {
    const byAsset = new Map<string, TranscribeTarget>();
    for (const tr of seq.tracks) {
      for (const c of clipsOf(tr)) {
        const picked = v.selection.length ? v.selection.includes(c.id) : v.trackSelection.includes(tr.id);
        if (!picked || !c.assetId) continue;
        const a = byId.get(c.assetId);
        if (c.kind === 'audio' || (c.kind === 'video' && (a ? a.hasAudio : true))) addClip(byAsset, c);
      }
    }
    if (byAsset.size) return { targets: [...byAsset.values()], seqId: seq.id };
  }
  return { targets: [] };
}

/** Файл библиотеки: его клипы на таймлайне, иначе — весь файл от нуля. */
export function assetTargets(assetId: string): Targets {
  const seq = useProject.getState().doc?.sequences[0];
  const byAsset = new Map<string, TranscribeTarget>([[assetId, { assetId, clips: [] }]]);
  for (const tr of seq?.tracks ?? []) {
    for (const c of clipsOf(tr)) {
      if (c.assetId === assetId && (c.kind === 'audio' || c.kind === 'video')) addClip(byAsset, c);
    }
  }
  return { targets: [...byAsset.values()], seqId: seq?.id };
}

let promptNonce = 0;

/** Открыть диалог языка и сервиса; сама постановка — queueTranscribe. */
export function openTranscribePrompt(p: Targets): void {
  if (!p.targets.length) return;
  promptNonce += 1;
  useUI.getState().setSttPrompt({ ...p, nonce: promptNonce });
}

// Свои задачи ждём до финала; финал мог прилететь раньше ответа POST.
const watched = new Set<string>();
const ended = new Map<string, JobEvent>();
let subscribed = false;

function isEnd(state: string): boolean {
  return state === 'done' || state === 'failed' || state === 'cancelled';
}

function watch(): void {
  if (subscribed) return;
  subscribed = true;
  useJobs.subscribe((s, prev) => {
    const ev = s.lastEvent;
    if (!ev || ev === prev.lastEvent || !ev.jobId || !isEnd(ev.state)) return;
    if (watched.delete(ev.jobId)) {
      void report(ev);
      return;
    }
    ended.set(ev.jobId, ev);
    if (ended.size > 50) ended.delete(ended.keys().next().value!);
  });
}

async function report(ev: JobEvent): Promise<void> {
  const push = useUI.getState().pushToast;
  if (ev.state === 'cancelled') {
    push({ message: t('stt.cancelled') });
    return;
  }
  if (ev.state === 'failed') {
    push({ message: t('stt.failed', { err: ev.message ?? '' }) });
    return;
  }
  try {
    const job = await api<Job>(`/api/v1/jobs/${ev.jobId}`);
    const r = JSON.parse(job.result || '{}') as { imported?: number; text?: string };
    if (!r.imported) {
      push({ message: t('stt.empty') });
      return;
    }
    const text = (r.text ?? '').trim();
    push({
      message: t('stt.done', { n: r.imported, text: text.length > 80 ? `${text.slice(0, 77)}…` : text }),
    });
  } catch {
    /* итог всё равно виден в панели задач */
  }
}

export async function queueTranscribe(p: Targets, setup: SttSetup): Promise<void> {
  const projectId = useProject.getState().projectId;
  if (!projectId || !p.targets.length) return;
  watch();
  try {
    for (const tg of p.targets) {
      const job = await api<Job>('/api/v1/jobs', {
        method: 'POST',
        body: JSON.stringify({
          kind: 'audio.transcribe',
          params: {
            assetId: tg.assetId,
            projectId,
            seqId: p.seqId,
            clips: tg.clips,
            language: setup.lang || undefined,
            recordId: setup.rec || undefined,
            model: setup.model || undefined,
          },
        }),
      });
      const early = ended.get(job.id);
      if (early) void report(early);
      else watched.add(job.id);
    }
    useUI.getState().pushToast({ message: t('cmd.track.transcribeQueued') });
  } catch (e) {
    useUI.getState().pushToast({ message: (e as Error).message });
  }
  void useJobs.getState().refresh();
}
