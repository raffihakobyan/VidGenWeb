// Панель задач (§12): название, объект, прогресс, время, стоимость и
// действия «отменить / повторить / лог и результат».
import { useEffect, useState } from 'react';
import { api, downloadExport } from '../api/client';
import { useT, type MsgKey } from '../i18n';
import { useJobs, type Job } from '../store/jobs';
import { useLibrary } from '../store/library';
import { useUI } from '../store/ui';

const JOB_STATE: Record<string, MsgKey> = {
  queued: 'pipe.stPending',
  running: 'pipe.stRunning',
  paused: 'job.paused',
  done: 'pipe.stDone',
  failed: 'pipe.stFailed',
  cancelled: 'job.cancelled',
  interrupted: 'job.interrupted',
};

const JOB_KIND: Record<string, MsgKey> = {
  'media.import': 'job.kind.import',
  'media.proxy': 'job.kind.proxy',
  'preview.render': 'job.kind.preview',
  'audio.transcribe': 'job.kind.transcribe',
  'speech.voiceover': 'job.kind.voiceover',
  'image.generate': 'job.kind.image',
  export: 'job.kind.export',
  'pipeline.auto': 'job.kind.pipeline',
  'pipeline.step': 'job.kind.pipeStep',
  'pipeline.batch': 'job.kind.pipeBatch',
  'source.search': 'job.kind.search',
  'source.fetch': 'job.kind.fetch',
  'link.insert': 'job.kind.link',
};

const STATE_COLOR: Record<string, string> = {
  running: 'text-accent',
  done: 'text-ok',
  failed: 'text-bad',
  cancelled: 'text-gray-500',
  interrupted: 'text-warn',
};

function isActive(state: string): boolean {
  return state === 'queued' || state === 'running' || state === 'paused';
}

function canRetry(state: string): boolean {
  return state === 'failed' || state === 'cancelled' || state === 'interrupted';
}

/** Объект задачи из её параметров: файл, запрос, текст — что узнаваемо. */
function subject(job: Job): string {
  try {
    const p = JSON.parse(job.params || '{}') as Record<string, unknown>;
    const pick = p.path ?? p.prompt ?? p.text ?? p.query ?? p.topic ?? p.url ?? p.preset;
    if (typeof pick !== 'string' || !pick) return '';
    const s = typeof p.path === 'string' ? (pick.split(/[\\/]/).pop() ?? pick) : pick;
    return s.length > 60 ? `${s.slice(0, 57)}…` : s;
  } catch {
    return '';
  }
}

interface Attempt {
  recordName?: string;
  model?: string;
  ok?: boolean;
  error?: string;
}

interface JobResult {
  path?: string;
  assetId?: string;
  trail?: Attempt[];
}

function resultOf(job: Job): JobResult {
  try {
    const r = JSON.parse(job.result || '{}') as JobResult;
    return r && typeof r === 'object' ? r : {};
  } catch {
    return {};
  }
}

/** Кем сделано: сработавшая запись провайдера и модель; в подсказке — весь путь с отказами. */
function madeBy(trail: Attempt[] | undefined): { label: string; title: string } | null {
  if (!Array.isArray(trail) || trail.length === 0) return null;
  const name = (a: Attempt) => [a.recordName, a.model].filter(Boolean).join(' · ');
  const last = [...trail].reverse().find((a) => a.ok) ?? trail[trail.length - 1];
  const label = name(last);
  if (!label) return null;
  const seen = new Set<string>();
  const lines: string[] = [];
  for (const a of trail) {
    const line = `${name(a)}${a.ok ? '' : ` — ${a.error || '✕'}`}`;
    if (!seen.has(line)) {
      seen.add(line);
      lines.push(line);
    }
  }
  return { label, title: lines.join('\n') };
}

/** Длительность работы; идущая считается до «сейчас». */
function elapsed(job: Job, t: ReturnType<typeof useT>): string {
  const from = Date.parse(job.startedAt ?? job.createdAt);
  const to = job.finishedAt ? Date.parse(job.finishedAt) : isActive(job.state) ? Date.now() : Date.parse(job.updatedAt);
  if (!Number.isFinite(from) || !Number.isFinite(to) || to < from) return '';
  const sec = Math.round((to - from) / 1000);
  return sec < 60 ? t('tasks.sec', { n: sec }) : `${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, '0')}`;
}

