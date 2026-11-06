// Внешние источники (§15): поиск картинок + yt-dlp + настройки.
import { useEffect, useState } from 'react';
import { api } from '../api/client';
import { useT } from '../i18n';
import { useJobs } from '../store/jobs';
import { useUI } from '../store/ui';

interface Hit {
  title: string;
  url: string;
  thumbUrl?: string;
  author?: string;
  license?: string;
  source: string;
  width?: number;
  height?: number;
}

export function SourcesPanel() {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const jobs = useJobs((s) => s.jobs);
  const refreshJobs = useJobs((s) => s.refresh);
  const lastEvent = useJobs((s) => s.lastEvent);

  const [plugins, setPlugins] = useState<{ id: string }[]>([]);
  const [plugin, setPlugin] = useState('openverse');
  const [query, setQuery] = useState('');
  const [license, setLicense] = useState('');
  const [searchJob, setSearchJob] = useState<string | null>(null);
  const [hits, setHits] = useState<Hit[]>([]);
  const [searching, setSearching] = useState(false);
  const [searched, setSearched] = useState(false);

  const [url, setUrl] = useState('');
  const [mode, setMode] = useState('video');
  const [quality, setQuality] = useState('best');
  const [fromSec, setFromSec] = useState('');
  const [toSec, setToSec] = useState('');

  const [searxng, setSearxng] = useState('');
  const [ytdlpPath, setYtdlpPath] = useState('');
  const [ytVer, setYtVer] = useState('');
  const [services, setServices] = useState<{ id: string; name: string; running: boolean; starting?: boolean; port?: number; error?: string }[]>([]);
  const [autostart, setAutostart] = useState<string[]>([]);

  const refreshServices = () => {
    api<{ items: { id: string; name: string; running: boolean; starting?: boolean; port?: number; error?: string }[] }>('/api/v1/services')
      .then((d) => setServices(d.items))
      .catch(() => {});
  };

  useEffect(() => {
    api<{ items: { id: string }[] }>('/api/v1/sources/plugins')
      .then((d) => setPlugins(d.items))
      .catch(() => {});
    api<{ items: Record<string, string> }>('/api/v1/settings')
      .then((d) => {
        setSearxng(d.items.searxng_url || '');
        setYtdlpPath(d.items.ytdlp_path || '');
        setAutostart((d.items['services.autostart'] || '').split(',').map((s) => s.trim()).filter(Boolean));
      })
      .catch(() => {});
    api<{ ytdlp: string }>('/api/v1/health')
      .then((d) => setYtVer(d.ytdlp || ''))
      .catch(() => {});
    refreshServices();
    const id = setInterval(refreshServices, 4000);
    return () => clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Адрес SearXNG мог обновиться автопортом — подтянуть.
  useEffect(() => {
    const id = setInterval(() => {
      api<{ items: Record<string, string> }>('/api/v1/settings')
        .then((d) => {
          if (d.items.searxng_url) setSearxng(d.items.searxng_url);
        })
        .catch(() => {});
    }, 5000);
    return () => clearInterval(id);
  }, []);

  const toggleAutostart = (id: string, on: boolean) => {
    const next = on ? [...new Set([...autostart, id])] : autostart.filter((x) => x !== id);
    setAutostart(next);
    api('/api/v1/settings', { method: 'PUT', body: JSON.stringify({ items: { 'services.autostart': next.join(',') } }) }).catch(
      (e: Error) => pushToast({ message: e.message }),
    );
  };

  // Подхватить результаты поиска.
  useEffect(() => {
    if (!searchJob) return;
    const job = jobs.find((j) => j.id === searchJob);
    if (!job) return;
    if (job.state === 'done') {
      // Событие «готово» не несёт результата, а строка списка его ещё не
      // получила: догружаем задачу. Раньше список найденного оставался пустым.
      const id = searchJob;
      setSearchJob(null);
      api<{ result?: string }>(`/api/v1/jobs/${id}`)
        .then((fresh) => {
          const res = JSON.parse(fresh.result || '{}') as { hits?: Hit[] };
          setHits(res.hits || []);
          setSearched(true);
        })
        .catch((e: Error) => pushToast({ message: e.message }))
        .finally(() => setSearching(false));
    } else if (job.state === 'failed' || job.state === 'cancelled') {
      pushToast({ message: job.message });
      setSearching(false);
      setSearchJob(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lastEvent, jobs]);

  const search = () => {
    if (!query.trim()) return;
    setSearching(true);
    setSearched(false);
    setHits([]);
    api<{ id: string }>('/api/v1/sources/search', {
      method: 'POST',
      body: JSON.stringify({ plugin, query: query.trim(), license: license || undefined, limit: 20 }),
    })
      .then((j) => {
        setSearchJob(j.id);
        void refreshJobs();
      })
      .catch((e: Error) => {
        pushToast({ message: e.message });
        setSearching(false);
      });
  };

  const fetchHit = (h: Hit) => {
    api('/api/v1/sources/fetch', {
      method: 'POST',
      body: JSON.stringify({ url: h.url, title: h.title, author: h.author, license: h.license, source: h.source }),
    })
      .then(() => void refreshJobs())
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  const inp = 'w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none focus:border-accent';

  return (
    <div className="flex h-full flex-col">
      <div className="space-y-2 overflow-y-auto p-2">
        {services.length > 0 && (
          <div className="rounded border border-edge p-2">
            <p className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-gray-400">{t('svc.title')}</p>
            <ul className="space-y-1.5">
              {services.map((s) => (
                <li key={s.id} className="rounded border border-edge p-1.5">
                  <div className="flex items-center gap-2">
                    <span className={`text-xs ${s.running ? 'text-ok' : s.starting ? 'text-warn animate-pulse' : 'text-gray-500'}`}>●</span>
                    <span className="min-w-0 flex-1 truncate text-xs font-medium">{s.name}</span>
                    {s.running && s.port ? <span className="font-mono text-[11px] text-gray-500">:{s.port}</span> : null}
                    {!s.running && !s.starting && (
                      <button
                        onClick={() => api(`/api/v1/services/${s.id}/start`, { method: 'POST' }).then(() => setTimeout(refreshServices, 500)).catch((e: Error) => pushToast({ message: e.message }))}
                        className="rounded border border-accent px-2 py-0.5 text-[11px] text-accent"
                      >
                        ▶ {t('svc.start')}
                      </button>
                    )}
                    {s.running && (
                      <button
                        onClick={() => api(`/api/v1/services/${s.id}/stop`, { method: 'POST' }).then(() => setTimeout(refreshServices, 500)).catch((e: Error) => pushToast({ message: e.message }))}
                        className="rounded border border-edge px-2 py-0.5 text-[11px] hover:border-accent"
                      >
                        ■ {t('svc.stop')}
                      </button>
                    )}
                  </div>
                  <div className="mt-1 flex items-center gap-2 pl-5">
                    <span className="text-[11px] text-gray-500">
                      {s.running ? t('svc.running') : s.starting ? t('svc.starting') : t('svc.stopped')}
                    </span>
                    {s.error && <span className="truncate text-[11px] text-bad">{s.error}</span>}
                    <span className="flex-1" />
                    <label className="flex items-center gap-1 text-[11px] text-gray-500">
                      <input type="checkbox" checked={autostart.includes(s.id)} onChange={(e) => toggleAutostart(s.id, e.target.checked)} />
                      {t('svc.auto')}
                    </label>
                  </div>
                </li>
              ))}
            </ul>
          </div>
        )}
        <div className="flex gap-1">
          <select value={plugin} onChange={(e) => setPlugin(e.target.value)} className="rounded border border-edge bg-panel2 px-1 py-1 text-xs">
            {plugins.map((p) => (
              <option key={p.id} value={p.id}>{p.id}</option>
            ))}
          </select>
          <input value={query} onChange={(e) => setQuery(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && search()} placeholder={t('src.query')} className={`min-w-0 flex-1 ${inp}`} />
        </div>
        <div className="flex gap-1">
          <input value={license} onChange={(e) => setLicense(e.target.value)} placeholder={t('src.license')} className={`min-w-0 flex-1 ${inp}`} />
          <button onClick={search} disabled={searching} className="shrink-0 rounded border border-accent px-3 py-1 text-xs text-accent disabled:opacity-40">
            {t('src.search')}
          </button>
        </div>
        {searched && !searching && hits.length === 0 && (
          <p className="text-xs text-gray-500">{t('src.empty')}</p>
        )}
        {hits.length > 0 && (
          <div>
            <p className="mb-1 text-xs text-gray-500">{t('src.results')}: {hits.length}</p>
            <ul className="grid grid-cols-2 gap-1.5">
              {hits.map((h, i) => (
                <li key={i} className="overflow-hidden rounded border border-edge">
                  {h.thumbUrl ? (
                    <img src={h.thumbUrl} alt="" loading="lazy" className="h-20 w-full object-cover" />
                  ) : (
                    <div className="flex h-20 items-center justify-center bg-panel2 text-lg">🖼</div>
                  )}
                  <div className="p-1">
                    <p className="truncate text-[11px]" title={h.title}>{h.title || '—'}</p>
                    <p className="truncate text-[10px] text-gray-500">
                      {h.author ? `${t('src.by')} ${h.author} · ` : ''}{h.license || ''} {h.width ? `· ${h.width}×${h.height}` : ''}
                    </p>
                    <button onClick={() => fetchHit(h)} className="mt-0.5 w-full rounded border border-edge px-1 py-0.5 text-[11px] hover:border-accent">
                      ⬇ {t('src.download')}
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          </div>
        )}

        <details className="rounded border border-edge p-2" open>
          <summary className="cursor-pointer text-xs">{t('src.ytTitle')}</summary>
          <div className="mt-2 space-y-1.5">
            <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder={t('src.url')} className={`${inp} font-mono text-[11px]`} />
            <div className="flex gap-1">
              <select value={mode} onChange={(e) => setMode(e.target.value)} className="flex-1 rounded border border-edge bg-panel2 px-1 py-1 text-xs">
                <option value="video">{t('src.modeVideo')}</option>
                <option value="audio">{t('src.modeAudio')}</option>
                <option value="section">{t('src.modeSection')}</option>
              </select>
              {mode === 'video' && (
                <select value={quality} onChange={(e) => setQuality(e.target.value)} className="rounded border border-edge bg-panel2 px-1 py-1 text-xs">
                  <option value="best">≤1080p</option>
                  <option value="720">720p</option>
                  <option value="480">480p</option>
                </select>
              )}
            </div>
            {mode === 'section' && (
              <div className="flex gap-1">
                <input value={fromSec} onChange={(e) => setFromSec(e.target.value)} placeholder={t('src.from')} className={inp} />
                <input value={toSec} onChange={(e) => setToSec(e.target.value)} placeholder={t('src.to')} className={inp} />
              </div>
            )}
            <button
              disabled={!url.trim()}
              onClick={() =>
                api('/api/v1/sources/ytdlp', {
                  method: 'POST',
                  body: JSON.stringify({
                    url: url.trim(), mode, quality,
                    fromSec: fromSec ? Number(fromSec) : undefined,
                    toSec: toSec ? Number(toSec) : undefined,
                  }),
                })
                  .then(() => {
                    void refreshJobs();
                    setUrl('');
                  })
                  .catch((e: Error) => pushToast({ message: e.message }))
              }
              className="w-full rounded border border-accent px-2 py-1 text-xs text-accent disabled:opacity-40"
            >
              {t('src.fetch')}
            </button>
            <p className="text-[11px] text-gray-500">
              yt-dlp {t('src.version')}: {ytVer || t('src.noYt')}{' '}
              <button
                onClick={() =>
                  api<{ output: string }>('/api/v1/tools/ytdlp/update', { method: 'POST' })
                    .then((r) => pushToast({ message: r.output.slice(0, 200) }))
                    .catch((e: Error) => pushToast({ message: e.message }))
                }
                className="ml-1 rounded border border-edge px-1.5 py-0.5 hover:border-accent"
              >
                {t('src.update')}
              </button>
            </p>
          </div>
        </details>

        <details className="rounded border border-edge p-2">
          <summary className="cursor-pointer text-xs">⚙</summary>
          <div className="mt-2 space-y-1.5">
            <label className="block text-xs text-gray-500">
              {t('set.searxng')}
              <input value={searxng} onChange={(e) => setSearxng(e.target.value)} placeholder="http://127.0.0.1:8888" className={`${inp} mt-0.5 font-mono text-[11px]`} />
            </label>
            <label className="block text-xs text-gray-500">
              {t('set.ytdlp')}
              <input value={ytdlpPath} onChange={(e) => setYtdlpPath(e.target.value)} placeholder="/usr/local/bin/yt-dlp" className={`${inp} mt-0.5 font-mono text-[11px]`} />
            </label>
            <button
              onClick={() =>
                api('/api/v1/settings', { method: 'PUT', body: JSON.stringify({ items: { searxng_url: searxng, ytdlp_path: ytdlpPath } }) })
                  .then(() => pushToast({ message: 'OK' }))
                  .catch((e: Error) => pushToast({ message: e.message }))
              }
              className="w-full rounded border border-edge px-2 py-1 text-xs hover:border-accent"
            >
              {t('set.save')}
            </button>
          </div>
        </details>
      </div>
    </div>
  );
}
