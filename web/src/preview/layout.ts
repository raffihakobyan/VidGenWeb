// Зеркало layout-математики бэкенда (internal/preview/graph.go):
// рамка клипа в пикселях проекта. Формулы обязаны совпадать —
// здесь рисуются рамка выделения и ручки манипуляций.
import type { Clip } from '../api/types';

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

function rat(s: string, def: number): number {
  const parts = s.split('/');
  if (parts.length !== 2) return def;
  const a = Number(parts[0]);
  const b = Number(parts[1]);
  if (!Number.isFinite(a) || !Number.isFinite(b) || b === 0) return def;
  return a / b;
}

export function clipRect(
  clip: Clip,
  srcW: number,
  srcH: number,
  projW: number,
  projH: number,
): Rect {
  const t = clip.transform;
  const k = rat(t.scale || '1/1', 1) || 1;
  const offx = rat(t.offset?.[0] || '0/1', 0);
  const offy = rat(t.offset?.[1] || '0/1', 0);
  const ax = (t.anchor?.[0] ?? 1) / 2;
  const ay = (t.anchor?.[1] ?? 1) / 2;
  const fit = t.fit || 'auto';

  let fw = projW;
  let fh = projH;
  if (fit === 'original') {
    fw = srcW;
    fh = srcH;
  }
  const w = fw * k;
  const h = fh * k;
  if (fit === 'original') {
    return {
      x: (projW - w) * ax + offx * projW,
      y: (projH - h) * ay + offy * projH,
      w,
      h,
    };
  }
  return {
    x: (projW - w) / 2 + offx * projW,
    y: (projH - h) / 2 + offy * projH,
    w,
    h,
  };
}

/** Float в рациональное "a/1000" для команд setTransform. */
export function toRat(f: number): string {
  return `${Math.round(f * 1000)}/1000`;
}
