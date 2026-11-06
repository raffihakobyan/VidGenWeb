// Таймлайн: Canvas, курсор, выделение, drag-move/trim, магнит (§4.1).
// Состояние проекта — на бэкенде; сюда прилетает документ целиком,
// правки — командами (одна = одна undo-единица).
import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../api/client';
import { clipsOf, fmtTime, toBase, type Sequence, type Track } from '../api/types';
import { setMenuPoint } from '../commands/builtin';
import { getCommand, runCommand } from '../commands/registry';
import { useT } from '../i18n';
import { useLibrary } from '../store/library';
import { useProject } from '../store/project';
import { trackKindName } from './kindNames';
import { ContextMenu, type CtxItem } from './ContextMenu';
import { HelpDot } from './HelpModal';
import { useView } from '../store/view';

const MENU_IDS = [
  'timeline.split',
  'timeline.splitAll',
  'timeline.delete',
  'timeline.addAssetAt',
  'timeline.addTextAt',
  'timeline.addSubAt',
  'gen.image.open',
  'track.transcribe',
  'gen.voiceover.cue',
  'gen.voiceover.text',
  'pipe.open',
];
const MENU_SEP_BEFORE = new Set(['timeline.addAssetAt', 'gen.image.open']);

function TrackControls({ seqId, track }: { seqId: string; track: Track }) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  // ?? а не ||: громкость 0 — это тишина, а не «не задано».
  const [vol, setVol] = useState(Math.round((track.volume ?? 1) * 100));
  useEffect(() => {
    setVol(Math.round((track.volume ?? 1) * 100));
  }, [track.volume, track.id]);
  const commitVol = () => {
    void sendCommand('track.setVolume', {
      sequenceId: seqId,
      trackId: track.id,
      volume: vol / 100,
    });
  };
  const isAudio = track.kind === 'audio';
  return (
    <div className="flex items-center gap-1 px-2 pb-1" onClick={(e) => e.stopPropagation()}>
      <button
        title={t('track.mute')}
        aria-label={t('track.mute')}
        onClick={() => void sendCommand('track.setMuted', { sequenceId: seqId, trackId: track.id, muted: !track.muted })}
        className={`rounded border px-1 text-[10px] ${track.muted ? 'border-warn text-warn' : 'border-edge text-gray-500'}`}
      >
        M
      </button>
      <button
        title={t('track.lock')}
        aria-label={t('track.lock')}
        onClick={() => void sendCommand('track.setLocked', { sequenceId: seqId, trackId: track.id, locked: !track.locked })}
        className={`rounded border px-1 text-[10px] ${track.locked ? 'border-warn text-warn' : 'border-edge text-gray-500'}`}
      >
        🔒
      </button>
      {isAudio && (
        <>
          <input
            type="range"
            min={0}
            max={200}
            value={vol}
            onChange={(e) => setVol(Number(e.target.value))}
            onMouseUp={commitVol}
            onTouchEnd={commitVol}
            onKeyUp={commitVol}
            title={`${t('track.vol')} ${vol}%`}
            className="h-1 min-w-0 flex-1"
          />
          <select
            value={track.role || ''}
            onChange={(e) =>
              void sendCommand('track.setRole', { sequenceId: seqId, trackId: track.id, role: e.target.value })
            }
            title={t('track.role')}
            className="max-w-16 rounded border border-edge bg-panel2 text-[10px]"
          >
            <option value="">{t('track.roleMix')}</option>
            <option value="voice">{t('track.roleVoice')}</option>
            <option value="music">{t('track.roleMusic')}</option>
            <option value="sfx">{t('track.roleSfx')}</option>
          </select>
          {track.role === 'music' && (
            <button
              title={t('track.ducking')}
              onClick={() => void sendCommand('track.ducking', { sequenceId: seqId, musicTrackId: track.id })}
              className="rounded border border-edge px-1 text-[10px] hover:border-accent"
            >
              🦆
            </button>
          )}
        </>
      )}
    </div>
  );
}

