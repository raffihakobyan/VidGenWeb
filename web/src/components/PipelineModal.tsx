// Мастер конвейера: Авто / Пошагово / Пакет / История (§11).
// Гибко: скипы шагов, модели на шаг, правки, варианты, кэш.
// Понятно: каждый шаг показывает вход/выход/цену/статус словами.
import { useCallback, useEffect, useState } from 'react';
import { api, fileUrl } from '../api/client';
import { langNames, useT, type Lang, type MsgKey } from '../i18n';
import { useProject } from '../store/project';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';

const ORDER = ['script', 'factcheck', 'scenes', 'voiceover', 'prompts', 'images', 'music', 'assembly'];

const STEP_TITLE: Record<string, MsgKey> = {
  script: 'pipe.sScript',
  factcheck: 'pipe.sFact',
  scenes: 'pipe.sScenes',
  voiceover: 'pipe.sVoice',
  prompts: 'pipe.sPrompts',
  images: 'pipe.sImages',
  music: 'pipe.sMusic',
  assembly: 'pipe.sAssembly',
};

const STEP_DESC: Record<string, MsgKey> = {
  script: 'pipe.dScript',
  factcheck: 'pipe.dFact',
  scenes: 'pipe.dScenes',
  voiceover: 'pipe.dVoice',
  prompts: 'pipe.dPrompts',
  images: 'pipe.dImages',
  music: 'pipe.dMusic',
  assembly: 'pipe.dAssembly',
};

const STATE_KEY: Record<string, MsgKey> = {
  pending: 'pipe.stPending',
  running: 'pipe.stRunning',
  done: 'pipe.stDone',
  failed: 'pipe.stFailed',
  skipped: 'pipe.stSkipped',
  awaiting: 'pipe.stAwaiting',
  cached: 'pipe.stCached',
};

const STATE_COLOR: Record<string, string> = {
  pending: 'text-gray-500',
  running: 'text-warn animate-pulse',
  done: 'text-ok',
  failed: 'text-bad',
  skipped: 'text-gray-500',
  awaiting: 'text-accent',
  cached: 'text-accent',
};

interface StepRow {
  stepId: string;
  state: string;
  output?: Record<string, unknown>;
  cost?: number;
  error?: string;
}

interface RunData {
  run: {
    id: string;
    mode: string;
    state: string;
    params: Record<string, unknown>;
    result?: Record<string, unknown>;
  };
  steps: StepRow[];
}

interface Params {
  topic: string;
  lang: string;
  aspect: string;
  voice: string;
  durationSec: number;
  stylePrompt: string;
  transition: string;
  kenburns: boolean;
  textModel: string;
  voiceModel: string;
  imageModel: string;
  variants: number;
  musicTags: string;
  skip: Record<string, boolean>;
}

const defaultParams = (): Params => ({
  topic: '',
  lang: 'hy',
  aspect: '9:16',
  voice: '',
  durationSec: 60,
  stylePrompt: '',
  transition: 'dissolve',
  kenburns: true,
  textModel: '',
  voiceModel: '',
  imageModel: '',
  variants: 1,
  musicTags: 'music',
  skip: {},
});

