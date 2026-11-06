import { useEffect, useRef, useState } from 'react';
import { fetchHealth } from './api/client';
import { registerBuiltinCommands } from './commands/builtin';
import { useKeyboard } from './commands/useKeyboard';
import { DiagnosticsModal } from './components/DiagnosticsModal';
import { ErrorBoundary } from './components/ErrorBoundary';
import { HelpModal } from './components/HelpModal';
import { OnboardingModal } from './components/OnboardingModal';
import { ImageGenModal } from './components/ImageGenModal';
import { Inspector } from './components/Inspector';
import { KeyboardModal } from './components/KeyboardModal';
import { SplitDivider } from './components/SplitDivider';
import { LibraryPanel } from './components/LibraryPanel';
import { Palette } from './components/Palette';
import { PreviewPlayer } from './components/PreviewPlayer';
import { SourcesPanel } from './components/SourcesPanel';
import { SubsPanel } from './components/SubsPanel';
import { TasksPanel } from './components/TasksPanel';
import { TextPromptModal } from './components/TextPromptModal';
import { Timeline } from './components/Timeline';
import { Toasts } from './components/Toasts';
import { TranscribeModal } from './components/TranscribeModal';
import { TopBar } from './components/TopBar';
import { useT } from './i18n';
import { useJobs } from './store/jobs';
import { useLayout } from './store/layout';
import { useProject } from './store/project';
import { useUI } from './store/ui';

let commandsRegistered = false;