const RULER_H = 26;
const TRACK_H = 64;
const BASE_PX_PER_SEC = 80;
const SNAP_PX = 8; // база прилипания (§4.1)
// Нижняя граница зума: 0.8 px/с — минутный ролик влезает в узкую панель,
// двадцатиминутный — в обычную (при 0.25 «Вписать» показывало первые ~38 с).
const MIN_ZOOM = 0.01;

const COLORS: Record<string, [string, string]> = {
  video: ['#2f5aa8', '#6ea8fe'],
  audio: ['#2e7d4f', '#4ade80'],
  image: ['#6d4aa8', '#b79cff'],
  text: ['#8a6d2f', '#fbbf24'],
  subtitle: ['#8a6d2f', '#fbbf24'],
};

interface WaveData {
  levels: [number, number][][];
  /** Длительность исходника, базовые тики (нет у старых wave.json). */
  durTicks?: number;
}

/** Рациональное "a/b" → число (битое → NaN). */
function ratNum(s: unknown): number {
  if (typeof s !== 'string') return NaN;
  const [a, b] = s.split('/');
  const d = Number(b);
  return d ? Number(a) / d : NaN;
}

interface Drag {
  mode: 'scrub' | 'move' | 'trim';
  clipId: string;
  trackId: string;
  edge?: 'head' | 'tail';
  startX: number;
  origStart: number;
  origDur: number;
  ghostDelta: number;
  active: boolean;
}

