// Вставка в точку таймлайна: из библиотеки, текст, субтитр, озвучка.
// Точка приходит из контекстного меню; из палитры — курсор + автовыбор дорожки.
// Совместимость клип/дорожка — зеркало trackAccepts (internal/projects/ops.go).
import { api } from '../api/client';
import { toBase, type ClipKind, type Sequence, type Track, type TrackKind } from '../api/types';
import { t } from '../i18n';
import { useJobs } from '../store/jobs';
import { useLibrary } from '../store/library';
import { findClipInDoc, useProject } from '../store/project';
import { useUI, type InsertPoint } from '../store/ui';
import { useView } from '../store/view';

export function accepts(trackKind: TrackKind, clipKind: ClipKind): boolean {
  if (clipKind === 'video' || clipKind === 'image') {
    return trackKind === 'video' || trackKind === 'overlay';
  }
  if (clipKind === 'audio') return trackKind === 'audio';
  if (clipKind === 'text') return trackKind === 'subtitle' || trackKind === 'overlay';
  if (clipKind === 'subtitle') return trackKind === 'subtitle';
  return false;
}

/** Дорожка под вставку: предпочтенная → первая незапертая → первая подходящая. */
export function resolveTrack(seq: Sequence, clipKind: ClipKind, preferredId?: string): Track | null {
  const cands = seq.tracks.filter((tr) => accepts(tr.kind, clipKind));
  if (preferredId) {
    const p = cands.find((tr) => tr.id === preferredId && !tr.locked);
    if (p) return p;
  }
  return cands.find((tr) => !tr.locked) ?? cands[0] ?? null;
}

/** Точка вставки по умолчанию: курсор на первой дорожке. */
export function cursorPoint(seqId: string): InsertPoint {
  return { seqId, trackId: '', ticks: toBase(useView.getState().cursor) };
}

function toastErr(e: unknown): void {
  useUI.getState().pushToast({ message: (e as Error).message });
}

/** Выбранный в библиотеке файл — в точку (позиция клика или курсор). */
export async function insertAssetAt(point: InsertPoint | null): Promise<void> {
  const doc = useProject.getState().doc;
  const asset = useLibrary.getState().items.find((a) => a.id === useLibrary.getState().selectedId);
  if (!doc || !asset) return;
  const seq = doc.sequences.find((s) => s.id === point?.seqId) ?? doc.sequences[0];
  if (!seq) return;
  const clipKind: ClipKind = asset.kind === 'audio' ? 'audio' : asset.kind === 'image' ? 'image' : 'video';
  const track = resolveTrack(seq, clipKind, point?.trackId);
  if (!track) {
    useUI.getState().pushToast({ message: t('voice.noTrack') });
    return;
  }
  await useProject.getState().sendCommand('clip.add', {
    sequenceId: seq.id,
    trackId: track.id,
    assetId: asset.id,
    name: asset.name,
    atTicks: point?.ticks ?? toBase(useView.getState().cursor),
    mode: 'insert',
  });
}

/** Текст/субтитр с готовым текстом — в точку. */
export async function insertTextAt(
  point: InsertPoint,
  kind: 'text' | 'subtitle',
  text: string,
): Promise<void> {
  const doc = useProject.getState().doc;
  if (!doc) return;
  const seq = doc.sequences.find((s) => s.id === point.seqId) ?? doc.sequences[0];
  if (!seq) return;
  const track = resolveTrack(seq, kind, point.trackId);
  if (!track) {
    useUI.getState().pushToast({ message: t('voice.noTrack') });
    return;
  }
  await useProject.getState().sendCommand('clip.add', {
    sequenceId: seq.id,
    trackId: track.id,
    kind,
    name: text.slice(0, 30) || t('subs.newCue'),
    text,
    atTicks: point.ticks,
    durTicks: kind === 'text' ? 180000 : 120000,
    mode: 'insert',
  });
}

export interface VoiceSetup {
  rec: string;
  model: string;
  name: string;
  lang: string;
  track: string;
  rate: string;
  format: string;
  stability: string;
  similarity: string;
}

const VOICE_KEY = 'vidgen_voice';

