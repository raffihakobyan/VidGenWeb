// Состояние вида и курсора (§1: состояние проекта живёт на бэкенде,
// фронт держит только вид и курсор).
import { create } from 'zustand';

export interface RationalTime {
  ticks: number;
  timescale: number;
}

interface ViewState {
  cursor: RationalTime;
  selection: string[];
  trackSelection: string[];
  zoom: number;
  /** Выбранное слово реплики — для правки с клавиатуры. */
  wordSel: { clipId: string; index: number } | null;
  /** В превью показана ручка положения субтитров. */
  subMove: boolean;
  setWordSel: (w: { clipId: string; index: number } | null) => void;
  setSubMove: (on: boolean) => void;
  setCursor: (c: RationalTime) => void;
  setSelection: (ids: string[]) => void;
  setTrackSelection: (ids: string[]) => void;
  setZoom: (z: number) => void;
}

export const useView = create<ViewState>((set) => ({
  cursor: { ticks: 0, timescale: 60000 },
  selection: [],
  trackSelection: [],
  zoom: 1,
  wordSel: null,
  subMove: false,
  setWordSel: (wordSel) => set({ wordSel }),
  setSubMove: (subMove) => set({ subMove }),
  setCursor: (cursor) => set({ cursor }),
  // Выделение клипа или дорожки — работа на таймлайне: выбор слова снимается,
  // иначе стрелки и Delete уходили бы слову, а не курсору и клипу.
  setSelection: (selection) => set({ selection, wordSel: null }),
  setTrackSelection: (trackSelection) => set({ trackSelection, wordSel: null }),
  setZoom: (zoom) => set({ zoom }),
}));
