// Библиотека: поиск, импорт (задачей), теги, удаление, перепривязка.
import { create } from 'zustand';
import { api, APIException } from '../api/client';
import type { Asset } from '../api/types';
import { useJobs } from './jobs';
import { useUI } from './ui';

interface LibraryState {
  items: Asset[];
  total: number;
  query: string;
  loading: boolean;
  error: string;
  selectedId: string | null;
  refresh: () => Promise<void>;
  setQuery: (q: string) => void;
  setSelected: (id: string | null) => void;
  importPath: (path: string) => Promise<void>;
  remove: (id: string) => Promise<void>;
  relink: (id: string, path: string, force?: boolean) => Promise<boolean>;
}

/** Сколько файлов библиотеки грузим за раз (остаток виден по счётчику). */
export const LIBRARY_PAGE = 500;

function reportError(e: unknown): void {
  if (e instanceof APIException) {
    useUI.getState().pushToast({ message: e.message, action: e.action, details: e.details });
  } else {
    useUI.getState().pushToast({ message: (e as Error).message });
  }
}

export const useLibrary = create<LibraryState>((set, get) => ({
  items: [],
  total: 0,
  query: '',
  loading: false,
  error: '',
  selectedId: null,
  refresh: async () => {
    set({ loading: true, error: '' });
    try {
      const q = get().query.trim();
      const data = await api<{ items: Asset[]; total: number }>(
        `/api/v1/library?limit=${LIBRARY_PAGE}${q ? `&q=${encodeURIComponent(q)}` : ''}`,
      );
      set({ items: data.items, total: data.total, loading: false });
    } catch (e) {
      set({ loading: false, error: (e as Error).message });
    }
  },
  setQuery: (query) => set({ query }),
  setSelected: (selectedId) => set({ selectedId }),
  importPath: async (path) => {
    try {
      await api('/api/v1/library', {
        method: 'POST',
        body: JSON.stringify({ path }),
      });
      await useJobs.getState().refresh();
    } catch (e) {
      reportError(e);
    }
  },
  remove: async (id) => {
    try {
      await api(`/api/v1/library/${id}`, { method: 'DELETE' });
      if (get().selectedId === id) set({ selectedId: null });
      await get().refresh();
    } catch (e) {
      reportError(e);
    }
  },
  relink: async (id, path, force) => {
    try {
      await api(`/api/v1/library/${id}/relink`, {
        method: 'POST',
        body: JSON.stringify({ path, force: force ?? false }),
      });
      await get().refresh();
      return true;
    } catch (e) {
      reportError(e);
      return false;
    }
  },
}));