function ParamsForm({ p, set }: { p: Params; set: (p: Params) => void }) {
  const t = useT();
  const inp =
    'w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none focus:border-accent';
  const setF = (patch: Partial<Params>) => set({ ...p, ...patch });
  return (
    <div className="space-y-2">
      <label className="block text-xs text-gray-500">
        {t('pipe.topic')}
        <input value={p.topic} onChange={(e) => setF({ topic: e.target.value })} placeholder={t('pipe.topicPh')} className={inp} />
      </label>
      <div className="grid grid-cols-4 gap-2">
        <label className="text-xs text-gray-500">
          {t('pipe.lang')}
          <select value={p.lang} onChange={(e) => setF({ lang: e.target.value })} className={inp}>
            {(Object.keys(langNames) as Lang[]).map((l) => (
              <option key={l} value={l}>{langNames[l]}</option>
            ))}
          </select>
        </label>
        <label className="text-xs text-gray-500">
          {t('pipe.aspect')}
          <select value={p.aspect} onChange={(e) => setF({ aspect: e.target.value })} className={inp}>
            <option value="9:16">9:16</option>
            <option value="16:9">16:9</option>
          </select>
        </label>
        <label className="text-xs text-gray-500">
          {t('pipe.duration')}
          <input type="number" value={p.durationSec} onChange={(e) => setF({ durationSec: Number(e.target.value) })} className={inp} />
        </label>
        <label className="text-xs text-gray-500">
          {t('pipe.variants')}
          <input type="number" min={1} max={4} value={p.variants} onChange={(e) => setF({ variants: Number(e.target.value) })} className={inp} />
        </label>
      </div>
      <div className="grid grid-cols-2 gap-2">
        <label className="text-xs text-gray-500">
          {t('pipe.voice')}
          <input value={p.voice} onChange={(e) => setF({ voice: e.target.value })} placeholder="…" className={inp} />
        </label>
        <label className="text-xs text-gray-500">
          {t('pipe.musicTags')}
          <input value={p.musicTags} onChange={(e) => setF({ musicTags: e.target.value })} className={inp} />
        </label>
      </div>
      <label className="block text-xs text-gray-500">
        {t('pipe.style')}
        <input value={p.stylePrompt} onChange={(e) => setF({ stylePrompt: e.target.value })} placeholder={t('pipe.stylePh')} className={inp} />
      </label>
      <div className="grid grid-cols-3 gap-2">
        <label className="text-xs text-gray-500">
          {t('pipe.modelText')}
          <input value={p.textModel} onChange={(e) => setF({ textModel: e.target.value })} placeholder="…" className={`${inp} font-mono`} />
        </label>
        <label className="text-xs text-gray-500">
          {t('pipe.modelVoice')}
          <input value={p.voiceModel} onChange={(e) => setF({ voiceModel: e.target.value })} placeholder="…" className={`${inp} font-mono`} />
        </label>
        <label className="text-xs text-gray-500">
          {t('pipe.modelImage')}
          <input value={p.imageModel} onChange={(e) => setF({ imageModel: e.target.value })} placeholder="…" className={`${inp} font-mono`} />
        </label>
      </div>
      <div className="flex items-center gap-3 text-xs">
        <label className="flex items-center gap-1">
          {t('pipe.transition')}
          <select value={p.transition} onChange={(e) => setF({ transition: e.target.value })} className="rounded border border-edge bg-panel2 px-1 py-0.5">
            {['dissolve', 'fade', 'wipe', 'slide', 'push', 'zoom', 'blur'].map((x) => (
              <option key={x} value={x}>{x}</option>
            ))}
          </select>
        </label>
        <label className="flex items-center gap-1">
          <input type="checkbox" checked={p.kenburns} onChange={(e) => setF({ kenburns: e.target.checked })} />
          {t('pipe.kenburns')}
        </label>
      </div>
      <div>
        <p className="mb-1 text-xs text-gray-500">{t('pipe.stepsTitle')}</p>
        <div className="grid grid-cols-4 gap-1">
          {ORDER.map((sid) => (
            <label key={sid} title={t(STEP_DESC[sid])} className="flex items-center gap-1 rounded border border-edge px-1.5 py-1 text-xs">
              <input
                type="checkbox"
                checked={!p.skip[sid]}
                onChange={() => setF({ skip: { ...p.skip, [sid]: !p.skip[sid] } })}
              />
              {t(STEP_TITLE[sid])}
            </label>
          ))}
        </div>
      </div>
    </div>
  );
}

function toParams(p: Params): Record<string, unknown> {
  const steps: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(p.skip)) {
    if (v) steps[k] = { skip: true };
  }
  const out: Record<string, unknown> = {
    topic: p.topic,
    lang: p.lang,
    aspect: p.aspect,
    voice: p.voice || undefined,
    durationSec: p.durationSec,
    stylePrompt: p.stylePrompt || undefined,
    transition: p.transition,
    kenburns: p.kenburns,
    textModel: p.textModel || undefined,
    voiceModel: p.voiceModel || undefined,
    imageModel: p.imageModel || undefined,
    variants: p.variants,
    musicTags: p.musicTags || undefined,
  };
  if (Object.keys(steps).length) out.steps = steps;
  return out;
}