const VOICE_DEFAULTS: VoiceSetup = {
  rec: '',
  model: '',
  name: '',
  lang: 'hy',
  track: '',
  rate: '',
  format: '',
  stability: '',
  similarity: '',
};

/** Последний выбор голоса (общий для Субтитров и модалки таймлайна). */
export function readVoiceSetup(): VoiceSetup {
  try {
    const raw = localStorage.getItem(VOICE_KEY);
    if (raw) return { ...VOICE_DEFAULTS, ...JSON.parse(raw) };
  } catch {
    /* битый кэш — умолчания */
  }
  return { ...VOICE_DEFAULTS };
}

export function saveVoiceSetup(v: VoiceSetup): void {
  try {
    localStorage.setItem(VOICE_KEY, JSON.stringify(v));
  } catch {
    /* приватный режим — молча */
  }
}

function audioTrack(seq: Sequence, preferredId?: string): Track | null {
  return resolveTrack(seq, 'audio', preferredId);
}

/** Разовые extras модалки (elevenLabs): stability/similarity поверх записи. */
function voiceExtra(v: VoiceSetup): { extra?: Record<string, string> } {
  const extra: Record<string, string> = {};
  if (v.stability !== '') extra.stability = v.stability;
  if (v.similarity !== '') extra.similarity_boost = v.similarity;
  return Object.keys(extra).length ? { extra } : {};
}

/**
 * Озвучка произвольного текста со вставкой в точку (mode=text + insert).
 * turns — диалог: каждая реплика своим голосом, склейка в один клип.
 */
export async function voiceoverTextAt(
  point: InsertPoint,
  text: string,
  turns?: { text: string; voice: string }[],
): Promise<void> {
  const { projectId, doc } = useProject.getState();
  if (!projectId || !doc) return;
  const seq = doc.sequences.find((s) => s.id === point.seqId) ?? doc.sequences[0];
  if (!seq) return;
  const track = audioTrack(seq, point.trackId || undefined);
  if (!track) {
    useUI.getState().pushToast({ message: t('voice.noTrack') });
    return;
  }
  const v = readVoiceSetup();
  try {
    await api('/api/v1/jobs', {
      method: 'POST',
      body: JSON.stringify({
        kind: 'speech.voiceover',
        params: {
          mode: 'text',
          ...(turns?.length ? { turns } : { text }),
          projectId,
          voice: v.name || undefined,
          model: v.model || undefined,
          recordId: v.rec || undefined,
          lang: v.lang || 'hy',
          rate: v.rate ? Number(v.rate) : undefined,
          format: v.format || undefined,
          ...voiceExtra(v),
          insert: { projectId, seqId: seq.id, trackId: track.id, atTicks: point.ticks },
        },
      }),
    });
    useUI.getState().pushToast({ message: t('voice.queued') });
    void useJobs.getState().refresh();
  } catch (e) {
    toastErr(e);
  }
}

/** Озвучка выбранной реплики (mode=cues, вставка по таймингу реплики). */
export async function voiceoverSelectedCue(): Promise<void> {
  const { projectId, doc } = useProject.getState();
  const sel = useView.getState().selection;
  if (!projectId || !doc || sel.length !== 1) return;
  const found = findClipInDoc(doc, sel[0]);
  if (!found || !found.clip.text?.trim()) return;
  const seq = doc.sequences.find((s) => s.id === found.seqId);
  if (!seq) return;
  const v = readVoiceSetup();
  const track = audioTrack(seq, v.track || undefined);
  if (!track) {
    useUI.getState().pushToast({ message: t('voice.noTrack') });
    return;
  }
  try {
    await api('/api/v1/jobs', {
      method: 'POST',
      body: JSON.stringify({
        kind: 'speech.voiceover',
        params: {
          mode: 'cues',
          projectId,
          seqId: seq.id,
          cueIds: [found.clip.id],
          trackId: track.id,
          voice: v.name || undefined,
          model: v.model || undefined,
          recordId: v.rec || undefined,
          lang: v.lang || 'hy',
          rate: v.rate ? Number(v.rate) : undefined,
          format: v.format || undefined,
          ...voiceExtra(v),
        },
      }),
    });
    useUI.getState().pushToast({ message: t('voice.queued') });
    void useJobs.getState().refresh();
  } catch (e) {
    toastErr(e);
  }
}
