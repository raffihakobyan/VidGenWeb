// Библиотека: поиск, импорт путём, миниатюры, relink, удаление, «в таймлайн».
import { useEffect, useRef, useState } from 'react';
import { fileUrl } from '../api/client';
import { fmtTime, type Asset } from '../api/types';
import { addAssetToTimeline } from '../commands/builtin';
import { assetTargets, openTranscribePrompt } from '../commands/transcribe';
import { useT } from '../i18n';
import { useJobs } from '../store/jobs';
import { useLibrary } from '../store/library';
import { useProject } from '../store/project';
import { useUI } from '../store/ui';
import { HelpDot } from './HelpModal';
import { clipKindName } from './kindNames';

function Row({ asset }: { asset: Asset }) {
  const t = useT();
  const selectedId = useLibrary((s) => s.selectedId);
  const setSelected = useLibrary((s) => s.setSelected);
  const remove = useLibrary((s) => s.remove);
  const relink = useLibrary((s) => s.relink);
  const projectId = useProject((s) => s.projectId);
  const [relinkOpen, setRelinkOpen] = useState(false);
  const [relinkPath, setRelinkPath] = useState('');
  const selected = selectedId === asset.id;
  const rowRef = useRef<HTMLLIElement>(null);
  // Выбор приходит и извне («В библиотеке» из задач) — строка должна быть видна.
  useEffect(() => {
    if (selected) rowRef.current?.scrollIntoView({ block: 'nearest' });
  }, [selected]);
  const dur = asset.durTicks ? fmtTime((asset.durTicks * 60000) / (asset.durTimescale || 60000)) : '';

  return (
    <li
      ref={rowRef}
      onClick={() => setSelected(asset.id)}
      className={`cursor-pointer rounded border p-1.5 ${
        selected ? 'border-accent bg-panel2' : 'border-edge hover:border-gray-500'
      }`}
    >
      <div className="flex gap-2">
        {asset.kind !== 'audio' && asset.thumbPath ? (
          <img
            src={fileUrl(asset.id, 'thumb')}
            alt=""
            className="h-10 w-16 shrink-0 rounded object-cover"
            loading="lazy"
          />
        ) : (
          <div className="flex h-10 w-16 shrink-0 items-center justify-center rounded bg-panel2 text-lg">
            {asset.kind === 'audio' ? '🎵' : '🖼'}
          </div>
        )}
        <div className="min-w-0 flex-1">
          <p className="truncate text-xs font-medium">{asset.name}</p>
          <p className="text-[11px] text-gray-500">
            {clipKindName(asset.kind, t)} {dur}
            {asset.missing && <span className="ml-1 text-warn">⚠ {t('lib.missing')}</span>}
          </p>
          {asset.tags?.length ? (
            <p className="truncate text-[11px] text-accent">{asset.tags.join(' · ')}</p>
          ) : null}
          {(asset.source || asset.author || asset.license) && (
            <p className="truncate text-[10px] text-gray-500" title={t('lib.source')}>
              {[asset.source, asset.author, asset.license].filter(Boolean).join(' · ')}
            </p>
          )}
        </div>
      </div>
      {selected && (
        <div className="mt-1.5 flex flex-wrap gap-1" onClick={(e) => e.stopPropagation()}>
          <button
            onClick={() => void addAssetToTimeline()}
            className="rounded border border-accent px-1.5 py-0.5 text-[11px] text-accent hover:bg-panel"
          >
            {t('lib.toTimeline')}
          </button>
          <button
            onClick={() => setRelinkOpen(!relinkOpen)}
            className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
          >
            {t('lib.relink')}
          </button>
          {asset.hasAudio && projectId && (
            <button
              title={t('lib.transcribe')}
              aria-label={t('lib.transcribe')}
              onClick={() => openTranscribePrompt(assetTargets(asset.id))}
              className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
            >
              📝
            </button>
          )}
          <button
            onClick={() => {
              if (window.confirm(t('lib.confirmDelete'))) void remove(asset.id);
            }}
            className="rounded border border-edge px-1.5 py-0.5 text-[11px] text-bad hover:border-bad"
          >
            {t('lib.delete')}
          </button>
          {relinkOpen && (
            <form
              className="flex w-full gap-1"
              onSubmit={(e) => {
                e.preventDefault();
                if (relinkPath.trim()) {
                  void relink(asset.id, relinkPath.trim()).then((ok) => ok && setRelinkOpen(false));
                }
              }}
            >
              <input
                value={relinkPath}
                onChange={(e) => setRelinkPath(e.target.value)}
                placeholder={t('lib.relinkPh')}
                className="min-w-0 flex-1 rounded border border-edge bg-panel px-1.5 py-0.5 font-mono text-[11px] outline-none"
              />
              <button className="rounded border border-edge px-1.5 py-0.5 text-[11px]">✓</button>
            </form>
          )}
        </div>
      )}
    </li>
  );
}

