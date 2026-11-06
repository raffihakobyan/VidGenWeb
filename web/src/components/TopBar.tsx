import { useEffect, useState } from 'react';
import { fetchHealth, setManualToken, tokenSource } from '../api/client';
import { formatShortcut, resolvedShortcuts, useKeymap } from '../commands/keymaps';
import { runCommand } from '../commands/registry';
import { langNames, useLang, useT, type Lang } from '../i18n';
import { useJobs } from '../store/jobs';
import { useProject } from '../store/project';
import { useUI } from '../store/ui';
import { ContextMenu } from './ContextMenu';
import { ErrorBoundary } from './ErrorBoundary';
import { ExportModal } from './ExportModal';
import { PipelineModal } from './PipelineModal';
import { ProvidersModal } from './ProvidersModal';
import { useDialog, useEsc } from './useEsc';

const DOT: Record<string, string> = {
  open: 'bg-ok',
  connecting: 'bg-warn animate-pulse',
  closed: 'bg-bad',
};

function NewProjectModal({ onClose }: { onClose: () => void }) {
  const t = useT();
  const create = useProject((s) => s.create);
  const [name, setName] = useState('');
  const [vertical, setVertical] = useState(true);
  useEsc(onClose);
  const dialog = useDialog<HTMLFormElement>(t('cmd.project.new'));
  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-32"
      onClick={onClose}
    >
      <form
        {...dialog}
        className="w-80 rounded-lg border border-edge bg-panel p-4 outline-none"
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          void create(name.trim(), ...(vertical ? [1080, 1920, 30] : [1920, 1080, 30]) as [
            number,
            number,
            number,
          ]).then((ok) => ok && onClose()); // при ошибке окно и имя остаются
        }}
      >
        <h3 className="mb-3 font-semibold">{t('proj.createTitle')}</h3>
        <input
          autoFocus
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={t('proj.namePh')}
          className="mb-3 w-full rounded border border-edge bg-panel2 px-2 py-1.5 outline-none focus:border-accent"
        />
        <div className="mb-4 space-y-1.5">
          <label className="flex items-center gap-2 text-sm">
            <input type="radio" checked={vertical} onChange={() => setVertical(true)} />
            {t('proj.format9x16')}
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input type="radio" checked={!vertical} onChange={() => setVertical(false)} />
            {t('proj.format16x9')}
          </label>
        </div>
        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="rounded border border-edge px-3 py-1 text-sm hover:border-accent"
          >
            {t('proj.cancel')}
          </button>
          <button className="rounded border border-accent px-3 py-1 text-sm text-accent">
            {t('proj.create')}
          </button>
        </div>
      </form>
    </div>
  );
}

