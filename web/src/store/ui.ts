// UI-состояние: тосты ошибок (§18: словами + действие) и палитра.
import { create } from 'zustand';

export interface Toast {
  id: number;
  message: string;
  action?: string;
  details?: string;
}

/** Точка вставки из контекстного меню таймлайна. */
export interface InsertPoint {
  seqId: string;
  trackId: string;
  ticks: number;
}

export interface TextPrompt {
  kind: 'text' | 'sub' | 'voice';
  point: InsertPoint;
  /** Счётчик открытий — сбросить локальный стейт формы. */
  nonce: number;
}

export interface ImageInsert {
  projectId: string;
  seqId: string;
  trackId: string;
  atTicks: number;
}

/** Что распознавать: ассет и его клипы на таймлайне (базовые тики). */
export interface TranscribeTarget {
  assetId: string;
  /** Пусто — ассета на таймлайне нет: реплики встают от нуля. */
  clips: { startTicks: number; durTicks: number; sourceInTicks: number; speed: string }[];
}

export interface SttPrompt {
  targets: TranscribeTarget[];
  seqId?: string;
  /** Счётчик открытий — сбросить локальный стейт формы. */
  nonce: number;
}

export type LeftTab = 'lib' | 'subs' | 'search';

interface UIState {
  toasts: Toast[];
  paletteOpen: boolean;
  keysOpen: boolean;
  helpTopic: string | null;
  diagOpen: boolean;
  provOpen: boolean;
  /** Вкладка левой колонки. */
  leftTab: LeftTab;
  expOpen: boolean;
  newProjOpen: boolean;
  imgOpen: boolean;
  pipeOpen: boolean;
  imgInsert: ImageInsert | null;
  textPrompt: TextPrompt | null;
  sttPrompt: SttPrompt | null;
  pushToast: (t: Omit<Toast, 'id'>) => void;
  dismissToast: (id: number) => void;
  setPalette: (open: boolean) => void;
  setKeys: (open: boolean) => void;
  setHelp: (topic: string | null) => void;
  setDiag: (open: boolean) => void;
  setProv: (open: boolean) => void;
  setLeftTab: (tab: LeftTab) => void;
  setExp: (open: boolean) => void;
  setNewProj: (open: boolean) => void;
  setImg: (open: boolean) => void;
  setPipe: (open: boolean) => void;
  setImgInsert: (v: ImageInsert | null) => void;
  setTextPrompt: (v: TextPrompt | null) => void;
  setSttPrompt: (v: SttPrompt | null) => void;
}

let nextId = 1;

export const useUI = create<UIState>((set) => ({
  toasts: [],
  paletteOpen: false,
  keysOpen: false,
  helpTopic: null,
  diagOpen: false,
  provOpen: false,
  leftTab: 'lib',
  expOpen: false,
  newProjOpen: false,
  imgOpen: false,
  pipeOpen: false,
  imgInsert: null,
  textPrompt: null,
  sttPrompt: null,
  pushToast: (t) =>
    set((s) => ({ toasts: [...s.toasts.slice(-4), { ...t, id: nextId++ }] })),
  dismissToast: (id) => set((s) => ({ toasts: s.toasts.filter((x) => x.id !== id) })),
  setPalette: (paletteOpen) => set({ paletteOpen }),
  setKeys: (keysOpen) => set({ keysOpen }),
  setHelp: (helpTopic) => set({ helpTopic }),
  setDiag: (diagOpen) => set({ diagOpen }),
  setProv: (provOpen) => set({ provOpen }),
  setLeftTab: (leftTab) => set({ leftTab }),
  setExp: (expOpen) => set({ expOpen }),
  setNewProj: (newProjOpen) => set({ newProjOpen }),
  setImg: (imgOpen) => set({ imgOpen }),
  setPipe: (pipeOpen) => set({ pipeOpen }),
  setImgInsert: (imgInsert) => set({ imgInsert }),
  setTextPrompt: (textPrompt) => set({ textPrompt }),
  setSttPrompt: (sttPrompt) => set({ sttPrompt }),
}));