/** Превью вывода шага. */
function StepOutput({ stepId, output }: { stepId: string; output?: Record<string, unknown> }) {
  const t = useT();
  if (!output || Object.keys(output).filter((k) => !k.startsWith('_')).length === 0) {
    return <p className="text-xs text-gray-500">—</p>;
  }
  const str = (v: unknown) => (typeof v === 'string' ? v : '');
  if (stepId === 'script') {
    return (
      <div className="space-y-1 text-xs">
        <p className="font-semibold">{str(output.title)}</p>
        <p className="whitespace-pre-wrap text-gray-300">{str(output.script)}</p>
      </div>
    );
  }
  if (stepId === 'factcheck') {
    const claims = (output.claims as { verdict: string; text: string; fixed?: string; note?: string }[]) || [];
    return (
      <div className="space-y-1 text-xs">
        <p className="text-[11px] text-warn">{t('pipe.factHeuristic')}</p>
        {claims.map((c, i) => (
          <p key={i} className={c.verdict === 'ok' ? 'text-ok' : c.verdict === 'fixed' ? 'text-accent' : 'text-bad'}>
            [{c.verdict}] {c.text}
            {c.fixed ? ` → ${c.fixed}` : ''}
            {c.note ? ` (${c.note})` : ''}
          </p>
        ))}
        {claims.length === 0 && <p className="text-gray-500">—</p>}
      </div>
    );
  }
  if (stepId === 'scenes') {
    const scenes = (output.scenes as { id: string; visual: string; narration: string; durHint: number }[]) || [];
    return (
      <ul className="space-y-1.5 text-xs">
        {scenes.map((s) => (
          <li key={s.id} className="rounded border border-edge p-1.5">
            <p className="text-gray-500">{s.id} · {s.visual} · ~{Math.round(s.durHint)}{t('common.sec')}</p>
            <p className="text-gray-200">{s.narration}</p>
          </li>
        ))}
      </ul>
    );
  }
  if (stepId === 'voiceover') {
    const scenes = (output.scenes as { id: string; assetId: string; durSec: number; narration: string }[]) || [];
    return (
      <ul className="space-y-1.5 text-xs">
        {scenes.map((s) => (
          <li key={s.id} className="rounded border border-edge p-1.5">
            <p className="mb-1 text-gray-500">{s.id} · {s.durSec?.toFixed?.(1)}{t('common.sec')} · {s.narration?.slice(0, 60)}…</p>
            {s.assetId && <audio src={fileUrl(s.assetId, 'original')} controls className="h-8 w-full" />}
          </li>
        ))}
      </ul>
    );
  }
  if (stepId === 'prompts') {
    const scenes = (output.scenes as { id: string; prompt: string }[]) || [];
    return (
      <ul className="space-y-1 text-xs">
        {scenes.map((s) => (
          <li key={s.id}><span className="text-gray-500">{s.id}:</span> {s.prompt}</li>
        ))}
      </ul>
    );
  }
  if (stepId === 'images') {
    return <ImagesOutput output={output} />;
  }
  if (stepId === 'music') {
    const assetId = str(output.assetId);
    return <p className="text-xs">{assetId ? `♪ ${assetId.slice(0, 8)} (${str(output.source)})` : '—'}</p>;
  }
  if (stepId === 'assembly') {
    return (
      <p className="text-xs">
        {t('pipe.openProject')}: {str(output.projectId).slice(0, 8)} · {t('pipe.scenesCount')}: {String(output.scenes)} · {t('pipe.total')}: ${Number(output.cost || 0).toFixed(4)}
      </p>
    );
  }
  return <pre className="max-h-40 overflow-auto font-mono text-[11px] text-gray-400">{JSON.stringify(output, null, 1)}</pre>;
}

