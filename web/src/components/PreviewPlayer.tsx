// Плеер: скраб кадров (детерминированных) + Play сегментом от курсора.
// Оверлеи: безопасные зоны, рамка клипа, ручки (двигать/масштаб/кроп).
import { useCallback, useEffect, useRef, useState } from 'react';
import { fileUrl, getToken } from '../api/client';
import { clipsOf, fmtTime, toBase, type Clip } from '../api/types';
import { runCommand } from '../commands/registry';
import { useT } from '../i18n';
import { clipRect, toRat, type Rect } from '../preview/layout';
import { useJobs } from '../store/jobs';
import { useLibrary } from '../store/library';
import { segUrl, usePlayer } from '../store/player';
import { findClipInDoc, useProject } from '../store/project';
import { useUI } from '../store/ui';
import { useView } from '../store/view';
import { SubMoveHandle } from './SubMoveHandle';

type Handle = 'move' | 'nw' | 'ne' | 'sw' | 'se' | 'n' | 's' | 'w' | 'e' | null;

interface Ghost {
  rect: Rect; // display px
  handle: Handle;
  guides?: { x: number | null; y: number | null }; // линии снапа, display px
}

/** Живое перетаскивание видимого клипа: объект едет за мышью, а не контур. */
interface LiveDrag {
  kind: 'video' | 'image' | 'text';
  assetId?: string;
}

type Gesture =
  | { kind: 'pan'; startX: number; startY: number; panX: number; panY: number }
  | { kind: 'clip'; clipId: string; handle: Handle; startX: number; startY: number; orig: Rect };

const SNAP_PX = 8;
// Рамка не может уйти из вида целиком: минимум столько px остаётся на экране.
const MIN_VISIBLE_PX = 120;

/** Лучший снап по одной оси: края/центр клипа к краям/центру кадра. */
function bestSnap1D(
  clipEdges: number[],
  frameEdges: number[],
): { delta: number; guide: number } | null {
  let best: { delta: number; guide: number } | null = null;
  for (const c of clipEdges) {
    for (const f of frameEdges) {
      const d = f - c;
      if (Math.abs(d) <= SNAP_PX && (!best || Math.abs(d) < Math.abs(best.delta))) {
        best = { delta: d, guide: f };
      }
    }
  }
  return best;
}

