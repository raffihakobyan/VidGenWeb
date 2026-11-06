// Типы документа (зеркало internal/projects + internal/timeline).
// Время — рациональное {ticks, timescale}, float запрещён.

export interface RationalTime {
  ticks: number;
  timescale: number;
}

export interface TimeRange {
  start: RationalTime;
  dur: RationalTime;
}

export type TrackKind = 'video' | 'audio' | 'subtitle' | 'overlay';
export type ClipKind = 'video' | 'image' | 'audio' | 'text' | 'subtitle';

export interface Keyframe {
  path: string;
  at: RationalTime;
  value: number;
  interp: string;
}

export interface EnvelopePoint {
  at: RationalTime;
  value: number;
}

export interface EffectInstance {
  effect: string;
  params?: Record<string, number>;
}

export interface Transform {
  fit: string;
  anchor: [number, number];
  offset: [string, string];
  scale: string;
  rotate: number;
  backdrop: string;
  bgColor?: string;
  crop?: [string, string, string, string];
  kenBurns?: {
    fromScale: string;
    toScale: string;
    fromX: string;
    fromY: string;
    toX: string;
    toY: string;
  };
}

export interface Clip {
  id: string;
  kind: ClipKind;
  name: string;
  range: TimeRange;
  sourceIn: RationalTime;
  speed: string;
  assetId?: string;
  text?: string;
  transform: Transform;
  opacity: number;
  gain: number;
  envelope?: EnvelopePoint[];
  effects?: EffectInstance[];
  keyframes?: Keyframe[];
  linkGroup?: string;
  fadeInTicks?: number;
  fadeOutTicks?: number;
  transition?: { type: string; durTicks: number };
  approx?: boolean;
  conf?: number;
  /** Слова реплики с таймингами и личными правками (нет — время делится по длине слов). */
  words?: CueWord[];
  /** Тайминги слов расчётные: время делится по текущей длине реплики. */
  wordsAuto?: boolean;
}

/** Слово реплики: время от её начала (базовые тики) и личные правки. */
export interface CueWord {
  text: string;
  start: number;
  dur: number;
  scale?: number;
  dx?: number;
  dy?: number;
  color?: string;
}

/** Слова реплики с таймингами — зеркало projects.CueWordsOf на бэкенде. */
export function cueWordsOf(c: Clip): CueWord[] {
  const tokens = (c.text ?? '').split(/\s+/).filter(Boolean);
  const stored = !!c.words && c.words.length === tokens.length && tokens.length > 0;
  if (stored && !c.wordsAuto) {
    return c.words!.map((w, i) => ({ ...w, text: tokens[i] }));
  }
  const dur = toBase(c.range.dur);
  const total = tokens.reduce((n, tk) => n + [...tk].length + 1, 0) || 1;
  let acc = 0;
  return tokens.map((tk, i) => {
    const n = [...tk].length + 1;
    const start = Math.floor((dur * acc) / total);
    const end = Math.floor((dur * (acc + n)) / total);
    acc += n;
    // Тайминги расчётные — личные правки слова остаются.
    const own = stored ? c.words![i] : undefined;
    return { ...own, text: tk, start, dur: end - start };
  });
}

export interface Track {
  id: string;
  kind: TrackKind;
  name: string;
  muted?: boolean;
  locked?: boolean;
  volume?: number;
  role?: string;
  // null прилетает из документов, записанных до серверного фикса [].
  // Читать только через clipsOf(), прямой обход роняет UI.
  clips: Clip[] | null;
}

/** Клипы дорожки с защитой от null (иначе for...of роняет весь React). */
export function clipsOf(tr: Track): Clip[] {
  return tr.clips ?? [];
}

export interface SeqAudio {
  masterGain?: number;
  limiterCeilDb?: number;
  lufsTarget?: number;
  lufsOff?: boolean;
  ducking?: { depthDb?: number; attackSec?: number; releaseSec?: number };
}

export interface SubStyle {
  fontName?: string;
  fontPath?: string;
  sizePx?: number;
  color?: string;
  outline?: number;
  outlineColor?: string;
  marginV?: number;
  maxCPS?: number;
  /** ЗАГЛАВНЫМИ. */
  uppercase?: boolean;
  bold?: boolean;
  /** Центр блока, доли кадра; нет posY — блок стоит от низа по marginV. */
  posX?: number;
  posY?: number;
  /** Слов на экране разом; 0 — вся реплика. */
  wordsPerScreen?: number;
  box?: SubBox;
  active?: SubActive;
  preset?: string;
}

/** Плашка под блоком (размеры — px при высоте кадра 1080). */
export interface SubBox {
  color?: string;
  opacity: number;
  radius: number;
  padX: number;
  padY: number;
}

/** Оформление звучащего слова. */
export interface SubActive {
  mode?: '' | 'color' | 'box';
  color?: string;
  boxColor?: string;
  boxOpacity?: number;
  boxRadius?: number;
  effect?: '' | 'zoom' | 'pop' | 'lift';
  scale?: number;
}

export interface Sequence {
  id: string;
  name: string;
  tracks: Track[];
  audio?: SeqAudio;
  subtitle?: SubStyle;
}

export interface ProjectInfo {
  id: string;
  name: string;
  width: number;
  height: number;
  fps: number;
  seed: number;
  stylePack?: string;
  dict?: { match: string; replace: string; lang?: string }[];
  /** Фон кадра, hex RRGGBB; пусто = чёрный. */
  background?: string;
}

export interface Document {
  version: number;
  project: ProjectInfo;
  sequences: Sequence[];
}

export interface Asset {
  id: string;
  path: string;
  sha256: string;
  kind: string;
  name: string;
  sizeBytes: number;
  width: number;
  height: number;
  fpsNum: number;
  fpsDen: number;
  durTicks: number;
  durTimescale: number;
  sampleRate: number;
  channels: number;
  hasVideo: boolean;
  hasAudio: boolean;
  proxyPath?: string;
  thumbPath?: string;
  wavePath?: string;
  missing: boolean;
  source?: string;
  author?: string;
  license?: string;
  sourceDate?: string;
  tags?: string[];
  createdAt: string;
}

/** В базовые тики (60000). */
export function toBase(t: RationalTime): number {
  const ts = t.timescale || 60000;
  return Math.round((t.ticks * 60000) / ts);
}

/** Формат мм:сс.д для линейки. */
export function fmtTime(baseTicks: number): string {
  const totalMs = Math.round((baseTicks * 1000) / 60000);
  const m = Math.floor(totalMs / 60000);
  const s = Math.floor((totalMs % 60000) / 1000);
  const d = Math.floor((totalMs % 1000) / 100);
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}.${d}`;
}
