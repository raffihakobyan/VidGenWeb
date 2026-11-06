// Размеры панелей: все границы тянутся мышью, запоминаются локально.
import { create } from 'zustand';

const KEY = 'vidgen_layout';

const DEF = { leftW: 256, rightW: 288, timelineH: 288, tasksH: 128 };
type Dims = typeof DEF;
export type DimKey = keyof Dims;

const LIMITS: Record<DimKey, [number, number]> = {
  leftW: [180, 560],
  rightW: [200, 560],
  timelineH: [140, 640],
  tasksH: [64, 480],
};

function clampAll(v: Dims): Dims {
  const out = { ...v };
  (Object.keys(DEF) as DimKey[]).forEach((k) => {
    const [lo, hi] = LIMITS[k];
    out[k] = Math.min(hi, Math.max(lo, v[k]));
  });
  return out;
}

function dimsOf(s: LayoutState): Dims {
  return { leftW: s.leftW, rightW: s.rightW, timelineH: s.timelineH, tasksH: s.tasksH };
}

function load(): Dims {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return { ...DEF };
    const p = JSON.parse(raw) as Partial<Record<DimKey, unknown>>;
    const v = { ...DEF };
    (Object.keys(DEF) as DimKey[]).forEach((k) => {
      const n = Number(p[k]);
      if (Number.isFinite(n)) v[k] = n;
    });
    return clampAll(v);
  } catch {
    return { ...DEF };
  }
}

interface LayoutState extends Dims {
  set: (patch: Partial<Dims>) => void;
  reset: (k: DimKey) => void;
}

export const useLayout = create<LayoutState>((set) => ({
  ...load(),
  set: (patch) =>
    set((s) => {
      const dims = clampAll({ ...dimsOf(s), ...patch });
      try {
        localStorage.setItem(KEY, JSON.stringify(dims));
      } catch {
        /* приватный режим — молча */
      }
      return dims;
    }),
  reset: (k) =>
    set((s) => {
      const dims = { ...dimsOf(s), [k]: DEF[k] };
      try {
        localStorage.setItem(KEY, JSON.stringify(dims));
      } catch {
        /* приватный режим — молча */
      }
      return dims;
    }),
}));