export function PreviewPlayer() {
  const t = useT();
  const doc = useProject((s) => s.doc);
  const projectId = useProject((s) => s.projectId);
  const sendCommand = useProject((s) => s.sendCommand);
  const cursor = useView((s) => s.cursor);
  const subMove = useView((s) => s.subMove);
  const setCursor = useView((s) => s.setCursor);
  const selection = useView((s) => s.selection);
  const setSelection = useView((s) => s.setSelection);

  const mode = usePlayer((s) => s.mode);
  const jobId = usePlayer((s) => s.jobId);
  const segKey = usePlayer((s) => s.segKey);
  const direct = usePlayer((s) => s.direct);
  const segFrom = usePlayer((s) => s.segFrom);
  const segTo = usePlayer((s) => s.segTo);
  const scale = usePlayer((s) => s.scale);
  const setScale = usePlayer((s) => s.setScale);
  const safeZones = usePlayer((s) => s.safeZones);
  const setSafeZones = usePlayer((s) => s.setSafeZones);
  const manipMode = usePlayer((s) => s.manipMode);
  const setManipMode = usePlayer((s) => s.setManipMode);
  const stop = usePlayer((s) => s.stop);
  const onJobsChanged = usePlayer((s) => s.onJobsChanged);

  const jobs = useJobs((s) => s.jobs);
  const lastEvent = useJobs((s) => s.lastEvent);
  const libItems = useLibrary((s) => s.items);
  const pushToast = useUI((s) => s.pushToast);

  const boxRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const liveVideoRef = useRef<HTMLVideoElement>(null);
  const liveSeekRef = useRef(0);
  const srcImgCache = useRef(new Map<string, HTMLImageElement>());
  const drawRef = useRef<() => void>(() => {});
  const [liveDrag, setLiveDrag] = useState<LiveDrag | null>(null);
  const [disp, setDisp] = useState({ w: 0, h: 0 });
  const [viewport, setViewport] = useState({ w: 0, h: 0 });
  const [workspaceZoom, setWorkspaceZoom] = useState(1);
  const [workspacePan, setWorkspacePan] = useState({ x: 0, y: 0 });
  const [snapEdges, setSnapEdges] = useState(() => localStorage.getItem('vidgen_preview_snap') !== 'off');
  const [ghost, setGhost] = useState<Ghost | null>(null);
  const dragRef = useRef<Gesture | null>(null);

  const [frameUrl, setFrameUrl] = useState('');
  const [frameLoading, setFrameLoading] = useState(false);
  const [frameError, setFrameError] = useState('');
  const [retryTick, setRetryTick] = useState(0);
  const frameReqRef = useRef(0);

  const seq = doc?.sequences[0];
  const projW = doc?.project.width ?? 1080;
  const projH = doc?.project.height ?? 1920;
  const cursorTick = toBase(cursor);

  // Подхват готового сегмента.
  useEffect(() => {
    onJobsChanged();
  }, [lastEvent, jobs, onJobsChanged]);

  // Плавный курсор при воспроизведении: timeupdate идёт ~4 Гц,
  // поэтому во время play читаем currentTime каждый кадр.
  useEffect(() => {
    if (mode !== 'play') return;
    let raf = 0;
    const tick = () => {
      const v = videoRef.current;
      if (v && !v.paused && !v.seeking) {
        const cur = Math.max(0, segFrom + Math.round(v.currentTime * 60000));
        if (direct && cur >= segTo) {
          setCursor({ ticks: segTo, timescale: 60000 });
          stop();
          return;
        }
        setCursor({ ticks: cur, timescale: 60000 });
      }
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [mode, segFrom, segTo, direct, setCursor, stop]);

  // Конец секвенции.
  let seqEnd = 0;
  if (seq) {
    for (const tr of seq.tracks) {
      for (const c of clipsOf(tr)) {
        const e = toBase(c.range.start) + toBase(c.range.dur);
        if (e > seqEnd) seqEnd = e;
      }
    }
  }

  // Выбранный видеоклип под манипуляции.
  const found = selection.length === 1 ? findClipInDoc(doc, selection[0]) : null;
  // Только если курсор внутри клипа: иначе рамка выделенного клипа рисовалась
  // поверх кадра другого и перетаскивание двигало невидимый клип.
  const underCursor =
    !!found &&
    cursorTick >= toBase(found.clip.range.start) &&
    cursorTick < toBase(found.clip.range.start) + toBase(found.clip.range.dur);
  const clip: Clip | null =
    found &&
    underCursor &&
    (found.clip.kind === 'video' || found.clip.kind === 'image' || found.clip.kind === 'text')
      ? found.clip
      : null;
  const dimsFor = (c: Clip): [number, number] => {
    const a = c.assetId ? libItems.find((x) => x.id === c.assetId) : undefined;
    return [a?.width || projW, a?.height || projH];
  };
  const rectOf = (c: Clip): Rect => {
    const [sw, sh] = dimsFor(c);
    return clipRect(c, sw, sh, projW, projH);
  };
  const rect: Rect | null = clip ? rectOf(clip) : null;

  // Базовый размер кадра (fit) внутри чёрной рабочей области.
  // Самовосстановление: если коробка ещё нулевая (раскладка не сошлась) —
  // повторить на следующих кадрах; ResizeObserver может отсутствовать.
  useEffect(() => {
    let raf = 0;
    let attempts = 0;
    const measure = () => {
      const el = boxRef.current;
      if (!el) return;
      const bw = el.clientWidth;
      const bh = el.clientHeight;
      if (bw <= 0 || bh <= 0) {
        if (attempts < 60) {
          attempts += 1;
          raf = requestAnimationFrame(measure);
        }
        return;
      }
      attempts = 0;
      const s = projW > 0 && projH > 0 ? Math.min(bw / projW, bh / projH) : 0;
      const w = Math.floor(projW * s);
      const h = Math.floor(projH * s);
      setViewport((prev) => (prev.w === bw && prev.h === bh ? prev : { w: bw, h: bh }));
      setDisp((prev) => (prev.w === w && prev.h === h ? prev : { w, h }));
    };
    measure();
    let ro: ResizeObserver | null = null;
    try {
      if (typeof ResizeObserver !== 'undefined' && boxRef.current) {
        ro = new ResizeObserver(measure);
        ro.observe(boxRef.current);
      }
    } catch {
      ro = null;
    }
    window.addEventListener('resize', measure);
    return () => {
      cancelAnimationFrame(raf);
      ro?.disconnect();
      window.removeEventListener('resize', measure);
    };
  }, [projW, projH, seq?.id]);

  // Смена проекта/формата возвращает рабочую область к fit.
  useEffect(() => {
    setWorkspaceZoom(1);
    setWorkspacePan({ x: 0, y: 0 });
  }, [projectId, projW, projH]);

  // Загрузка кадра (дебаунс, отмена).
  useEffect(() => {
    if (!projectId || !seq || mode !== 'scrub') return;
    setFrameLoading(true);
    setFrameError('');
    const ctl = new AbortController();
    frameReqRef.current += 1;
    const reqId = frameReqRef.current;
    const id = setTimeout(() => {
      fetch(`/api/v1/projects/${projectId}/preview/frame?t=${cursorTick}&w=${scale}`, {
        headers: { Authorization: `Bearer ${getToken()}` },
        signal: ctl.signal,
      })
        .then(async (res) => {
          if (!res.ok) {
            const data = (await res.json().catch(() => ({}))) as {
              error?: { message?: string };
            };
            throw new Error(data.error?.message || `HTTP ${res.status}`);
          }
          return res.blob();
        })
        .then((blob) => {
          // Атомарная замена: старый кадр висит до полной готовности нового,
          // иначе между src виден чёрный фон (мерцание).
          const url = URL.createObjectURL(blob);
          const probe = new Image();
          probe.onload = () => {
            if (frameReqRef.current !== reqId) {
              URL.revokeObjectURL(url);
              return;
            }
            setFrameUrl((old) => {
              if (old) URL.revokeObjectURL(old);
              return url;
            });
            setFrameLoading(false);
          };
          probe.onerror = () => {
            URL.revokeObjectURL(url);
            if (frameReqRef.current !== reqId) return;
            setFrameError(t('player.frameDecode'));
            setFrameLoading(false);
          };
          probe.src = url;
        })
        .catch((e: Error) => {
          if (e.name === 'AbortError') return;
          if (frameReqRef.current !== reqId) return;
          setFrameError(e.message);
          setFrameLoading(false);
        });
    }, 220);
    return () => {
      clearTimeout(id);
      ctl.abort();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, seq?.id, cursorTick, scale, mode, doc, retryTick]);

  const s = (disp.w / projW || 0) * workspaceZoom; // px проекта → экран
  const frameW = disp.w * workspaceZoom;
  const frameH = disp.h * workspaceZoom;
  const frameX = (viewport.w - frameW) / 2 + workspacePan.x;
  const frameY = (viewport.h - frameH) / 2 + workspacePan.y;
  const toDisp = useCallback(
    (r: Rect): Rect => ({
      x: frameX + r.x * s,
      y: frameY + r.y * s,
      w: r.w * s,
      h: r.h * s,
    }),
    [frameX, frameY, s],
  );

  // Не дать рамке уйти из вида целиком (иначе чёрный экран без ориентиров).
  const clampPan = useCallback(
    (pan: { x: number; y: number }, zoom: number) => {
      if (viewport.w <= 0 || viewport.h <= 0 || disp.w <= 0 || disp.h <= 0) return pan;
      const fw = disp.w * zoom;
      const fh = disp.h * zoom;
      const minX = MIN_VISIBLE_PX - fw / 2 - viewport.w / 2;
      const maxX = viewport.w / 2 - MIN_VISIBLE_PX + fw / 2;
      const minY = MIN_VISIBLE_PX - fh / 2 - viewport.h / 2;
      const maxY = viewport.h / 2 - MIN_VISIBLE_PX + fh / 2;
      return {
        x: Math.min(maxX, Math.max(minX, pan.x)),
        y: Math.min(maxY, Math.max(minY, pan.y)),
      };
    },
    [viewport, disp],
  );

  const zoomAt = (clientX: number, clientY: number, factor: number) => {
    const box = boxRef.current;
    if (!box) return;
    const br = box.getBoundingClientRect();
    const px = clientX - br.left - viewport.w / 2;
    const py = clientY - br.top - viewport.h / 2;
    const next = Math.min(8, Math.max(0.1, workspaceZoom * factor));
    const k = next / workspaceZoom;
    setWorkspacePan(
      clampPan(
        {
          x: px - (px - workspacePan.x) * k,
          y: py - (py - workspacePan.y) * k,
        },
        next,
      ),
    );
    setWorkspaceZoom(next);
  };

  const fitWorkspace = () => {
    setWorkspaceZoom(1);
    setWorkspacePan({ x: 0, y: 0 });
  };

  // Нативный не-пассивный слушатель: в React-овском onWheel preventDefault
  // не действует, и Ctrl+колесо (щипок) зумило бы заодно всю страницу.
  const wheelRef = useRef<(e: WheelEvent) => void>(() => {});
  wheelRef.current = (e: WheelEvent) => {
    e.preventDefault();
    if (e.deltaY === 0) return; // горизонтальный жест масштаб не меняет
    zoomAt(e.clientX, e.clientY, e.deltaY < 0 ? 1.12 : 1 / 1.12);
  };
  const hasDoc = !!doc;
  useEffect(() => {
    const box = boxRef.current;
    if (!box) return;
    const h = (e: WheelEvent) => wheelRef.current(e);
    box.addEventListener('wheel', h, { passive: false });
    return () => box.removeEventListener('wheel', h);
  }, [hasDoc]);

  // Вписать исходник покрытием в прямоугольник (приближение cover-превью).
  const drawCover = useCallback(
    (ctx: CanvasRenderingContext2D, img: HTMLImageElement | HTMLVideoElement, r: Rect) => {
      const iw = img instanceof HTMLVideoElement ? img.videoWidth : img.naturalWidth;
      const ih = img instanceof HTMLVideoElement ? img.videoHeight : img.naturalHeight;
      if (!iw || !ih || r.w <= 0 || r.h <= 0) return;
      const k = Math.max(r.w / iw, r.h / ih);
      const dw = iw * k;
      const dh = ih * k;
      ctx.save();
      ctx.beginPath();
      ctx.rect(r.x, r.y, r.w, r.h);
      ctx.clip();
      ctx.drawImage(img, r.x + (r.w - dw) / 2, r.y + (r.h - dh) / 2, dw, dh);
      ctx.restore();
    },
    [],
  );

  // Текстовая заглушка перетаскивания (точное начертание — только из бэкенда).
  const drawDragText = useCallback((ctx: CanvasRenderingContext2D, text: string, r: Rect) => {
    const lines = (text || '').split('\n').slice(0, 8);
    if (lines.length === 0) return;
    const size = Math.max(10, (r.h / Math.max(1, lines.length)) * 0.5);
    ctx.save();
    ctx.font = `${size}px system-ui`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.lineWidth = Math.max(1, size / 12);
    ctx.strokeStyle = 'rgba(0,0,0,0.85)';
    ctx.fillStyle = '#fff';
    const step = r.h / lines.length;
    lines.forEach((line, i) => {
      const y = r.y + step * (i + 0.5);
      ctx.strokeText(line, r.x + r.w / 2, y, r.w - 8);
      ctx.fillText(line, r.x + r.w / 2, y, r.w - 8);
    });
    ctx.restore();
  }, []);

  // Отрисовка оверлея. Живой объект рисуется поверх затемнённого кадра.
  const drawOverlay = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const dpr = window.devicePixelRatio || 1;
    canvas.width = viewport.w * dpr;
    canvas.height = viewport.h * dpr;
    canvas.style.width = `${viewport.w}px`;
    canvas.style.height = `${viewport.h}px`;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.scale(dpr, dpr);
    ctx.clearRect(0, 0, viewport.w, viewport.h);
    if (frameW > 0 && frameH > 0) {
      ctx.strokeStyle = '#555b68';
      ctx.lineWidth = 1;
      ctx.strokeRect(frameX + 0.5, frameY + 0.5, frameW - 1, frameH - 1);
    }
    if (safeZones && frameW > 0) {
      // Action-safe 90%, title-safe 80%.
      ctx.setLineDash([6, 4]);
      ctx.strokeStyle = '#4ade80';
      ctx.lineWidth = 1;
      ctx.strokeRect(frameX + frameW * 0.05, frameY + frameH * 0.05, frameW * 0.9, frameH * 0.9);
      ctx.strokeStyle = '#fbbf24';
      ctx.strokeRect(frameX + frameW * 0.1, frameY + frameH * 0.1, frameW * 0.8, frameH * 0.8);
      ctx.setLineDash([]);
      // Маски интерфейса TikTok/Reels (приблизительно).
      ctx.fillStyle = 'rgba(248,113,113,0.25)';
      ctx.fillRect(frameX + frameW * 0.86, frameY + frameH * 0.3, frameW * 0.14, frameH * 0.4); // правый рейл
      ctx.fillRect(frameX, frameY + frameH * 0.84, frameW, frameH * 0.16); // низ
      ctx.fillStyle = '#f87171';
      ctx.font = '10px system-ui';
      ctx.fillText('UI', frameX + frameW * 0.9, frameY + frameH * 0.33);
    }
    const r = ghost?.rect ?? (rect ? toDisp(rect) : null);
    // Направляющие сработавшего магнита.
    if (ghost?.guides && mode === 'scrub') {
      ctx.save();
      ctx.setLineDash([4, 4]);
      ctx.strokeStyle = '#fbbf24';
      ctx.lineWidth = 1;
      if (ghost.guides.x != null) {
        ctx.beginPath();
        ctx.moveTo(ghost.guides.x + 0.5, 0);
        ctx.lineTo(ghost.guides.x + 0.5, viewport.h);
        ctx.stroke();
      }
      if (ghost.guides.y != null) {
        ctx.beginPath();
        ctx.moveTo(0, ghost.guides.y + 0.5);
        ctx.lineTo(viewport.w, ghost.guides.y + 0.5);
        ctx.stroke();
      }
      ctx.restore();
    }
    if (r && clip && mode === 'scrub') {
      // Живой объект вместо пустого контура.
      if (liveDrag) {
        if (liveDrag.kind === 'image' && clip.assetId) {
          let im = srcImgCache.current.get(clip.assetId);
          if (!im) {
            im = new Image();
            im.onload = () => {
              if (dragRef.current) drawRef.current();
            };
            im.src = fileUrl(clip.assetId, 'original');
            if (srcImgCache.current.size > 12) {
              const first = srcImgCache.current.keys().next();
              if (!first.done) srcImgCache.current.delete(first.value);
            }
            srcImgCache.current.set(clip.assetId, im);
          }
          if (im.complete && im.naturalWidth > 0) drawCover(ctx, im, r);
        } else if (liveDrag.kind === 'video') {
          const v = liveVideoRef.current;
          if (v && v.readyState >= 2 && v.videoWidth > 0) drawCover(ctx, v, r);
        } else if (liveDrag.kind === 'text') {
          drawDragText(ctx, clip.text || '', r);
        }
      }
      ctx.strokeStyle = '#6ea8fe';
      ctx.lineWidth = 1.5;
      ctx.strokeRect(r.x, r.y, r.w, r.h);
      // Ручки.
      const hs = 8;
      const dots: [number, number][] = [
        [r.x, r.y],
        [r.x + r.w, r.y],
        [r.x, r.y + r.h],
        [r.x + r.w, r.y + r.h],
      ];
      if (manipMode === 'crop') {
        dots.push(
          [r.x + r.w / 2, r.y],
          [r.x + r.w / 2, r.y + r.h],
          [r.x, r.y + r.h / 2],
          [r.x + r.w, r.y + r.h / 2],
        );
      }
      ctx.fillStyle = '#6ea8fe';
      for (const [dx, dy] of dots) {
        ctx.fillRect(dx - hs / 2, dy - hs / 2, hs, hs);
      }
    }
  }, [
    viewport,
    frameW,
    frameH,
    frameX,
    frameY,
    safeZones,
    ghost,
    rect,
    clip,
    mode,
    manipMode,
    toDisp,
    liveDrag,
    drawCover,
    drawDragText,
  ]);

  useEffect(() => {
    drawRef.current = drawOverlay;
    drawOverlay();
  });

  // Покадровая отрисовка видео при перетаскивании (кадры декодируются асинхронно).
  useEffect(() => {
    if (!liveDrag || liveDrag.kind !== 'video') return;
    let raf = 0;
    const loop = () => {
      drawRef.current();
      raf = requestAnimationFrame(loop);
    };
    raf = requestAnimationFrame(loop);
    return () => cancelAnimationFrame(raf);
  }, [liveDrag]);

  useEffect(
    () => () => {
      liveVideoRef.current?.pause();
    },
    [],
  );

  // Свежий кадр пришёл (или ошибка) — живой drag и призрак больше не нужны:
  // объект уже лежит ровно на зафиксированной позиции.
  useEffect(() => {
    setGhost(null);
    setLiveDrag(null);
    const lv = liveVideoRef.current;
    if (lv) {
      lv.pause();
      lv.removeAttribute('src');
      lv.load();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [frameUrl, frameError]);

  // Чистая геометрия: ручки и тело прямоугольника (display px).
  const hitHandleFor = (r: Rect, x: number, y: number): Handle => {
    const near = (px: number, py: number) => Math.abs(x - px) < 8 && Math.abs(y - py) < 8;
    if (near(r.x, r.y)) return 'nw';
    if (near(r.x + r.w, r.y)) return 'ne';
    if (near(r.x, r.y + r.h)) return 'sw';
    if (near(r.x + r.w, r.y + r.h)) return 'se';
    if (manipMode === 'crop') {
      if (near(r.x + r.w / 2, r.y)) return 'n';
      if (near(r.x + r.w / 2, r.y + r.h)) return 's';
      if (near(r.x, r.y + r.h / 2)) return 'w';
      if (near(r.x + r.w, r.y + r.h / 2)) return 'e';
    }
    if (x >= r.x && x <= r.x + r.w && y >= r.y && y <= r.y + r.h) return 'move';
    return null;
  };

  // Верхний видимый клип под точкой на текущем кадре (сверху вниз по дорожкам).
  const pickClipAt = (x: number, y: number): { clip: Clip; rect: Rect } | null => {
    if (!seq) return null;
    for (let ti = seq.tracks.length - 1; ti >= 0; ti--) {
      const clips = clipsOf(seq.tracks[ti]);
      for (let ci = clips.length - 1; ci >= 0; ci--) {
        const c = clips[ci];
        if (c.kind !== 'video' && c.kind !== 'image' && c.kind !== 'text') continue;
        const s = toBase(c.range.start);
        if (cursorTick < s || cursorTick >= s + toBase(c.range.dur)) continue;
        const r = toDisp(rectOf(c));
        if (x >= r.x && x <= r.x + r.w && y >= r.y && y <= r.y + r.h) {
          return { clip: c, rect: r };
        }
      }
    }
    return null;
  };

  const posOf = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const rc = canvasRef.current!.getBoundingClientRect();
    return { x: e.clientX - rc.left, y: e.clientY - rc.top };
  };

  const onPointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId);
    if (e.button === 1) {
      e.preventDefault();
      dragRef.current = {
        kind: 'pan',
        startX: e.clientX,
        startY: e.clientY,
        panX: workspacePan.x,
        panY: workspacePan.y,
      };
      return;
    }
    if (e.button !== 0 || mode !== 'scrub') return;
    if (dragRef.current) return;
    const { x, y } = posOf(e);
    // Сначала ручки текущего выделения, иначе — клип под точкой (и выбрать его).
    let h = rect && clip ? hitHandleFor(toDisp(rect), x, y) : null;
    let target = clip;
    let targetRect = rect ? toDisp(rect) : null;
    if (!h) {
      const hit = pickClipAt(x, y);
      if (!hit) {
        setSelection([]);
        return;
      }
      setSelection([hit.clip.id]);
      target = hit.clip;
      targetRect = hit.rect;
      h = hitHandleFor(targetRect, x, y) ?? 'move';
    }
    if (!h || !target || !targetRect) return;
    if (manipMode === 'crop' && h === 'move') return; // в режиме кропа тело не тянем
    dragRef.current = { kind: 'clip', clipId: target.id, handle: h, startX: x, startY: y, orig: targetRect };
    if (target.kind === 'video' || target.kind === 'image' || target.kind === 'text') {
      setLiveDrag({ kind: target.kind, assetId: target.assetId });
      if (target.kind === 'video' && target.assetId) {
        const v = liveVideoRef.current;
        if (v) {
          const srcSec = Math.max(
            0,
            (toBase(target.sourceIn) + (cursorTick - toBase(target.range.start))) / 60000,
          );
          liveSeekRef.current = srcSec;
          const ta = libItems.find((a) => a.id === target.assetId);
          v.src = fileUrl(target.assetId, ta?.proxyPath ? 'proxy' : 'original');
          try {
            v.currentTime = srcSec;
          } catch {
            /* встанет в onLoadedMetadata */
          }
        }
      }
    }
  };

  const onPointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    if (drag.kind === 'pan') {
      setWorkspacePan(
        clampPan(
          {
            x: drag.panX + e.clientX - drag.startX,
            y: drag.panY + e.clientY - drag.startY,
          },
          workspaceZoom,
        ),
      );
      return;
    }
    // Активный клип ещё существует (выделение могло смениться на mousedown).
    const active = drag.clipId ? findClipInDoc(doc, drag.clipId) : null;
    if (!active) return;
    const activeClip = active.clip;
    const { x, y } = posOf(e);
    const dx = x - drag.startX;
    const dy = y - drag.startY;
    const o = drag.orig;
    let nr: Rect = { ...o };
    // Магнит: края/центр к краям/центру кадра; ⌘ временно отключает (как на таймлайне).
    const snapOn = snapEdges && manipMode === 'move' && !e.metaKey;
    let guideX: number | null = null;
    let guideY: number | null = null;
    if (drag.handle === 'move') {
      nr = { ...o, x: o.x + dx, y: o.y + dy };
    } else if (drag.handle && drag.handle.length === 2) {
      // Углы — равномерный масштаб от противоположного (неподвижного) угла:
      // едет только тянущийся угол, остальные края стоят.
      const east = drag.handle[1] === 'e';
      const south = drag.handle[0] === 's';
      const ax = east ? o.x : o.x + o.w;
      const ay = south ? o.y : o.y + o.h;
      const ocx = east ? o.x + o.w : o.x;
      const ocy = south ? o.y + o.h : o.y;
      const d0 = Math.hypot(o.w, o.h) || 1;
      const place = (ff: number): Rect => {
        const w = o.w * ff;
        const h = o.h * ff;
        return { x: east ? ax : ax - w, y: south ? ay : ay - h, w, h };
      };
      // Те же границы, что в коммите (абсолютный масштаб 0.01..100),
      // иначе призрак и результат разойдутся.
      const sp = (activeClip.transform.scale || '1/1').split('/');
      const curK = Number(sp[0]) / Number(sp[1]) || 1;
      const fMin = Math.max(0.05, 0.01 / curK);
      const fMax = 100 / curK;
      const clampF = (f: number) => Math.min(fMax, Math.max(fMin, f));
      nr = place(clampF(Math.hypot(ocx + dx - ax, ocy + dy - ay) / d0));
      if (snapOn && o.w > 0 && o.h > 0) {
        // Магнит: притянуть тянущиеся края к границам и центру кадра.
        const ex = east ? nr.x + nr.w : nr.x;
        const ey = south ? nr.y + nr.h : nr.y;
        const cand: { f: number; d: number; gx: number | null; gy: number | null }[] = [];
        for (const fx of [frameX, frameX + frameW / 2, frameX + frameW]) {
          if (Math.abs(ex - fx) <= SNAP_PX) {
            const ff = (fx - ax) / ((east ? 1 : -1) * o.w);
            if (ff >= fMin && ff <= fMax) cand.push({ f: ff, d: Math.abs(ex - fx), gx: fx, gy: null });
          }
        }
        for (const fy of [frameY, frameY + frameH / 2, frameY + frameH]) {
          if (Math.abs(ey - fy) <= SNAP_PX) {
            const ff = (fy - ay) / ((south ? 1 : -1) * o.h);
            if (ff >= fMin && ff <= fMax) cand.push({ f: ff, d: Math.abs(ey - fy), gx: null, gy: fy });
          }
        }
        cand.sort((a, b) => a.d - b.d);
        if (cand[0]) {
          nr = place(cand[0].f);
          guideX = cand[0].gx;
          guideY = cand[0].gy;
        }
      }
    } else if (drag.handle) {
      // Края — кроп.
      if (drag.handle === 'w') nr = { ...o, x: o.x + dx, w: o.w - dx };
      if (drag.handle === 'e') nr = { ...o, w: o.w + dx };
      if (drag.handle === 'n') nr = { ...o, y: o.y + dy, h: o.h - dy };
      if (drag.handle === 's') nr = { ...o, h: o.h + dy };
    }
    if (snapOn && drag.handle === 'move') {
      // Края и центр клипа — к краям и центру кадра.
      const sx = bestSnap1D(
        [nr.x, nr.x + nr.w / 2, nr.x + nr.w],
        [frameX, frameX + frameW / 2, frameX + frameW],
      );
      if (sx) {
        nr.x += sx.delta;
        guideX = sx.guide;
      }
      const sy = bestSnap1D(
        [nr.y, nr.y + nr.h / 2, nr.y + nr.h],
        [frameY, frameY + frameH / 2, frameY + frameH],
      );
      if (sy) {
        nr.y += sy.delta;
        guideY = sy.guide;
      }
      // Углы снапятся внутри своей ветки (якорь — противоположный угол).
    }
    setGhost({
      rect: nr,
      handle: drag.handle,
      guides: guideX != null || guideY != null ? { x: guideX, y: guideY } : undefined,
    });
  };

  const onPointerUp = async () => {
    const drag = dragRef.current;
    dragRef.current = null;
    if (drag?.kind === 'pan') return;
    const g = ghost;
    // Призрак и живой объект держим до свежего кадра (чистит эффект
    // на frameUrl) — иначе объект прыгает назад на старую позицию.
    // При отказе команды — снять сразу.
    const dropReset = () => {
      setGhost(null);
      setLiveDrag(null);
      const lv = liveVideoRef.current;
      if (lv) {
        lv.pause();
        lv.removeAttribute('src');
        lv.load();
      }
    };
    if (!drag || drag.kind !== 'clip') {
      dropReset();
      return;
    }
    const done = drag.clipId ? findClipInDoc(doc, drag.clipId) : null;
    if (!done || !g) {
      dropReset();
      return;
    }
    const doneClip = done.clip;
    if (!(s > 0)) {
      dropReset();
      return;
    }
    const o = drag.orig;
    const dx = (g.rect.x - o.x) / s; // в пикселях проекта
    const dy = (g.rect.y - o.y) / s;
    if (!Number.isFinite(dx) || !Number.isFinite(dy)) {
      dropReset();
      return;
    }
    if (drag.handle === 'move') {
      if (Math.abs(dx) < 1 && Math.abs(dy) < 1) {
        dropReset();
        return;
      }
      const tOff = doneClip.transform.offset || ['0/1', '0/1'];
      const cur = (i: number) => {
        const p = (tOff[i] || '0/1').split('/');
        return Number(p[0]) / Number(p[1]);
      };
      const ok = await sendCommand('clip.setTransform', {
        sequenceId: done.seqId,
        clipId: doneClip.id,
        offsetX: toRat(cur(0) + dx / projW),
        offsetY: toRat(cur(1) + dy / projH),
      });
      if (!ok) dropReset();
    } else if (drag.handle && drag.handle.length === 2) {
      const f = o.w > 0 ? g.rect.w / o.w : 1;
      if (!Number.isFinite(f) || Math.abs(f - 1) < 0.005) {
        dropReset();
        return;
      }
      const sp = (doneClip.transform.scale || '1/1').split('/');
      const curK = Number(sp[0]) / Number(sp[1]) || 1;
      const nk = Math.min(100, Math.max(0.01, curK * f));
      // Призрак масштабирует от противоположного угла, а бэкенд — от центра:
      // компенсируем сдвиг центра через offset, иначе объект прыгнет.
      // Формулы — те же, что в clipRect (фронт) и overlayXY (бэкенд).
      const gx = (g.rect.x - frameX) / s;
      const gy = (g.rect.y - frameY) / s;
      const t = doneClip.transform;
      const fit = t.fit || 'auto';
      const [fsw, fsh] = dimsFor(doneClip);
      const fw = fit === 'original' ? fsw : projW;
      const fh = fit === 'original' ? fsh : projH;
      const w2 = fw * nk;
      const h2 = fh * nk;
      let offX: string;
      let offY: string;
      if (fit === 'original') {
        const ax = (t.anchor?.[0] ?? 1) / 2;
        const ay = (t.anchor?.[1] ?? 1) / 2;
        offX = toRat((gx - (projW - w2) * ax) / projW);
        offY = toRat((gy - (projH - h2) * ay) / projH);
      } else {
        offX = toRat((gx - (projW - w2) / 2) / projW);
        offY = toRat((gy - (projH - h2) / 2) / projH);
      }
      const ok = await sendCommand('clip.setTransform', {
        sequenceId: done.seqId,
        clipId: doneClip.id,
        scale: toRat(nk),
        offsetX: offX,
        offsetY: offY,
      });
      if (!ok) dropReset();
    } else if (drag.handle) {
      // Кроп в долях исходника (приближённо через рамку).
      const cur = (doneClip.transform.crop || ['0/1', '0/1', '0/1', '0/1']).map((v) => {
        const p = v.split('/');
        return Number(p[0]) / Number(p[1]);
      });
      const [l, tp, r, bt] = cur;
      const dw = (g.rect.w - o.w) / o.w;
      const dh = (g.rect.h - o.h) / o.h;
      const next = [...cur];
      if (drag.handle === 'w') {
        next[0] = l - dw / (1 - l - r || 1);
      }
      if (drag.handle === 'e') {
        next[2] = r - dw / (1 - l - r || 1);
      }
      if (drag.handle === 'n') {
        next[1] = tp - dh / (1 - tp - bt || 1);
      }
      if (drag.handle === 's') {
        next[3] = bt - dh / (1 - tp - bt || 1);
      }
      for (let i = 0; i < 4; i++) next[i] = Math.min(0.9, Math.max(0, next[i]));
      if (next[0] + next[2] >= 1 || next[1] + next[3] >= 1) {
        pushToast({ message: t('err.cropFull') });
        dropReset();
        return;
      }
      const ok = await sendCommand('clip.setTransform', {
        sequenceId: done.seqId,
        clipId: doneClip.id,
        crop: next.map(toRat),
      });
      if (!ok) dropReset();
    }
  };

  const job = jobId ? jobs.find((j) => j.id === jobId) : undefined;
  const progress = job ? Math.round(job.progress * 100) : 0;

  if (!doc || !seq) {
    return (
      <div className="flex h-full items-center justify-center p-4 text-center text-xs text-gray-500">
        {t('player.empty')}
      </div>
    );
  }

  return (
    <div className="flex h-full flex-col bg-panel">
      <div className="flex items-center gap-1 border-b border-edge px-2 py-1">
        <button
          onClick={() => void runCommand('player.toggle')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          {mode === 'scrub' ? t('player.play') : t('player.stop')}
        </button>
        <span className="ml-1 font-mono text-xs text-gray-400">
          {fmtTime(cursorTick)} / {fmtTime(seqEnd)}
        </span>
        {mode === 'rendering' && (
          <span className="ml-1 text-xs text-warn">{t('player.rendering', { p: progress })}</span>
        )}
        {mode === 'play' && (
          <span className="ml-1 text-xs text-ok">
            {direct ? t('player.direct') : t('player.live')}
          </span>
        )}
        <span className="flex-1" />
        <button
          onClick={() => setManipMode(manipMode === 'move' ? 'crop' : 'move')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          {manipMode === 'move' ? t('player.move') : t('player.crop')}
        </button>
        <button
          onClick={() => setSafeZones(!safeZones)}
          className={`rounded border px-2 py-0.5 text-xs ${
            safeZones ? 'border-accent text-accent' : 'border-edge text-gray-500'
          }`}
        >
          {t('player.safe')}
        </button>
        <button
          onClick={() => {
            const next = !snapEdges;
            setSnapEdges(next);
            localStorage.setItem('vidgen_preview_snap', next ? 'on' : 'off');
          }}
          title={t('player.snap')}
          aria-label={t('player.snap')}
          className={`rounded border px-2 py-0.5 text-xs ${
            snapEdges ? 'border-accent text-accent' : 'border-edge text-gray-500'
          }`}
        >
          🧲
        </button>
        <button
          onClick={() => {
            const next = Math.max(0.1, workspaceZoom / 1.2);
            setWorkspaceZoom(next);
            setWorkspacePan((p) => clampPan(p, next));
          }}
          title={t('player.zoomOut')}
          aria-label={t('player.zoomOut')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          −
        </button>
        <button
          onClick={fitWorkspace}
          title={t('player.fitWorkspace')}
          className="min-w-12 rounded border border-edge bg-panel2 px-1 py-0.5 text-[10px] hover:border-accent"
        >
          {Math.round(workspaceZoom * 100)}%
        </button>
        <button
          onClick={() => {
            const next = Math.min(8, workspaceZoom * 1.2);
            setWorkspaceZoom(next);
            setWorkspacePan((p) => clampPan(p, next));
          }}
          title={t('player.zoomIn')}
          aria-label={t('player.zoomIn')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          +
        </button>
        <button
          onClick={fitWorkspace}
          title={t('player.fitWorkspace')}
          aria-label={t('player.fitWorkspace')}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          ⤢
        </button>
        <select
          value={scale}
          onChange={(e) => setScale(Number(e.target.value))}
          title={t('player.scale')}
          className="rounded border border-edge bg-panel2 px-1 py-0.5 text-xs"
        >
          {[360, 540, 720].map((w) => (
            <option key={w} value={w}>
              {w}p
            </option>
          ))}
        </select>
      </div>
      <div
        ref={boxRef}
        className={`relative flex min-h-0 flex-1 overflow-hidden bg-black ${dragRef.current?.kind === 'pan' ? 'cursor-grabbing' : ''}`}
        title={t('player.workspaceHint')}
        onContextMenu={(e) => e.preventDefault()}
        onDoubleClick={fitWorkspace}
      >
        {mode === 'play' && segKey && projectId ? (
          <video
            key={segKey}
            ref={videoRef}
            src={direct ? fileUrl(direct.assetId, direct.kind) : segUrl(projectId, segKey)}
            autoPlay
            controls
            style={{
              position: 'absolute',
              left: frameX,
              top: frameY,
              width: frameW,
              height: frameH,
              objectFit: direct ? 'cover' : undefined,
            }}
            onLoadedMetadata={(e) => {
              if (direct && direct.offsetSec > 0) e.currentTarget.currentTime = direct.offsetSec;
            }}
            onTimeUpdate={(e) => {
              const v = e.currentTarget;
              const cur = Math.max(0, segFrom + Math.round(v.currentTime * 60000));
              if (direct && cur >= segTo) {
                setCursor({ ticks: segTo, timescale: 60000 });
                stop();
                return;
              }
              setCursor({ ticks: cur, timescale: 60000 });
            }}
            onEnded={() => {
              setCursor({ ticks: segFrom, timescale: 60000 });
              stop();
            }}
            onError={() => {
              stop();
              pushToast({ message: t('player.failed') });
            }}
          />
        ) : frameUrl ? (
          // Чёрная область вокруг рамки — рабочее поле вне композиции.
          // eslint-disable-next-line jsx-a11y/alt-text
          <img
            src={frameUrl}
            style={{
              position: 'absolute',
              left: frameX,
              top: frameY,
              width: frameW,
              height: frameH,
              objectFit: 'fill',
              pointerEvents: 'none',
              opacity: liveDrag ? 0.35 : 1,
              transition: 'opacity 150ms linear',
            }}
            draggable={false}
          />
        ) : null}
        <video
          ref={liveVideoRef}
          muted
          playsInline
          preload="auto"
          style={{ display: 'none' }}
          onLoadedMetadata={(e) => {
            if (liveSeekRef.current > 0) {
              try {
                e.currentTarget.currentTime = liveSeekRef.current;
              } catch {
                /* повторная попытка — в rAF-цикле отрисовки */
              }
            }
          }}
        />
        {mode === 'scrub' && (frameLoading || frameError) && (
          <div
            className="absolute z-10 flex items-center justify-center bg-black/50 text-xs"
            style={{ left: frameX, top: frameY, width: frameW, height: frameH }}
          >
            {frameLoading ? (
              <span className="text-gray-400">{t('player.frame')}</span>
            ) : (
              <span className="text-bad">
                {frameError}{' '}
                <button
                  className="ml-2 rounded border border-edge px-2 py-0.5"
                  onClick={() => setRetryTick((v) => v + 1)}
                >
                  {t('player.retry')}
                </button>
              </span>
            )}
          </div>
        )}
          {viewport.w > 0 && (
            <canvas
              ref={canvasRef}
              role="img"
              aria-label={t('panel.preview')}
              style={{
                position: 'absolute',
                inset: 0,
                width: viewport.w,
                height: viewport.h,
                pointerEvents: mode === 'play' ? 'none' : 'auto',
              }}
              className={`z-20 ${dragRef.current?.kind === 'pan' ? 'cursor-grabbing' : 'cursor-crosshair'}`}
              onPointerDown={onPointerDown}
              onPointerMove={onPointerMove}
              onPointerUp={onPointerUp}
              onPointerCancel={onPointerUp}
            />
          )}
          {mode === 'scrub' && subMove && (
            <SubMoveHandle frame={{ x: frameX, y: frameY, w: frameW, h: frameH }} />
          )}
      </div>
    </div>
  );
}