function Row({ job }: { job: Job }) {
  const t = useT();
  const refresh = useJobs((s) => s.refresh);
  const pushToast = useUI((s) => s.pushToast);
  const [busy, setBusy] = useState(false);
  const [log, setLog] = useState<string | null>(null);

  const act = (path: string, method: string) => {
    setBusy(true);
    api(path, { method })
      .catch((e: Error) => pushToast({ message: e.message }))
      .finally(() => {
        setBusy(false);
        void refresh();
      });
  };
  const toggleLog = () => {
    if (log !== null) {
      setLog(null);
      return;
    }
    api<{ log: string }>(`/api/v1/jobs/${job.id}/log`)
      .then((d) => setLog(d.log || t('tasks.logEmpty')))
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  const stateLabel = JOB_STATE[job.state] ? t(JOB_STATE[job.state]) : job.state;
  // «готово · готово» — шум: сообщение показываем, только если оно что-то добавляет.
  const message = job.message && job.message !== stateLabel && job.message !== job.kind ? job.message : '';
  const sub = subject(job);
  const res = job.state === 'done' ? resultOf(job) : {};
  const by = madeBy(resultOf(job).trail);
  const download = (path: string) => {
    setBusy(true);
    downloadExport(path)
      .catch((e: Error) => pushToast({ message: e.message === 'not_found' ? t('exp.fileGone') : e.message }))
      .finally(() => setBusy(false));
  };
  const showAsset = (id: string) => {
    const lib = useLibrary.getState();
    const reveal = () => {
      useUI.getState().setLeftTab('lib');
      useLibrary.getState().setSelected(id);
    };
    if (lib.items.some((a) => a.id === id)) {
      reveal();
      return;
    }
    // Файла нет в показанном списке (поиск или он ещё не подгружен) — показываем всё.
    lib.setQuery('');
    void lib.refresh().then(() => {
      if (useLibrary.getState().items.some((a) => a.id === id)) reveal();
      else pushToast({ message: t('tasks.assetGone') });
    });
  };
  const btn = 'shrink-0 rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent disabled:opacity-40';

  return (
    <li className="rounded border border-edge bg-panel2 px-2 py-1">
      <div className="flex items-center gap-2">
        <span className="shrink-0 text-xs text-accent" title={job.kind}>
          {JOB_KIND[job.kind] ? t(JOB_KIND[job.kind]) : job.kind}
        </span>
        {sub && <span className="max-w-64 shrink truncate text-xs text-gray-400" title={sub}>{sub}</span>}
        <span className={`shrink-0 text-xs ${STATE_COLOR[job.state] ?? 'text-gray-400'}`}>
          {stateLabel}
          {job.state === 'running' && job.progress > 0 ? ` ${Math.round(job.progress * 100)}%` : ''}
        </span>
        <span
          className={`min-w-0 flex-1 truncate text-xs ${job.state === 'failed' ? 'text-bad' : ''}`}
          title={message}
        >
          {message}
        </span>
        {by && (
          <span className="max-w-40 shrink-0 truncate text-[11px] text-gray-500" title={by.title}>
            {by.label}
          </span>
        )}
        <span className="shrink-0 font-mono text-[11px] text-gray-500">{elapsed(job, t)}</span>
        {job.cost > 0 && <span className="shrink-0 font-mono text-xs">${job.cost.toFixed(4)}</span>}
        {isActive(job.state) && (
          <button disabled={busy} onClick={() => act(`/api/v1/jobs/${job.id}`, 'DELETE')} className={btn}>
            {t('tasks.cancel')}
          </button>
        )}
        {canRetry(job.state) && (
          <button disabled={busy} onClick={() => act(`/api/v1/jobs/${job.id}/retry`, 'POST')} className={btn}>
            {t('tasks.retry')}
          </button>
        )}
        {job.kind === 'export' && res.path && (
          <button disabled={busy} onClick={() => download(res.path!)} title={res.path} className={btn}>
            {t('exp.download')}
          </button>
        )}
        {res.assetId && (
          <button onClick={() => showAsset(res.assetId!)} className={btn}>
            {t('tasks.showAsset')}
          </button>
        )}
        <button onClick={toggleLog} aria-expanded={log !== null} className={btn}>
          {t('tasks.log')}
        </button>
      </div>
      {job.state === 'running' && (
        <div className="mt-1 h-0.5 overflow-hidden rounded bg-edge">
          <div className="h-full bg-accent" style={{ width: `${Math.round(Math.min(1, job.progress) * 100)}%` }} />
        </div>
      )}
      {log !== null && (
        <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] text-gray-400">
          {log}
          {job.result ? `\n${t('tasks.result')}: ${job.result}` : ''}
        </pre>
      )}
    </li>
  );
}

export function TasksPanel() {
  const t = useT();
  const jobs = useJobs((s) => s.jobs);
  const loading = useJobs((s) => s.loading);
  const error = useJobs((s) => s.error);
  const refresh = useJobs((s) => s.refresh);
  // Время идущих задач считается при отрисовке: раз в секунду перерисовываем,
  // пока есть хоть одна, иначе счётчик стоял бы между событиями прогресса.
  const [, setTick] = useState(0);
  const anyActive = jobs.some((j) => isActive(j.state));
  useEffect(() => {
    if (!anyActive) return;
    const id = setInterval(() => setTick((n) => n + 1), 1000);
    return () => clearInterval(id);
  }, [anyActive]);

  return (
    <section className="flex h-full flex-col border-t border-edge bg-panel">
      <div className="flex items-center gap-2 px-3 py-1.5">
        <h2 className="text-xs font-semibold uppercase tracking-wide text-gray-400">
          {t('panel.tasks')}
        </h2>
        <span className="flex-1" />
        <button
          onClick={() => void refresh()}
          className="rounded border border-edge bg-panel2 px-2 py-0.5 text-xs hover:border-accent"
        >
          {t('tasks.refresh')}
        </button>
      </div>
      <div className="flex-1 overflow-auto px-3 pb-2">
        {/* «…» только на пустом списке: обновление не должно дёргать строки. */}
        {loading && jobs.length === 0 && <p className="text-gray-500">…</p>}
        {error && <p className="text-bad">{error}</p>}
        {!loading && !error && jobs.length === 0 && (
          <p className="text-gray-500">{t('tasks.empty')}</p>
        )}
        <ul className="space-y-1">
          {jobs.map((j) => (
            <Row key={j.id} job={j} />
          ))}
        </ul>
      </div>
    </section>
  );
}
