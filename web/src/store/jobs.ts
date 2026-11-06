// Очередь задач: REST-список + WS-события (§12).
import { create } from 'zustand';
import { api } from '../api/client';
import { JobsSocket, type JobEvent, type StreamState } from '../api/jobsSocket';

export interface Job {
  id: string;
  kind: string;
  state: string;
  params: string;
  progress: number;
  message: string;
  cost: number;
  result?: string;
  createdAt: string;
  updatedAt: string;
  startedAt?: string;
  finishedAt?: string;
}

interface JobsState {
  jobs: Job[];
  stream: StreamState;
  lastEvent: JobEvent | null;
  loading: boolean;
  error: string;
  refresh: () => Promise<void>;
  connectStream: () => void;
}

let socket: JobsSocket | null = null;
let refreshTimer: ReturnType<typeof setTimeout> | null = null;

function isEnd(state: string): boolean {
  return state === 'done' || state === 'failed' || state === 'cancelled';
}

export const useJobs = create<JobsState>((set, get) => ({
  jobs: [],
  stream: 'closed',
  lastEvent: null,
  loading: false,
  error: '',
  refresh: async () => {
    set({ loading: true, error: '' });
    try {
      const data = await api<{ items: Job[]; total: number }>('/api/v1/jobs');
      set({ jobs: data.items, loading: false });
    } catch (e) {
      set({ loading: false, error: (e as Error).message });
    }
  },
  connectStream: () => {
    if (socket) return;
    socket = new JobsSocket();
    socket.onState = (stream) => set({ stream });
    socket.onEvent = (ev) => {
      set({ lastEvent: ev });
      if (ev.jobId) {
        // Прогресс по задаче — обновить строку локально. Финал и задача,
        // которой в списке ещё нет (поставлена не этой вкладкой), — перечитать
        // список: результат, стоимость и время живут только на сервере.
        if (isEnd(ev.state) || !get().jobs.some((j) => j.id === ev.jobId)) {
          if (refreshTimer) clearTimeout(refreshTimer);
          refreshTimer = setTimeout(() => void get().refresh(), 250);
        }
        set((s) => ({
          jobs: s.jobs.map((j) =>
            j.id === ev.jobId
              ? { ...j, progress: ev.progress ?? j.progress, message: ev.message ?? j.message, state: ev.state }
              : j,
          ),
        }));
      }
    };
    socket.connect();
  },
}));