export function TopBar() {
  const t = useT();
  const stream = useJobs((s) => s.stream);
  const list = useProject((s) => s.list);
  const projectId = useProject((s) => s.projectId);
  const open = useProject((s) => s.open);
  const lang = useLang((s) => s.lang);
  const setLang = useLang((s) => s.setLang);
  const [version, setVersion] = useState('');
  const [noToken] = useState(tokenSource() === 'none');
  const [draft, setDraft] = useState('');
  useKeymap((s) => s.custom['palette.toggle']); // подсказка на кнопке следует за своей клавишей
  const modal = useUI((s) => s.newProjOpen);
  const setModal = useUI((s) => s.setNewProj);
  const provModal = useUI((s) => s.provOpen);
  const setProvModal = useUI((s) => s.setProv);
  const setHelp = useUI((s) => s.setHelp);
  const pipeModal = useUI((s) => s.pipeOpen);
  const setPipeModal = useUI((s) => s.setPipe);
  const expModal = useUI((s) => s.expOpen);
  const setExpModal = useUI((s) => s.setExp);
  const [projMenu, setProjMenu] = useState<{ x: number; y: number } | null>(null);

  useEffect(() => {
    fetchHealth()
      .then((h) => setVersion(h.version))
      .catch(() => setVersion('?'));
  }, []);

  return (
    <header className="flex h-11 items-center gap-3 border-b border-edge bg-panel px-3">
      <span className="font-semibold">{t('app.title')}</span>
      {version && <span className="text-xs text-gray-500">{version}</span>}
      <select
        value={projectId ?? ''}
        onChange={(e) => {
          if (e.target.value) {
            localStorage.setItem('vidgen_project', e.target.value);
            void open(e.target.value);
          }
        }}
        className="max-w-44 rounded border border-edge bg-panel2 px-1.5 py-1 text-xs"
        title={t('topbar.project')}
      >
        <option value="">{list.length ? t('topbar.project') : t('proj.empty')}</option>
        {list.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
      {projectId && (
        <button
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            setProjMenu({ x: r.left, y: r.bottom + 4 });
          }}
          title={t('topbar.projectMenu')}
          aria-label={t('topbar.projectMenu')}
          className="-ml-2 rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
        >
          ⋯
        </button>
      )}
      <button
        onClick={() => setModal(true)}
        className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        {t('topbar.newProject')}
      </button>
      <span className="flex-1" />
      <span className="flex overflow-hidden rounded border border-edge text-xs">
        {(Object.keys(langNames) as Lang[]).map((l) => (
          <button
            key={l}
            onClick={() => setLang(l)}
            className={`px-2 py-1 ${lang === l ? 'bg-panel2 text-accent' : 'text-gray-500 hover:text-gray-300'}`}
          >
            {langNames[l]}
          </button>
        ))}
      </span>
      {noToken ? (
        <form
          className="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (draft.trim()) {
              setManualToken(draft.trim());
              location.reload();
            }
          }}
        >
          <span className="text-xs text-warn">{t('topbar.tokenMissing')}</span>
          <input
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="token"
            className="w-48 rounded border border-edge bg-panel2 px-2 py-1 font-mono text-xs outline-none"
          />
        </form>
      ) : (
        <span
          title={t(`topbar.stream.${stream}`)}
          className="flex items-center gap-1.5 text-xs text-gray-400"
        >
          <span className={`inline-block h-2 w-2 rounded-full ${DOT[stream]}`} />
          {t(`topbar.stream.${stream}`)}
        </span>
      )}
      <button
        onClick={() => setPipeModal(true)}
        title={t('pipe.title')}
        aria-label={t('pipe.title')}
        className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        🎬
      </button>
      <button
        onClick={() => setExpModal(true)}
        title={t('exp.title')}
        aria-label={t('exp.title')}
        className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        ⤴
      </button>
      <button
        onClick={() => setProvModal(true)}
        title={t('prov.title')}
        aria-label={t('prov.title')}
        className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        ⚙
      </button>
      <button
        onClick={() => setHelp('basics')}
        title={t('cmd.help.open')}
        aria-label={t('cmd.help.open')}
        className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        ?
      </button>
      <button
        onClick={() => void runCommand('palette.toggle')}
        className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        {t('topbar.commandHint', { key: formatShortcut(resolvedShortcuts('palette.toggle', ['ctrl+k'])[0] ?? 'ctrl+k') })}
      </button>
      {projMenu && (
        <ContextMenu
          x={projMenu.x}
          y={projMenu.y}
          items={[
            { id: 'project.rename', label: t('cmd.project.rename') },
            { id: 'project.delete', label: t('cmd.project.delete'), danger: true, sepBefore: true },
          ]}
          onAction={(id) => {
            setProjMenu(null);
            void runCommand(id, true);
          }}
          onClose={() => setProjMenu(null)}
        />
      )}
      {modal && <NewProjectModal onClose={() => setModal(false)} />}
      {provModal && (
        <ErrorBoundary name={t('prov.title')} onClose={() => setProvModal(false)}>
          <ProvidersModal onClose={() => setProvModal(false)} />
        </ErrorBoundary>
      )}
      {pipeModal && (
        <ErrorBoundary name={t('pipe.title')} onClose={() => setPipeModal(false)}>
          <PipelineModal onClose={() => setPipeModal(false)} />
        </ErrorBoundary>
      )}
      {expModal && (
        <ErrorBoundary name={t('exp.title')} onClose={() => setExpModal(false)}>
          <ExportModal onClose={() => setExpModal(false)} />
        </ErrorBoundary>
      )}
    </header>
  );
}