export function Timeline() {
  const t = useT();
  const doc = useProject((s) => s.doc);
  const sendCommand = useProject((s) => s.sendCommand);
  const cursor = useView((s) => s.cursor);
  const setCursor = useView((s) => s.setCursor);
  const selection = useView((s) => s.selection);
  const setSelection = useView((s) => s.setSelection);
  const zoom = useView((s) => s.zoom);
  const setZoom = useView((s) => s.setZoom);
  const libItems = useLibrary((s) => s.items);

  const [scrollX, setScrollX] = useState(0);
  // Вертикальная прокрутка дорожек — нативная (общий контейнер заголовков и
  // канвы); scrollY нужен, чтобы линейка времени оставалась закреплённой сверху.
  const [scrollY, setScrollY] = useState(0);
  const [magnet, setMagnet] = useState(() => localStorage.getItem('vidgen_magnet') !== 'off');
  const [seqIdx, setSeqIdx] = useState(0);
  // paintTick — принудительная перерисовка канвы: гост перетаскивания,
  // подгруженные волны/миниатюры. Обязан быть в зависимостях draw-эффекта.
  const [paintTick, setPaintTick] = useState(0);
  const [menu, setMenu] = useState<{ x: number; y: number; kind: 'clip' | 'track' } | null>(null);
  const trackSel = useView((s) => s.trackSelection);
  const setTrackSel = useView((s) => s.setTrackSelection);
  const closeMenu = useCallback(() => {
    setMenu(null);
    setMenuPoint(null);
  }, []);

  const wrapRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const dragRef = useRef<Drag | null>(null);
  const wavesRef = useRef(new Map<string, WaveData | null>());
  const thumbsRef = useRef(new Map<string, HTMLImageElement | null>());

  const seq: Sequence | undefined = doc?.sequences[Math.min(seqIdx, (doc?.sequences.length ?? 1) - 1)];
  const pps = BASE_PX_PER_SEC * zoom;
  const cursorTick = toBase(cursor);

  const toggleMagnet = () => {
    const next = !magnet;
    setMagnet(next);
    localStorage.setItem('vidgen_magnet', next ? 'on' : 'off');
  };

  const xOf = useCallback(
    (tick: number) => (tick / 60000) * pps - scrollX,
    [pps, scrollX],
  );
  const tickOf = useCallback(
    (x: number) => Math.max(0, Math.round(((x + scrollX) / pps) * 60000)),
    [pps, scrollX],
  );

  // Кандидаты прилипания: 0, курсор, все края клипов секвенции.
  const snapTargets = useCallback((): number[] => {
    const out = new Set<number>([0, cursorTick]);
    if (seq) {
      for (const tr of seq.tracks) {
        for (const c of clipsOf(tr)) {
          const s = toBase(c.range.start);
          out.add(s);
          out.add(s + toBase(c.range.dur));
        }
      }
    }
    return [...out];
  }, [seq, cursorTick]);

  const snap = useCallback(
    (tick: number, ev: { metaKey: boolean }): number => {
      if (!magnet || ev.metaKey) return tick;
      const threshold = (SNAP_PX / pps) * 60000;
      let best = tick;
      let bestDist = threshold;
      for (const cand of snapTargets()) {
        const d = Math.abs(cand - tick);
        if (d < bestDist) {
          bestDist = d;
          best = cand;
        }
      }
      return best;
    },
    [magnet, pps, snapTargets],
  );

  // Подгрузка волн и миниатюр.
  useEffect(() => {
    if (!seq) return;
    for (const tr of seq.tracks) {
      for (const c of clipsOf(tr)) {
        if (!c.assetId) continue;
        if (c.kind === 'audio' && !wavesRef.current.has(c.assetId)) {
          wavesRef.current.set(c.assetId, null);
          const id = c.assetId;
          api<WaveData>(`/api/v1/library/${id}/file?kind=wave`)
            .then((w) => wavesRef.current.set(id, w))
            .catch(() => wavesRef.current.set(id, null))
            .finally(() => setPaintTick((v) => v + 1));
        }
        if ((c.kind === 'video' || c.kind === 'image') && !thumbsRef.current.has(c.assetId)) {
          thumbsRef.current.set(c.assetId, null);
          const id = c.assetId;
          const img = new Image();
          img.onload = () => {
            thumbsRef.current.set(id, img);
            setPaintTick((v) => v + 1);
          };
          img.onerror = () => thumbsRef.current.set(id, null);
          const tok = (window.VIDGEN_TOKEN ?? '').startsWith('__')
            ? (localStorage.getItem('vidgen_token') ?? '')
            : (window.VIDGEN_TOKEN ?? '');
          img.src = `/api/v1/library/${id}/file?kind=thumb&token=${encodeURIComponent(tok)}`;
        }
      }
    }
  }, [seq]);

  // Канва берёт ширину у обёртки в момент отрисовки: без наблюдателя после
  // ресайза окна или сдвига разделителей она остаётся старой (вплоть до 0).
  const hasDoc = !!doc;
  useEffect(() => {
    const wrap = wrapRef.current;
    if (!wrap) return;
    const repaint = () => setPaintTick((v) => v + 1);
    let ro: ResizeObserver | null = null;
    try {
      if (typeof ResizeObserver !== 'undefined') {
        ro = new ResizeObserver(repaint);
        ro.observe(wrap);
      }
    } catch {
      ro = null;
    }
    window.addEventListener('resize', repaint);
    return () => {
      ro?.disconnect();
      window.removeEventListener('resize', repaint);
    };
  }, [hasDoc]);

  // Отрисовка.
  useEffect(() => {
    const canvas = canvasRef.current;
    const wrap = wrapRef.current;
    if (!canvas || !wrap) return;
    const dpr = window.devicePixelRatio || 1;
    const w = wrap.clientWidth;
    const h = RULER_H + (seq?.tracks.length ?? 1) * TRACK_H;
    canvas.width = w * dpr;
    canvas.height = h * dpr;
    canvas.style.width = `${w}px`;
    canvas.style.height = `${h}px`;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.scale(dpr, dpr);

    ctx.fillStyle = '#101216';
    ctx.fillRect(0, 0, w, h);

    const drag = dragRef.current;
    seq?.tracks.forEach((tr, ti) => {
      const y = RULER_H + ti * TRACK_H;
      ctx.fillStyle = ti % 2 ? '#121419' : '#101216';
      ctx.fillRect(0, y, w, TRACK_H);
      ctx.strokeStyle = '#23262e';
      ctx.beginPath();
      ctx.moveTo(0, y + TRACK_H - 0.5);
      ctx.lineTo(w, y + TRACK_H - 0.5);
      ctx.stroke();
      for (const c of clipsOf(tr)) {
        let s = toBase(c.range.start);
        let d = toBase(c.range.dur);
        let ghost = false;
        if (drag?.active && drag.clipId === c.id) {
          ghost = true;
          if (drag.mode === 'move') s += drag.ghostDelta;
          if (drag.mode === 'trim' && drag.edge === 'head') {
            s += drag.ghostDelta;
            d -= drag.ghostDelta;
          }
          if (drag.mode === 'trim' && drag.edge === 'tail') d += drag.ghostDelta;
        }
        const x = xOf(s);
        const cw = Math.max(2, (d / 60000) * pps);
        if (x + cw < 0 || x > w) continue;
        const [bg, fg] = COLORS[c.kind] ?? COLORS.video;
        const selected = selection.includes(c.id);
        ctx.globalAlpha = ghost ? 0.75 : 1;
        ctx.fillStyle = bg;
        ctx.fillRect(x, y + 4, cw, TRACK_H - 8);
        // Миниатюра.
        if (c.assetId && (c.kind === 'video' || c.kind === 'image')) {
          const img = thumbsRef.current.get(c.assetId);
          if (img) {
            ctx.save();
            ctx.globalAlpha = ghost ? 0.4 : 0.55;
            ctx.beginPath();
            ctx.rect(x, y + 4, cw, TRACK_H - 8);
            ctx.clip();
            const scale = Math.max(cw / img.width, (TRACK_H - 8) / img.height);
            ctx.drawImage(img, x, y + 4, img.width * scale, img.height * scale);
            ctx.restore();
            ctx.globalAlpha = ghost ? 0.75 : 1;
          }
        }
        // Волна: корзины маппятся на окно исходника [sourceIn .. +dur/speed],
        // а не тянутся на всю ширину (иначе трим «сжимает» волну).
        if (c.assetId && c.kind === 'audio') {
          const wave = wavesRef.current.get(c.assetId);
          if (wave && wave.levels.length > 0) {
            const speed = ratNum(c.speed) || 1;
            let src0 = toBase(c.sourceIn);
            if (drag?.active && drag.clipId === c.id && drag.mode === 'trim' && drag.edge === 'head') {
              src0 += drag.ghostDelta / speed; // гост трима головы сдвигает окно
            }
            const srcSpan = d / speed;
            const lib = libItems.find((a) => a.id === c.assetId);
            const assetDur =
              wave.durTicks ||
              (lib?.durTicks ? (lib.durTicks * 60000) / (lib.durTimescale || 60000) : 0);
            const frac = assetDur > 0 ? Math.min(1, srcSpan / assetDur) : 1;
            const lvl =
              wave.levels.find((l) => cw / Math.max(1, l.length * frac) >= 2) ??
              wave.levels[wave.levels.length - 1];
            ctx.fillStyle = 'rgba(220,255,230,0.75)';
            const midY = y + TRACK_H / 2;
            const amp = (TRACK_H - 16) / 2;
            const step = cw > 4000 ? Math.ceil(cw / 4000) : 1;
            for (let px = 0; px < cw; px += step) {
              const f = px / cw;
              const bi =
                assetDur > 0
                  ? Math.floor(((src0 + f * srcSpan) / assetDur) * lvl.length)
                  : Math.floor(f * lvl.length); // длительность неизвестна: старый фолбэк
              if (bi < 0 || bi >= lvl.length) continue;
              const [lo, hi] = lvl[bi];
              ctx.fillRect(
                x + px,
                midY - (hi / 1000) * amp,
                step,
                Math.max(1, ((hi - lo) / 1000) * amp),
              );
            }
          }
        }
        ctx.strokeStyle = selected ? '#fff' : fg;
        ctx.lineWidth = selected ? 2 : 1;
        ctx.strokeRect(x + 0.5, y + 4.5, cw - 1, TRACK_H - 9);
        if (cw > 24) {
          ctx.fillStyle = '#fff';
          ctx.font = '11px system-ui';
          ctx.fillText(c.name.slice(0, Math.floor(cw / 7)), x + 5, y + 8, cw - 10);
        }
        // Ручки трима на выделенном.
        if (selected && cw > 20) {
          ctx.fillStyle = fg;
          ctx.fillRect(x, y + 4, 4, TRACK_H - 8);
          ctx.fillRect(x + cw - 4, y + 4, 4, TRACK_H - 8);
        }
        ctx.globalAlpha = 1;
      }
    });

    // Линейка — поверх дорожек и закреплена: при вертикальной прокрутке
    // рисуется на уровне scrollY.
    ctx.fillStyle = '#16181d';
    ctx.fillRect(0, scrollY, w, RULER_H);
    const steps = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 1800];
    const stepSec = steps.find((s) => s * pps >= 70) ?? 1800;
    ctx.font = '10px system-ui';
    ctx.textBaseline = 'top';
    const t0 = Math.floor(scrollX / pps / stepSec) * stepSec;
    for (let sec = t0; ; sec += stepSec) {
      const x = (sec * pps - scrollX) | 0;
      if (x > w) break;
      if (x < -100) continue;
      ctx.fillStyle = '#3a3f4a';
      ctx.fillRect(x, scrollY + RULER_H - 8, 1, 8);
      ctx.fillStyle = '#8b909c';
      ctx.fillText(fmtTime(sec * 60000), x + 3, scrollY + 4);
    }

    // Курсор.
    const cx = xOf(cursorTick);
    if (cx >= 0 && cx <= w) {
      ctx.fillStyle = '#ff5d5d';
      ctx.fillRect(cx - 0.5, 0, 1.5, h);
      ctx.beginPath();
      ctx.moveTo(cx - 5, scrollY);
      ctx.lineTo(cx + 5, scrollY);
      ctx.lineTo(cx, scrollY + 8);
      ctx.fill();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [seq, cursorTick, selection, zoom, scrollX, scrollY, pps, magnet, paintTick, libItems]);

  const posOf = (e: React.MouseEvent): { x: number; y: number } => {
    const rect = canvasRef.current!.getBoundingClientRect();
    return { x: e.clientX - rect.left, y: e.clientY - rect.top };
  };

  const hit = (x: number, y: number) => {
    if (!seq || y < scrollY + RULER_H) return { type: 'ruler' as const };
    const ti = Math.floor((y - RULER_H) / TRACK_H);
    const tr = seq.tracks[ti];
    if (!tr) return { type: 'empty' as const };
    const tick = tickOf(x);
    for (const c of clipsOf(tr)) {
      const s = toBase(c.range.start);
      const e = s + toBase(c.range.dur);
      if (tick >= s && tick < e) {
        const edgePx = 6;
        const cx = xOf(s);
        if (x - cx < edgePx) return { type: 'clip' as const, clip: c, track: tr, edge: 'head' as const };
        if (cx + ((e - s) / 60000) * pps - x < edgePx)
          return { type: 'clip' as const, clip: c, track: tr, edge: 'tail' as const };
        return { type: 'clip' as const, clip: c, track: tr, edge: undefined };
      }
    }
    return { type: 'empty' as const };
  };

  const onCanvasContextMenu = (e: React.MouseEvent) => {
    e.preventDefault();
    if (!seq) return;
    const { x, y } = posOf(e);
    const h = hit(x, y);
    let trackId = '';
    if (h.type === 'clip') {
      setSelection([h.clip.id]);
      trackId = h.track.id;
    } else if (h.type !== 'ruler') {
      trackId = seq.tracks[Math.floor((y - RULER_H) / TRACK_H)]?.id ?? '';
      setSelection([]);
    }
    if (trackId) setTrackSel([trackId]);
    setMenuPoint({ seqId: seq.id, trackId, ticks: tickOf(x) });
    setMenu({ x: e.clientX, y: e.clientY, kind: 'clip' });
  };

  const onMouseDown = (e: React.MouseEvent) => {
    if (e.button !== 0) return; // правую кнопку обслуживает onCanvasContextMenu
    const { x, y } = posOf(e);
    const h = hit(x, y);
    if (h.type === 'ruler') {
      dragRef.current = {
        mode: 'scrub', clipId: '', trackId: '', startX: x,
        origStart: 0, origDur: 0, ghostDelta: 0, active: true,
      };
      setCursor({ ticks: tickOf(x), timescale: 60000 });
      return;
    }
    if (h.type === 'empty') {
      setSelection([]);
      return;
    }
    const { clip, track, edge } = h;
    setSelection([clip.id]);
    dragRef.current = {
      mode: edge ? 'trim' : 'move',
      clipId: clip.id,
      trackId: track.id,
      edge,
      startX: x,
      origStart: toBase(clip.range.start),
      origDur: toBase(clip.range.dur),
      ghostDelta: 0,
      active: false,
    };
  };

  const onMouseMove = (e: React.MouseEvent) => {
    const drag = dragRef.current;
    if (!drag) return;
    const { x } = posOf(e);
    if (drag.mode === 'scrub') {
      setCursor({ ticks: tickOf(x), timescale: 60000 });
      return;
    }
    if (!drag.active && Math.abs(x - drag.startX) < 3) return;
    drag.active = true;
    const rawDelta = Math.round(((x - drag.startX) / pps) * 60000);
    if (drag.mode === 'move') {
      const snapped = snap(drag.origStart + rawDelta, e);
      drag.ghostDelta = snapped - drag.origStart;
    } else {
      // Трим: снапим двигающийся край.
      const edgeTick =
        drag.edge === 'head' ? drag.origStart + rawDelta : drag.origStart + drag.origDur + rawDelta;
      const snapped = snap(edgeTick, e);
      drag.ghostDelta =
        drag.edge === 'head' ? snapped - drag.origStart : snapped - (drag.origStart + drag.origDur);
    }
    setPaintTick((v) => v + 1); // перерисовать гост
  };

  const onMouseUp = async () => {
    const drag = dragRef.current;
    dragRef.current = null;
    if (!drag || !drag.active || !seq) {
      setPaintTick((v) => v + 1);
      return;
    }
    if (drag.mode === 'scrub') return;
    if (drag.ghostDelta === 0) {
      setPaintTick((v) => v + 1);
      return;
    }
    if (drag.mode === 'move') {
      await sendCommand('clip.move', {
        sequenceId: seq.id,
        clipId: drag.clipId,
        toTicks: drag.origStart + drag.ghostDelta,
        mode: 'overwrite',
      });
    } else {
      await sendCommand('clip.trim', {
        sequenceId: seq.id,
        clipId: drag.clipId,
        edge: drag.edge,
        deltaTicks: drag.ghostDelta,
      });
    }
    setPaintTick((v) => v + 1);
  };

  // Колесо: Ctrl/⌘ — зум в точке, Shift или горизонтальный жест — по времени.
  // Вертикаль отдаём нативной прокрутке дорожек, когда им тесно; иначе колесо
  // по-прежнему листает время. Слушатель нативный и не пассивный: в React-овском
  // onWheel preventDefault не работает, и Ctrl+колесо зумило бы всю страницу.
  const wheelRef = useRef<(e: WheelEvent) => void>(() => {});
  wheelRef.current = (e: WheelEvent) => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    if (e.ctrlKey || e.metaKey) {
      e.preventDefault();
      const x = e.clientX - canvas.getBoundingClientRect().left;
      const atTick = tickOf(x);
      const next = Math.min(8, Math.max(MIN_ZOOM, zoom * (e.deltaY > 0 ? 0.85 : 1.18)));
      setZoom(next);
      setScrollX(Math.max(0, (atTick / 60000) * BASE_PX_PER_SEC * next - x));
      return;
    }
    const box = scrollRef.current;
    const tight = !!box && box.scrollHeight > box.clientHeight + 1;
    const dx = e.shiftKey || !tight ? e.deltaX + e.deltaY : e.deltaX;
    if (dx !== 0) setScrollX((s) => Math.max(0, s + dx));
    if (e.shiftKey || !tight) e.preventDefault();
  };
  useEffect(() => {
    const wrap = wrapRef.current;
    if (!wrap) return;
    const h = (e: WheelEvent) => wheelRef.current(e);
    wrap.addEventListener('wheel', h, { passive: false });
    return () => wrap.removeEventListener('wheel', h);
  }, [hasDoc]);

  const fitView = () => {
    if (!seq) return;
    let end = 60000;
    for (const tr of seq.tracks) {
      for (const c of clipsOf(tr)) {
        const e = toBase(c.range.start) + toBase(c.range.dur);
        if (e > end) end = e;
      }
    }
    const w = wrapRef.current?.clientWidth ?? 800;
    const ppsFit = (w - 40) / (end / 60000);
    setZoom(Math.min(8, Math.max(MIN_ZOOM, ppsFit / BASE_PX_PER_SEC)));
    setScrollX(0);
  };

  const hasClips = seq?.tracks.some((tr) => clipsOf(tr).length > 0);

  const MENU_TRACK_IDS = [
    'track.muteSelected',
    'track.unmuteSelected',
    'track.lockSelected',
    'track.unlockSelected',
    'track.transcribe',
    'track.addBelow',
    'track.rename',
    'track.remove',
  ];
  const MENU_TRACK_SEP = new Set(['track.transcribe', 'track.addBelow']);
  const menuItems: CtxItem[] = (
    menu?.kind === 'track' ? MENU_TRACK_IDS : MENU_IDS
  ).map((id) => {
    const cmd = getCommand(id);
    return {
      id,
      label: cmd ? t(cmd.titleKey) : id,
      shortcut: cmd?.shortcuts?.[0],
      disabled: cmd?.available?.() ?? null,
      danger: id === 'timeline.delete' || id === 'track.remove',
      sepBefore: menu?.kind === 'track' ? MENU_TRACK_SEP.has(id) : MENU_SEP_BEFORE.has(id),
    };
  });

  return (
    <div className="flex h-full flex-col bg-panel">
      <div className="flex items-center gap-1 border-b border-edge px-2 py-1">
        <span className="mr-1 text-xs font-semibold uppercase tracking-wide text-gray-400">
          {t('panel.timeline')}
          <HelpDot topic="editing" />
        </span>
        {(doc?.sequences.length ?? 0) > 1 && (
          <select
            value={seqIdx}
            onChange={(e) => setSeqIdx(Number(e.target.value))}
            className="rounded border border-edge bg-panel2 px-1 py-0.5 text-xs"
          >
            {doc?.sequences.map((s, i) => (
              <option key={s.id} value={i}>
                {s.name}
              </option>
            ))}
          </select>
        )}
        <span className="flex-1" />
      <button
        onClick={toggleMagnet}
        title={magnet ? t('tl.magnetOn') : t('tl.magnetOff')}
        aria-label={magnet ? t('tl.magnetOn') : t('tl.magnetOff')}
        className={`rounded border px-2 py-0.5 text-xs ${
          magnet ? 'border-accent bg-panel2 text-accent' : 'border-edge text-gray-500'
        }`}
      >
        🧲
      </button>
        <button
          onClick={() => void runCommand('project.undo', true)}
          title={`${t('cmd.project.undo')} (Ctrl+Z)`}
          aria-label={t('cmd.project.undo')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          ↶
        </button>
        <button
          onClick={() => void runCommand('project.redo', true)}
          title={`${t('cmd.project.redo')} (Ctrl+Shift+Z)`}
          aria-label={t('cmd.project.redo')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          ↷
        </button>
        <button
          onClick={() => void runCommand('timeline.split', true)}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          {t('tl.split')}
        </button>
        <button
          onClick={() => void runCommand('timeline.splitAll', true)}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          {t('tl.splitAll')}
        </button>
        <button
          onClick={() => setZoom(Math.max(MIN_ZOOM, zoom * 0.8))}
          title={t('tl.zoomOut')}
          aria-label={t('tl.zoomOut')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          −
        </button>
        <button
          onClick={() => setZoom(Math.min(8, zoom * 1.25))}
          title={t('tl.zoomIn')}
          aria-label={t('tl.zoomIn')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          +
        </button>
        <button
          onClick={fitView}
          title={t('tl.fit')}
          aria-label={t('tl.fit')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          ⤢
        </button>
      </div>
      {!doc ? (
        <div className="flex flex-1 items-center justify-center p-4 text-center text-xs text-gray-500">
          {t('err.noProject')}
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col">
          {!hasClips && (
            <div className="border-b border-edge px-2 py-1 text-center text-[11px] text-gray-500">
              {t('tl.empty')}
            </div>
          )}
          <div
            ref={scrollRef}
            onScroll={(e) => setScrollY(e.currentTarget.scrollTop)}
            className="flex min-h-0 flex-1 items-start overflow-y-auto"
          >
            <div className="min-h-full w-36 shrink-0 border-r border-edge">
              <div style={{ height: RULER_H }} className="sticky top-0 z-10 bg-panel" />
              {seq?.tracks.map((tr) => (
                <div
                  key={tr.id}
                  style={{ height: TRACK_H }}
                  className={`border-b border-edge ${
                    trackSel.includes(tr.id) ? 'bg-accent/15' : ''
                  }`}
                  onClick={(e) => {
                    e.stopPropagation();
                    if (e.shiftKey) {
                      setTrackSel(
                        trackSel.includes(tr.id)
                          ? trackSel.filter((x) => x !== tr.id)
                          : [...trackSel, tr.id],
                      );
                    } else {
                      setTrackSel([tr.id]);
                      setSelection([]);
                    }
                  }}
                  onContextMenu={(e) => {
                    e.preventDefault();
                    if (!seq) return;
                    if (!trackSel.includes(tr.id)) setTrackSel([tr.id]);
                    setSelection([]); // меню дорожки — про дорожку, а не про выделенный клип
                    setMenuPoint({ seqId: seq.id, trackId: tr.id, ticks: cursorTick });
                    setMenu({ x: e.clientX, y: e.clientY, kind: 'track' });
                  }}
                >
                  <div className="truncate px-2 pt-1 text-xs">
                    {tr.name} <span className="text-[10px] text-gray-500">{trackKindName(tr.kind, t)}</span>
                  </div>
                  {seq && <TrackControls seqId={seq.id} track={tr} />}
                </div>
              ))}
            </div>
            <div
              ref={wrapRef}
              className="min-h-full min-w-0 flex-1 cursor-crosshair overflow-hidden"
              onContextMenu={onCanvasContextMenu}
            >
              <canvas
                ref={canvasRef}
                onMouseDown={onMouseDown}
                onMouseMove={onMouseMove}
                onMouseUp={onMouseUp}
                onMouseLeave={onMouseUp}
              />
            </div>
          </div>
        </div>
      )}
      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          items={menuItems}
          onAction={(id) => {
            setMenu(null);
            // Точка правого клика — на одну команду: иначе позже вставка из
            // палитры вставала в место давнего клика, а не под курсор.
            void runCommand(id, true).finally(() => setMenuPoint(null));
          }}
          onClose={closeMenu}
        />
      )}
    </div>
  );
}