function RunView({ runId, stepMode, onOpenProject }: { runId: string; stepMode: boolean; onOpenProject: (pid: string) => void }) {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const [data, setData] = useState<RunData | null>(null);
  const [sel, setSel] = useState<string>('script');
  const [modelDraft, setModelDraft] = useState('');
  const [editing, setEditing] = useState(false);
  const [editText, setEditText] = useState('');
  const [loadErr, setLoadErr] = useState('');

  const refresh = useCallback(() => {
    api<RunData>(`/api/v1/pipeline/runs/${runId}`)
      .then((d) => {
        setData(d);
        setLoadErr('');
      })
      .catch((e: Error) => setLoadErr(e.message));
  }, [runId]);

  useEffect(() => {
    (window as unknown as { __pipeRun?: string }).__pipeRun = runId;
    void refresh();
    const id = setInterval(refresh, 2000);
    return () => clearInterval(id);
  }, [runId, refresh]);

  if (!data) return <p className="p-4 text-xs text-gray-500">…</p>;
  const { run, steps } = data;
  const cur = steps.find((s) => s.stepId === sel) ?? steps[0];
  const total = steps.reduce((n, s) => n + (s.cost || 0), 0);

  const act = (path: string, method: string, body?: unknown) =>
    api(path, { method, body: body === undefined ? undefined : JSON.stringify(body) })
      .then(() => void refresh())
      .catch((e: Error) => pushToast({ message: e.message }));

  const startEdit = () => {
    const o = cur?.output ?? {};
    if (cur?.stepId === 'script') setEditText(String(o.script || ''));
    else if (cur?.stepId === 'factcheck') setEditText(String(o.checked_script || ''));
    else if (cur?.stepId === 'prompts') {
      const scenes = (o.scenes as { id: string; prompt: string }[]) || [];
      setEditText(scenes.map((s) => `${s.id} :: ${s.prompt}`).join('\n'));
    } else if (cur?.stepId === 'scenes') {
      const scenes = (o.scenes as { id: string; narration: string }[]) || [];
      setEditText(scenes.map((s) => `${s.id} :: ${s.narration}`).join('\n'));
    } else setEditText(JSON.stringify(o, null, 1));
    setEditing(true);
  };

  const saveEdit = () => {
    const o = { ...(cur?.output ?? {}) };
    if (cur?.stepId === 'script') o.script = editText;
    else if (cur?.stepId === 'factcheck') o.checked_script = editText;
    else if (cur?.stepId === 'prompts' || cur?.stepId === 'scenes') {
      const field = cur.stepId === 'prompts' ? 'prompt' : 'narration';
      const scenes = ((o.scenes as { id: string }[]) || []).map((s) => ({ ...s }) as Record<string, unknown>);
      for (const line of editText.split('\n')) {
        const i = line.indexOf('::');
        if (i < 0) continue;
        const id = line.slice(0, i).trim();
        const val = line.slice(i + 2).trim();
        const sc = scenes.find((x) => x.id === id);
        if (sc) sc[field] = val;
      }
      o.scenes = scenes;
    } else {
      try {
        Object.assign(o, JSON.parse(editText) as Record<string, unknown>);
      } catch {
        pushToast({ message: t('pipe.badJson') });
        return;
      }
    }
    setEditing(false);
    void act(`/api/v1/pipeline/runs/${runId}/steps/${cur?.stepId}/output`, 'PUT', { output: o });
  };

  const nextPending = steps.find((s) => ['pending', 'failed'].includes(s.state))?.stepId;
  if (!data && loadErr) {
    // Прогон не прочитался — причина и повтор вместо вечного «…».
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs">
        <p className="text-bad">{loadErr}</p>
        <button onClick={() => void refresh()} className="rounded border border-edge px-3 py-1 hover:border-accent">
          {t('player.retry')}
        </button>
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 gap-3">
      <div className="w-52 shrink-0 space-y-1 overflow-y-auto">
        {steps.map((s) => (
          <button
            key={s.stepId}
            onClick={() => {
              // Правка принадлежит шагу, с которого начата: при переходе на
              // другой шаг «Сохранить» записал бы его текст в чужой вывод.
              if (s.stepId !== sel) setEditing(false);
              setSel(s.stepId);
            }}
            title={t(STEP_DESC[s.stepId])}
            className={`block w-full rounded border px-2 py-1.5 text-left ${sel === s.stepId ? 'border-accent bg-panel2' : 'border-edge'}`}
          >
            <span className="flex items-center gap-1.5 text-xs">
              <span className={STATE_COLOR[s.state] ?? ''}>●</span>
              {t(STEP_TITLE[s.stepId])}
            </span>
            <span className="text-[11px] text-gray-500">
              {t(STATE_KEY[s.state] ?? 'pipe.stPending')}
              {s.state === 'cached' ? ` · ${t('pipe.cached')}` : ''}
              {!!s.cost && ` · $${s.cost.toFixed(4)}`}
            </span>
            {s.error && <span className="block truncate text-[11px] text-bad">{s.error}</span>}
          </button>
        ))}
        <p className="px-1 pt-1 text-xs text-gray-400">
          {t('pipe.total')}: ${total.toFixed(4)}
        </p>
      </div>
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="mb-2 flex flex-wrap items-center gap-1">
          {stepMode && cur && (
            <>
              <button onClick={() => void act(`/api/v1/pipeline/runs/${runId}/steps/${cur.stepId}/run`, 'POST', {})} className="rounded border border-edge px-2 py-1 text-xs hover:border-accent">
                {cur.state === 'failed' ? t('pipe.retry') : t('pipe.run')}
              </button>
              <button onClick={() => void act(`/api/v1/pipeline/runs/${runId}/steps/${cur.stepId}/run`, 'POST', { force: true })} className="rounded border border-edge px-2 py-1 text-xs hover:border-accent">
                {t('pipe.rerun')}
              </button>
              <button onClick={() => void act(`/api/v1/pipeline/runs/${runId}/steps/${cur.stepId}/approve`, 'POST', {})} className="rounded border border-accent px-2 py-1 text-xs text-accent">
                {t('pipe.approveNext')}
              </button>
              <button onClick={() => (editing ? void saveEdit() : startEdit())} className="rounded border border-edge px-2 py-1 text-xs hover:border-accent">
                {editing ? t('pipe.save') : t('pipe.edit')}
              </button>
              <button onClick={() => void act(`/api/v1/pipeline/runs/${runId}/steps/${cur.stepId}/invalidate`, 'POST', {})} className="rounded border border-edge px-2 py-1 text-xs hover:border-accent">
                {t('pipe.invalidate')}
              </button>
              <input
                value={modelDraft}
                onChange={(e) => setModelDraft(e.target.value)}
                placeholder={t('pipe.modelPh')}
                className="w-32 rounded border border-edge bg-panel2 px-1.5 py-1 font-mono text-[11px] outline-none"
              />
              <button
                onClick={() =>
                  api(`/api/v1/pipeline/runs/${runId}/params`, {
                    method: 'PATCH',
                    body: JSON.stringify({ steps: { [cur.stepId]: { model: modelDraft } } }),
                  })
                    .then(() => act(`/api/v1/pipeline/runs/${runId}/steps/${cur.stepId}/run`, 'POST', { force: true }))
                    .catch((e: Error) => pushToast({ message: e.message }))
                }
                disabled={!modelDraft.trim()}
                className="rounded border border-edge px-2 py-1 text-xs hover:border-accent disabled:opacity-40"
              >
                {t('pipe.otherModel')}
              </button>
            </>
          )}
          {!stepMode && nextPending && run.state === 'failed' && (
            <button onClick={() => void act(`/api/v1/pipeline/runs/${runId}/continue`, 'POST', {})} className="rounded border border-accent px-2 py-1 text-xs text-accent">
              {t('pipe.retry')}
            </button>
          )}
          {(run.state === 'running' || run.state === 'awaiting') && (
            <button onClick={() => void act(`/api/v1/pipeline/runs/${runId}`, 'DELETE', {})} className="rounded border border-edge px-2 py-1 text-xs text-bad hover:border-bad">
              {t('pipe.cancel')}
            </button>
          )}
          {!!run.result?.projectId && (
            <button onClick={() => onOpenProject(String(run.result!.projectId))} className="rounded border border-ok px-2 py-1 text-xs text-ok">
              {t('pipe.openProject')}
            </button>
          )}
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto rounded border border-edge p-2">
          {editing ? (
            <textarea value={editText} onChange={(e) => setEditText(e.target.value)} rows={12} className="h-full min-h-48 w-full rounded bg-panel2 p-2 font-mono text-xs outline-none" />
          ) : (
            <StepOutput stepId={cur?.stepId ?? ''} output={cur?.output} />
          )}
          {(cur?.output?._warnings as string[] | undefined)?.length ? (
            <div className="mt-2 text-[11px] text-warn">
              {t('pipe.warnings')}: {((cur?.output?._warnings as string[]) || []).join(' · ')}
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export function PipelineModal({ onClose }: { onClose: () => void }) {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const openProject = useProject((s) => s.open);
  const [tab, setTab] = useState<'auto' | 'step' | 'batch' | 'history'>('auto');
  const [params, setParams] = useState<Params>(defaultParams());
  const [runId, setRunId] = useState<string | null>(null);
  const [topics, setTopics] = useState('');
  const [batchId, setBatchId] = useState<string | null>(null);
  const [batch, setBatch] = useState<{ state: string; items?: { topic: string; state: string; runId?: string; projectId?: string; error?: string }[] } | null>(null);
  const [runs, setRuns] = useState<{ id: string; mode: string; state: string; params: Record<string, unknown> }[]>([]);
  useEsc(onClose);
  const dialog = useDialog<HTMLDivElement>(t('pipe.title'));

  const loadRuns = useCallback(() => {
    api<{ items: { id: string; mode: string; state: string; params: Record<string, unknown> }[] }>('/api/v1/pipeline/runs?limit=30')
      .then((d) => setRuns(d.items))
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (tab === 'history') void loadRuns();
  }, [tab, loadRuns]);

  useEffect(() => {
    if (!batchId) return;
    const id = setInterval(() => {
      api<{ run: { state: string; result?: { items?: { topic: string; state: string }[] } } }>(`/api/v1/pipeline/runs/${batchId}`)
        .then((d) => setBatch({ state: d.run.state, items: d.run.result?.items as { topic: string; state: string }[] }))
        .catch(() => {});
    }, 2000);
    return () => clearInterval(id);
  }, [batchId]);

  const start = (mode: 'auto' | 'step') => {
    if (!params.topic.trim()) {
      pushToast({ message: t('pipe.topicPh') });
      return;
    }
    api<{ id: string }>('/api/v1/pipeline/runs', {
      method: 'POST',
      body: JSON.stringify({ mode, topic: params.topic.trim(), params: toParams(params) }),
    })
      .then((r) => setRunId(r.id))
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  const startBatch = () => {
    const list = topics.split('\n').map((s) => s.trim()).filter(Boolean);
    if (!list.length) return;
    api<{ id: string }>('/api/v1/pipeline/batch', {
      method: 'POST',
      body: JSON.stringify({ topics: list, params: toParams({ ...params, topic: '' }) }),
    })
      .then((r) => setBatchId(r.id))
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  const openAndClose = (pid: string) => {
    localStorage.setItem('vidgen_project', pid);
    void openProject(pid).then(onClose);
  };

  const tabs: ['auto' | 'step' | 'batch' | 'history', MsgKey][] = [
    ['auto', 'pipe.auto'],
    ['step', 'pipe.step'],
    ['batch', 'pipe.batch'],
    ['history', 'pipe.history'],
  ];

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/60 p-4" onClick={onClose}>
      <div {...dialog} className="flex max-h-[92vh] w-[860px] flex-col rounded-lg border border-edge bg-panel p-4 outline-none" onClick={(e) => e.stopPropagation()}>
        <div className="mb-3 flex items-center gap-1">
          <h3 className="mr-2 font-semibold">🎬 {t('pipe.title')}</h3>
          {tabs.map(([id, key]) => (
            <button key={id} onClick={() => { setTab(id); setRunId(null); }} className={`rounded border px-2.5 py-1 text-xs ${tab === id ? 'border-accent text-accent' : 'border-edge'}`}>
              {t(key)}
            </button>
          ))}
          <span className="flex-1" />
          <button onClick={onClose} aria-label={t('common.close')} className="text-gray-500 hover:text-gray-300">✕</button>
        </div>

        {(tab === 'auto' || tab === 'step') && !runId && (
          <div className="min-h-0 flex-1 space-y-3 overflow-y-auto">
            <ParamsForm p={params} set={setParams} />
            <button onClick={() => start(tab)} className="w-full rounded border border-accent px-3 py-2 text-sm text-accent">
              {t('pipe.start')}
            </button>
          </div>
        )}
        {(tab === 'auto' || tab === 'step') && runId && (
          <RunView runId={runId} stepMode={tab === 'step'} onOpenProject={openAndClose} />
        )}

        {tab === 'batch' && !batchId && (
          <div className="space-y-2">
            <p className="text-[11px] text-gray-500">{t('pipe.batchNote')}</p>
            <textarea value={topics} onChange={(e) => setTopics(e.target.value)} rows={5} placeholder={t('pipe.topicsPh')} className="w-full rounded border border-edge bg-panel2 p-2 text-xs outline-none" />
            <div className="max-h-64 overflow-y-auto"><ParamsForm p={{ ...params, topic: '' }} set={(p) => setParams({ ...p, topic: params.topic })} /></div>
            <button onClick={startBatch} disabled={!topics.trim()} className="w-full rounded border border-accent px-3 py-2 text-sm text-accent disabled:opacity-40">
              {t('pipe.start')}
            </button>
          </div>
        )}
        {tab === 'batch' && batchId && (
          <div className="min-h-0 flex-1 overflow-y-auto">
            <p className="mb-2 text-xs text-gray-400">state: {batch?.state ?? '…'}</p>
            <ul className="space-y-1">
              {(batch?.items || []).map((it, i) => (
                <li key={i} className="flex items-center gap-2 rounded border border-edge px-2 py-1.5 text-xs">
                  <span className={it.state === 'done' ? 'text-ok' : it.state === 'failed' ? 'text-bad' : 'text-warn'}>●</span>
                  <span className="min-w-0 flex-1 truncate">{it.topic}</span>
                  {it.error && <span className="truncate text-[11px] text-bad">{it.error}</span>}
                  {it.projectId && (
                    <button onClick={() => openAndClose(it.projectId!)} className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent">
                      {t('pipe.openProject')}
                    </button>
                  )}
                  {it.runId && (
                    <button onClick={() => { setRunId(it.runId!); setTab('step'); }} className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent">
                      {t('pipe.view')}
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </div>
        )}

        {tab === 'history' && !runId && (
          <ul className="min-h-0 flex-1 space-y-1 overflow-y-auto">
            {runs.length === 0 && <li className="text-xs text-gray-500">{t('pipe.emptyRuns')}</li>}
            {runs.map((r) => (
              <li key={r.id} className="flex items-center gap-2 rounded border border-edge px-2 py-1.5 text-xs">
                <span className="rounded bg-panel2 px-1 font-mono text-[11px]">{r.mode}</span>
                <span className="min-w-0 flex-1 truncate">{String(r.params.topic || r.id.slice(0, 8))}</span>
                <span className="text-gray-500">{r.state}</span>
                <button onClick={() => setRunId(r.id)} className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent">
                  {t('pipe.view')}
                </button>
              </li>
            ))}
          </ul>
        )}
        {tab === 'history' && runId && (
          <RunView runId={runId} stepMode={true} onOpenProject={openAndClose} />
        )}
      </div>
    </div>
  );
}

function ImagesOutput({ output }: { output: Record<string, unknown> }) {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const scenes = (output.scenes as { id: string; variants: string[]; picked: number }[]) || [];
  return (
    <ul className="space-y-2">
      {scenes.map((s) => (
        <li key={s.id}>
          <p className="mb-1 font-mono text-[11px] text-gray-500">{s.id}</p>
          <div className="flex gap-1.5">
            {s.variants.map((a, vi) => (
              <button
                key={a + vi}
                onClick={() => {
                  const runId = (window as unknown as { __pipeRun?: string }).__pipeRun;
                  if (!runId) return;
                  api(`/api/v1/pipeline/runs/${runId}/steps/images/pick-variant`, {
                    method: 'POST',
                    body: JSON.stringify({ sceneId: s.id, variant: vi }),
                  })
                    .then(() => pushToast({ message: `${t('pipe.pickVariant')}: ${s.id} v${vi + 1}` }))
                    .catch((e: Error) => pushToast({ message: e.message }));
                }}
                title={`${t('pipe.pickVariant')} v${vi + 1}`}
                className={`overflow-hidden rounded border-2 ${vi === s.picked ? 'border-accent' : 'border-edge opacity-70 hover:opacity-100'}`}
              >
                <img src={fileUrl(a, 'thumb')} alt="" className="h-20 w-14 object-cover" />
              </button>
            ))}
          </div>
        </li>
      ))}
    </ul>
  );
}