export default function App() {
  const t = useT();
  const leftTab = useUI((s) => s.leftTab);
  const setLeftTab = useUI((s) => s.setLeftTab);
  const refreshJobs = useJobs((s) => s.refresh);
  const connectStream = useJobs((s) => s.connectStream);
  const lastEvent = useJobs((s) => s.lastEvent);
  const stream = useJobs((s) => s.stream);
  const streamWasOpen = useRef(false);
  const refreshList = useProject((s) => s.refreshList);
  const open = useProject((s) => s.open);
  const keysOpen = useUI((s) => s.keysOpen);
  const helpTopic = useUI((s) => s.helpTopic);
  const diagOpen = useUI((s) => s.diagOpen);
  const setHelp = useUI((s) => s.setHelp);
  const imgOpen = useUI((s) => s.imgOpen);
  const imgInsert = useUI((s) => s.imgInsert);
  const setImg = useUI((s) => s.setImg);
  const [onboarding, setOnboarding] = useState(false);
  const leftW = useLayout((s) => s.leftW);
  const rightW = useLayout((s) => s.rightW);
  const timelineH = useLayout((s) => s.timelineH);
  const tasksH = useLayout((s) => s.tasksH);
  const setLayout = useLayout((s) => s.set);
  const resetLayout = useLayout((s) => s.reset);
  useKeyboard();

  useEffect(() => {
    if (!commandsRegistered) {
      commandsRegistered = true;
      registerBuiltinCommands();
    }
    void refreshJobs();
    connectStream();
    void refreshList().then(() => {
      const list = useProject.getState().list;
      if (list.length === 0) return;
      const saved = localStorage.getItem('vidgen_project');
      const id = list.some((p) => p.id === saved) ? saved! : list[0].id;
      localStorage.setItem('vidgen_project', id);
      void open(id);
    });
    // Онбординг / Что нового.
    if (!localStorage.getItem('vidgen_onboarded')) {
      setOnboarding(true);
    } else {
      fetchHealth()
        .then((h) => {
          if (localStorage.getItem('vidgen_seen') !== h.version) {
            localStorage.setItem('vidgen_seen', h.version);
            setHelp('__new');
          }
        })
        .catch(() => {});
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Обновить документ после задач, которые меняют проект (генерация с вставкой).
  useEffect(() => {
    if (lastEvent?.state !== 'done') return;
    const projectId = useProject.getState().projectId;
    if (projectId) void open(projectId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lastEvent?.state, lastEvent?.jobId]);

  // Канал задач переподключился: события за время обрыва потеряны —
  // перечитать очередь и документ (задача могла успеть изменить проект).
  useEffect(() => {
    if (stream !== 'open') return;
    if (!streamWasOpen.current) {
      streamWasOpen.current = true;
      return;
    }
    void refreshJobs();
    const projectId = useProject.getState().projectId;
    if (projectId) void open(projectId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [stream]);

  return (
    <ErrorBoundary name="app">
    <div className="flex h-full flex-col">
      <TopBar />
      <div className="flex min-h-0 flex-1">
        <div className="flex shrink-0 flex-col border-r border-edge" style={{ width: leftW }}>
          <div className="flex border-b border-edge text-xs">
            <button
              onClick={() => setLeftTab('lib')}
              className={`flex-1 px-2 py-1.5 ${leftTab === 'lib' ? 'bg-panel text-accent' : 'text-gray-500'}`}
            >
              {t('tab.library')}
            </button>
            <button
              onClick={() => setLeftTab('subs')}
              className={`flex-1 px-2 py-1.5 ${leftTab === 'subs' ? 'bg-panel text-accent' : 'text-gray-500'}`}
            >
              {t('tab.subs')}
            </button>
            <button
              onClick={() => setLeftTab('search')}
              className={`flex-1 px-2 py-1.5 ${leftTab === 'search' ? 'bg-panel text-accent' : 'text-gray-500'}`}
            >
              {t('tab.search')}
            </button>
          </div>
          <div className="min-h-0 flex-1">
            {leftTab === 'lib' ? <LibraryPanel /> : leftTab === 'subs' ? <SubsPanel /> : <SourcesPanel />}
          </div>
        </div>
        <SplitDivider
          dir="v"
          onDrag={(dx) => setLayout({ leftW: leftW + dx })}
          onReset={() => resetLayout('leftW')}
        />
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="min-h-0 flex-1 border-b border-edge">
            <ErrorBoundary name={t('panel.preview')}>
              <PreviewPlayer />
            </ErrorBoundary>
          </div>
          <SplitDivider
            dir="h"
            onDrag={(dy) => setLayout({ timelineH: timelineH - dy })}
            onReset={() => resetLayout('timelineH')}
          />
          <div className="shrink-0" style={{ height: timelineH }}>
            <ErrorBoundary name={t('panel.timeline')}>
              <Timeline />
            </ErrorBoundary>
          </div>
        </div>
        <SplitDivider
          dir="v"
          onDrag={(dx) => setLayout({ rightW: rightW - dx })}
          onReset={() => resetLayout('rightW')}
        />
        <div className="shrink-0 border-l border-edge" style={{ width: rightW }}>
          <ErrorBoundary name={t('panel.inspector')}>
            <Inspector />
          </ErrorBoundary>
        </div>
      </div>
      <SplitDivider
        dir="h"
        onDrag={(dy) => setLayout({ tasksH: tasksH - dy })}
        onReset={() => resetLayout('tasksH')}
      />
      <div className="shrink-0" style={{ height: tasksH }}>
        <TasksPanel />
      </div>
      <Palette />
      <Toasts />
      {keysOpen && (
        <ErrorBoundary name={t('cmd.help.keys')} onClose={() => useUI.getState().setKeys(false)}>
          <KeyboardModal />
        </ErrorBoundary>
      )}
      {helpTopic && (
        <ErrorBoundary name={t('help.title')} onClose={() => setHelp(null)}>
          <HelpModal />
        </ErrorBoundary>
      )}
      {diagOpen && (
        <ErrorBoundary name={t('help.diag')} onClose={() => useUI.getState().setDiag(false)}>
          <DiagnosticsModal />
        </ErrorBoundary>
      )}
      {imgOpen && (
        <ErrorBoundary name={t('cmd.gen.image')} onClose={() => setImg(false)}>
          <ImageGenModal insert={imgInsert} onClose={() => setImg(false)} />
        </ErrorBoundary>
      )}
      <ErrorBoundary name={t('prompt.textTitle')} onClose={() => useUI.getState().setTextPrompt(null)}>
        <TextPromptModal />
      </ErrorBoundary>
      <ErrorBoundary name={t('stt.title')} onClose={() => useUI.getState().setSttPrompt(null)}>
        <TranscribeModal />
      </ErrorBoundary>
      {onboarding && (
        <OnboardingModal
          onDone={() => {
            localStorage.setItem('vidgen_onboarded', '1');
            fetchHealth()
              .then((h) => localStorage.setItem('vidgen_seen', h.version))
              .catch(() => {});
            setOnboarding(false);
          }}
        />
      )}
    </div>
    </ErrorBoundary>
  );
}