export function LibraryPanel() {
  const t = useT();
  const items = useLibrary((s) => s.items);
  const total = useLibrary((s) => s.total);
  const loading = useLibrary((s) => s.loading);
  const query = useLibrary((s) => s.query);
  const setQuery = useLibrary((s) => s.setQuery);
  const refresh = useLibrary((s) => s.refresh);
  const importPath = useLibrary((s) => s.importPath);
  const lastEvent = useJobs((s) => s.lastEvent);
  const [path, setPath] = useState('');
  const setImgModal = useUI((s) => s.setImg);
  const setImgInsert = useUI((s) => s.setImgInsert);

  useEffect(() => {
    void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Импорт завершился — обновить список.
  useEffect(() => {
    if (lastEvent?.state === 'done') void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lastEvent]);

  // Дебаунс поиска.
  useEffect(() => {
    const id = setTimeout(() => void refresh(), 350);
    return () => clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query]);

  return (
    <section className="flex h-full flex-col bg-panel">
      <div className="flex items-center px-3 py-1.5">
        <h2 className="text-xs font-semibold uppercase tracking-wide text-gray-400">
          {t('panel.library')}
          <HelpDot topic="library" />
        </h2>
        <span className="flex-1" />
        <button
          onClick={() => {
            setImgInsert(null); // из библиотеки — только в библиотеку, без вставки
            setImgModal(true);
          }}
          title={t('img.generate')}
          className="rounded border border-edge px-1.5 py-0.5 text-xs hover:border-accent"
        >
          🖼+
        </button>
      </div>
      <div className="space-y-1.5 px-2 pb-2">
        <input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t('lib.searchPh')}
          className="w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none focus:border-accent"
        />
        <form
          className="flex gap-1"
          onSubmit={(e) => {
            e.preventDefault();
            if (path.trim()) {
              void importPath(path.trim());
              setPath('');
            }
          }}
        >
          <input
            value={path}
            onChange={(e) => setPath(e.target.value)}
            placeholder={t('lib.importPh')}
            className="min-w-0 flex-1 rounded border border-edge bg-panel2 px-2 py-1 font-mono text-[11px] outline-none focus:border-accent"
          />
          <button className="shrink-0 rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent">
            {t('lib.import')}
          </button>
        </form>
      </div>
      <ul className="flex-1 space-y-1.5 overflow-y-auto px-2 pb-2">
        {loading && items.length === 0 && <li className="text-xs text-gray-500">…</li>}
        {!loading && items.length === 0 && (
          <li className="text-xs text-gray-500">{query ? t('lib.noResults') : t('lib.empty')}</li>
        )}
        {items.map((a) => (
          <Row key={a.id} asset={a} />
        ))}
        {total > items.length && (
          <li className="text-[11px] text-warn">{t('lib.truncated', { n: items.length, total })}</li>
        )}
      </ul>
    </section>
  );
}
