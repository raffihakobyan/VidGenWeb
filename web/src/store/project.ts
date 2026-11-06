// Проект: список, открытие, кэш документа. Правки — только командами
// POST /api/v1/projects/{id}/commands (одна команда = одна undo-единица).
import { create } from 'zustand';
import { api, APIException } from '../api/client';
import { clipsOf, type Document } from '../api/types';
import { t } from '../i18n';
import { useUI } from './ui';

export interface ProjectListItem {
  id: string;
  name: string;
  dir: string;
  width: number;
  height: number;
  updatedAt: string;
}

interface ProjectState {
  list: ProjectListItem[];
  projectId: string | null;
  doc: Document | null;
  loading: boolean;
  refreshList: () => Promise<void>;
  /** true — проект создан и открыт. */
  create: (name: string, width: number, height: number, fps: number) => Promise<boolean>;
  open: (id: string) => Promise<void>;
  /** Удаляет проект с диска и открывает соседний (если есть). */
  remove: (id: string) => Promise<void>;
  sendCommand: (name: string, args?: Record<string, unknown>) => Promise<boolean>;
  undo: () => Promise<void>;
  redo: () => Promise<void>;
}

function reportError(e: unknown): void {
  if (e instanceof APIException) {
    useUI.getState().pushToast({ message: e.message, action: e.action, details: e.details });
  } else {
    useUI.getState().pushToast({ message: (e as Error).message });
  }
}

export const useProject = create<ProjectState>((set, get) => ({
  list: [],
  projectId: null,
  doc: null,
  loading: false,
  refreshList: async () => {
    try {
      const data = await api<{ items: ProjectListItem[] }>('/api/v1/projects');
      set({ list: data.items });
    } catch (e) {
      reportError(e);
    }
  },
  create: async (name, width, height, fps) => {
    set({ loading: true });
    try {
      const doc = await api<Document>('/api/v1/projects', {
        method: 'POST',
        body: JSON.stringify({ name, width, height, fps }),
      });
      set({ doc, projectId: doc.project.id, loading: false });
      // Запомнить: после перезагрузки страницы откроется он, а не прежний.
      localStorage.setItem('vidgen_project', doc.project.id);
      await get().refreshList();
      return true;
    } catch (e) {
      set({ loading: false });
      reportError(e);
      return false;
    }
  },
  open: async (id) => {
    set({ loading: true });
    try {
      const doc = await api<Document>(`/api/v1/projects/${id}/document`);
      set({ doc, projectId: id, loading: false });
      // Проект создан не этой вкладкой (конвейер) — его ещё нет в списке.
      if (!get().list.some((p) => p.id === id)) void get().refreshList();
    } catch (e) {
      set({ loading: false });
      reportError(e);
    }
  },
  remove: async (id) => {
    try {
      await api(`/api/v1/projects/${id}`, { method: 'DELETE' });
    } catch (e) {
      reportError(e);
      return;
    }
    await get().refreshList();
    if (get().projectId !== id) return;
    const next = get().list[0];
    if (next) {
      localStorage.setItem('vidgen_project', next.id);
      await get().open(next.id);
    } else {
      localStorage.removeItem('vidgen_project');
      set({ doc: null, projectId: null });
    }
  },
  sendCommand: async (name, args) => {
    const { projectId } = get();
    if (!projectId) {
      reportError(new Error(t('err.noProject')));
      return false;
    }
    try {
      const doc = await api<Document>(`/api/v1/projects/${projectId}/commands`, {
        method: 'POST',
        body: JSON.stringify({ name, args: args ?? {} }),
      });
      set({ doc });
      return true;
    } catch (e) {
      reportError(e);
      return false;
    }
  },
  undo: async () => {
    const { projectId } = get();
    if (!projectId) return;
    try {
      const doc = await api<Document>(`/api/v1/projects/${projectId}/undo`, { method: 'POST' });
      set({ doc });
    } catch (e) {
      reportError(e);
    }
  },
  redo: async () => {
    const { projectId } = get();
    if (!projectId) return;
    try {
      const doc = await api<Document>(`/api/v1/projects/${projectId}/redo`, { method: 'POST' });
      set({ doc });
    } catch (e) {
      reportError(e);
    }
  },
}));

/** Поиск клипа в документе: {seqId, trackId, clip} или null. */
export function findClipInDoc(
  doc: Document | null,
  clipId: string,
): { seqId: string; trackId: string; clip: import('../api/types').Clip } | null {
  if (!doc) return null;
  for (const seq of doc.sequences) {
    for (const tr of seq.tracks) {
      for (const c of clipsOf(tr)) {
        if (c.id === clipId) return { seqId: seq.id, trackId: tr.id, clip: c };
      }
    }
  }
  return null;
}
