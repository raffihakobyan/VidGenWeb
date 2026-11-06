// Встроенные команды: служебные + монтаж W1.
import { clipsOf, toBase } from '../api/types';
import { t } from '../i18n';
import { useJobs } from '../store/jobs';
import { useLibrary } from '../store/library';
import { usePlayer } from '../store/player';
import { findClipInDoc, useProject } from '../store/project';
import { useUI } from '../store/ui';
import { useView } from '../store/view';
import { cursorPoint, insertAssetAt, resolveTrack, voiceoverSelectedCue } from './insert';
import { registerCommand, setExplainer } from './registry';
import { openTranscribePrompt, selectedAudioTargets } from './transcribe';

/** Точка правого клика: ставит таймлайн перед открытием меню, забирает команда. */
let menuPoint: { seqId: string; trackId: string; ticks: number } | null = null;

export function setMenuPoint(p: { seqId: string; trackId: string; ticks: number } | null): void {
  menuPoint = p;
}

function takeMenuPoint(seqId: string): { seqId: string; trackId: string; ticks: number } {
  const p = menuPoint && menuPoint.seqId === seqId ? menuPoint : cursorPoint(seqId);
  menuPoint = null;
  return p;
}

function needProject(): string | null {
  return useProject.getState().doc ? null : t('err.noProject');
}

function selectedClip(): { seqId: string; trackId: string; clipId: string } | null {
  const doc = useProject.getState().doc;
  const sel = useView.getState().selection;
  if (!doc || sel.length !== 1) return null;
  const found = findClipInDoc(doc, sel[0]);
  if (!found) return null;
  return { seqId: found.seqId, trackId: found.trackId, clipId: found.clip.id };
}

export function registerBuiltinCommands(): void {
  setExplainer((reason) => useUI.getState().pushToast({ message: reason }));
  registerCommand({
    id: 'palette.toggle',
    titleKey: 'cmd.palette.toggle',
    shortcuts: ['ctrl+k'],
    run: () => useUI.getState().setPalette(!useUI.getState().paletteOpen),
  });
  registerCommand({
    id: 'jobs.refresh',
    titleKey: 'cmd.jobs.refresh',
    run: () => useJobs.getState().refresh(),
  });
  registerCommand({
    id: 'project.new',
    titleKey: 'cmd.project.new',
    run: () => useUI.getState().setNewProj(true),
  });
  registerCommand({
    id: 'export.open',
    titleKey: 'cmd.export.open',
    available: needProject,
    run: () => useUI.getState().setExp(true),
  });
  registerCommand({
    id: 'providers.open',
    titleKey: 'cmd.providers.open',
    run: () => useUI.getState().setProv(true),
  });
  registerCommand({
    id: 'project.undo',
    titleKey: 'cmd.project.undo',
    shortcuts: ['ctrl+z'],
    available: needProject,
    run: () => useProject.getState().undo(),
  });
  registerCommand({
    id: 'project.redo',
    titleKey: 'cmd.project.redo',
    shortcuts: ['ctrl+shift+z', 'ctrl+y'],
    available: needProject,
    run: () => useProject.getState().redo(),
  });
  registerCommand({
    id: 'project.rename',
    titleKey: 'cmd.project.rename',
    available: needProject,
    run: async () => {
      const cur = useProject.getState().doc?.project.name ?? '';
      const name = window.prompt(t('cmd.project.rename'), cur)?.trim();
      if (!name || name === cur) return;
      if (await useProject.getState().sendCommand('project.rename', { name })) {
        await useProject.getState().refreshList();
      }
    },
  });
  registerCommand({
    id: 'project.delete',
    titleKey: 'cmd.project.delete',
    available: needProject,
    run: async () => {
      const { projectId, doc } = useProject.getState();
      if (!projectId) return;
      if (!window.confirm(t('cmd.project.deleteConfirm', { name: doc?.project.name ?? '' }))) return;
      usePlayer.getState().stop();
      useView.getState().setSelection([]);
      useView.getState().setTrackSelection([]);
      await useProject.getState().remove(projectId);
    },
  });
  registerCommand({
    id: 'help.about',
    titleKey: 'cmd.help.about',
    run: () => useUI.getState().pushToast({ message: t('about.text') }),
  });
  registerCommand({
    id: 'help.keys',
    titleKey: 'cmd.help.keys',
    run: () => useUI.getState().setKeys(true),
  });
  registerCommand({
    id: 'help.open',
    titleKey: 'cmd.help.open',
    shortcuts: ['f1'],
    run: () => useUI.getState().setHelp('basics'),
  });
  registerCommand({
    id: 'help.diagnostics',
    titleKey: 'help.diag',
    run: () => useUI.getState().setDiag(true),
  });
  registerCommand({
    id: 'player.toggle',
    titleKey: 'cmd.player.toggle',
    shortcuts: ['space'],
    available: needProject,
    run: () => {
      const p = usePlayer.getState();
      if (p.mode === 'scrub') void p.play();
      else p.stop();
    },
  });

  // --- Монтаж W1 ---

  registerCommand({
    id: 'timeline.split',
    titleKey: 'cmd.timeline.split',
    shortcuts: ['s'],
    available: () => {
      if (needProject()) return needProject();
      const sel = selectedClip();
      if (!sel) return t('err.noSelection');
      const doc = useProject.getState().doc;
      const found = findClipInDoc(doc, sel.clipId);
      if (!found) return t('err.noSelection');
      const cur = toBase(useView.getState().cursor);
      const s = toBase(found.clip.range.start);
      const e = s + toBase(found.clip.range.dur);
      if (cur <= s || cur >= e) return t('err.cursorOutside');
      return null;
    },
    run: async () => {
      const sel = selectedClip();
      if (!sel) return;
      const cur = toBase(useView.getState().cursor);
      await useProject.getState().sendCommand('clip.split', {
        sequenceId: sel.seqId,
        clipId: sel.clipId,
        atTicks: cur,
      });
    },
  });
  registerCommand({
    id: 'timeline.splitAll',
    titleKey: 'cmd.timeline.splitAll',
    shortcuts: ['shift+s'],
    available: needProject,
    run: async () => {
      const doc = useProject.getState().doc;
      if (!doc?.sequences[0]) return;
      const cur = toBase(useView.getState().cursor);
      await useProject.getState().sendCommand('clip.splitAll', {
        sequenceId: doc.sequences[0].id,
        atTicks: cur,
      });
    },
  });
  registerCommand({
    id: 'timeline.delete',
    titleKey: 'cmd.timeline.delete',
    shortcuts: ['delete', 'backspace'],
    available: () => {
      if (needProject()) return needProject();
      return selectedClip() ? null : t('err.noSelection');
    },
    run: async () => {
      const sel = selectedClip();
      if (!sel) return;
      const ok = await useProject.getState().sendCommand('clip.remove', {
        sequenceId: sel.seqId,
        clipId: sel.clipId,
      });
      if (ok) useView.getState().setSelection([]);
    },
  });
  registerCommand({
    id: 'timeline.addSelected',
    titleKey: 'cmd.timeline.addSelected',
    available: () => {
      if (needProject()) return needProject();
      return useLibrary.getState().selectedId ? null : t('err.noAsset');
    },
    run: () => addAssetToTimeline(),
  });

  // --- Контекстное меню таймлайна: вставка в точку + генерация ---

  registerCommand({
    id: 'timeline.addAssetAt',
    titleKey: 'cmd.timeline.addAt',
    available: () => {
      if (needProject()) return needProject();
      return useLibrary.getState().selectedId ? null : t('err.noAsset');
    },
    run: () => {
      const doc = useProject.getState().doc;
      if (!doc?.sequences[0]) return;
      void insertAssetAt(takeMenuPoint(doc.sequences[0].id));
    },
  });
  let promptNonce = 0;
  const openPrompt = (kind: 'text' | 'sub' | 'voice') => () => {
    const doc = useProject.getState().doc;
    if (!doc?.sequences[0]) return;
    promptNonce += 1;
    useUI.getState().setTextPrompt({ kind, point: takeMenuPoint(doc.sequences[0].id), nonce: promptNonce });
  };
  registerCommand({
    id: 'timeline.addTextAt',
    titleKey: 'cmd.timeline.addText',
    available: needProject,
    run: openPrompt('text'),
  });
  registerCommand({
    id: 'timeline.addSubAt',
    titleKey: 'cmd.timeline.addSub',
    available: needProject,
    run: openPrompt('sub'),
  });
  registerCommand({
    id: 'gen.voiceover.text',
    titleKey: 'cmd.gen.voiceText',
    available: needProject,
    run: openPrompt('voice'),
  });
  registerCommand({
    id: 'gen.image.open',
    titleKey: 'cmd.gen.image',
    available: needProject,
    run: () => {
      const { projectId, doc } = useProject.getState();
      if (!projectId || !doc?.sequences[0]) return;
      const seq = doc.sequences[0];
      const p = takeMenuPoint(seq.id);
      const track = resolveTrack(seq, 'image', p.trackId || undefined);
      useUI.getState().setImgInsert(
        track ? { projectId, seqId: seq.id, trackId: track.id, atTicks: p.ticks } : null,
      );
      useUI.getState().setImg(true);
    },
  });
  registerCommand({
    id: 'gen.voiceover.cue',
    titleKey: 'cmd.gen.voiceCue',
    available: () => {
      if (needProject()) return needProject();
      const doc = useProject.getState().doc;
      const sel = useView.getState().selection;
      if (!doc || sel.length !== 1) return t('err.noSelection');
      const found = findClipInDoc(doc, sel[0]);
      if (!found || (found.clip.kind !== 'subtitle' && found.clip.kind !== 'text'))
        return t('voice.noTextCue');
      if (!found.clip.text?.trim()) return t('voice.noTextCue');
      return null;
    },
    run: () => voiceoverSelectedCue(),
  });
  registerCommand({
    id: 'pipe.open',
    titleKey: 'cmd.pipe.open',
    run: () => useUI.getState().setPipe(true),
  });

  // --- Дорожки (правый клик по заголовку / мультивыбор) ---

  registerCommand({
    id: 'track.muteSelected',
    titleKey: 'cmd.track.muteSelected',
    longTitleKey: 'cmd.track.muteSelected.long',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length ? null : t('err.noTrackSelection');
    },
    run: () => void trackBulk('track.setMuted', { muted: true }),
  });
  registerCommand({
    id: 'track.unmuteSelected',
    titleKey: 'cmd.track.unmuteSelected',
    longTitleKey: 'cmd.track.unmuteSelected.long',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length ? null : t('err.noTrackSelection');
    },
    run: () => void trackBulk('track.setMuted', { muted: false }),
  });
  registerCommand({
    id: 'track.lockSelected',
    titleKey: 'cmd.track.lockSelected',
    longTitleKey: 'cmd.track.lockSelected.long',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length ? null : t('err.noTrackSelection');
    },
    run: () => void trackBulk('track.setLocked', { locked: true }),
  });
  registerCommand({
    id: 'track.unlockSelected',
    titleKey: 'cmd.track.unlockSelected',
    longTitleKey: 'cmd.track.unlockSelected.long',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length ? null : t('err.noTrackSelection');
    },
    run: () => void trackBulk('track.setLocked', { locked: false }),
  });
  registerCommand({
    id: 'track.transcribe',
    titleKey: 'cmd.track.transcribe',
    available: () => {
      if (needProject()) return needProject();
      if (selectedAudioTargets().targets.length) return null;
      const v = useView.getState();
      if (!v.trackSelection.length && !v.selection.length) return t('cmd.track.transcribeNeedSel');
      return t('cmd.track.transcribeNeedAudio');
    },
    run: () => openTranscribePrompt(selectedAudioTargets()),
  });
  registerCommand({
    id: 'track.addBelow',
    titleKey: 'cmd.track.addBelow',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length ? null : t('err.noTrackSelection');
    },
    run: () => {
      const doc = useProject.getState().doc;
      const sel = useView.getState().trackSelection;
      if (!doc?.sequences[0] || !sel.length) return;
      const seq = doc.sequences[0];
      const lastIdx = sel.reduce((acc, id) => {
        const i = seq.tracks.findIndex((tr) => tr.id === id);
        return Math.max(acc, i);
      }, -1);
      const kind = seq.tracks[lastIdx]?.kind ?? 'video';
      void useProject.getState().sendCommand('track.add', {
        sequenceId: seq.id,
        kind,
        atIndex: lastIdx + 1,
      });
    },
  });
  registerCommand({
    id: 'track.rename',
    titleKey: 'cmd.track.rename',
    longTitleKey: 'cmd.track.rename.long',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length === 1 ? null : t('err.oneTrack');
    },
    run: () => {
      const doc = useProject.getState().doc;
      const sel = useView.getState().trackSelection;
      if (!doc?.sequences[0] || sel.length !== 1) return;
      const tr = doc.sequences[0].tracks.find((x) => x.id === sel[0]);
      if (!tr) return;
      const name = window.prompt(t('cmd.track.rename'), tr.name);
      if (name?.trim()) {
        void useProject.getState().sendCommand('track.rename', {
          sequenceId: doc.sequences[0].id,
          trackId: tr.id,
          name: name.trim(),
        });
      }
    },
  });
  registerCommand({
    id: 'track.remove',
    titleKey: 'cmd.track.remove',
    available: () => {
      if (needProject()) return needProject();
      return useView.getState().trackSelection.length ? null : t('err.noTrackSelection');
    },
    run: () => {
      const doc = useProject.getState().doc;
      const sel = useView.getState().trackSelection;
      if (!doc?.sequences[0] || !sel.length) return;
      const names = sel.map(
        (id) => doc.sequences[0].tracks.find((tr) => tr.id === id)?.name ?? id,
      );
      if (!window.confirm(t('cmd.track.removeConfirm', { names: names.join(', ') }))) return;
      void useProject.getState().sendCommand('track.remove', {
        sequenceId: doc.sequences[0].id,
        trackIds: sel,
      });
      useView.getState().setTrackSelection([]);
    },
  });

  // --- Курсор (только клавиши) ---

  const step = (dir: 1 | -1, big: boolean) => () => {
    const doc = useProject.getState().doc;
    const fps = doc?.project.fps || 30;
    const frame = Math.round(60000 / fps);
    const cur = toBase(useView.getState().cursor);
    const next = Math.max(0, cur + dir * (big ? 60000 : frame));
    useView.getState().setCursor({ ticks: next, timescale: 60000 });
  };
  registerCommand({
    id: 'cursor.back', titleKey: 'cmd.timeline.split', shortcuts: ['arrowleft'],
    palette: false, available: needProject, run: step(-1, false),
  });
  registerCommand({
    id: 'cursor.fwd', titleKey: 'cmd.timeline.split', shortcuts: ['arrowright'],
    palette: false, available: needProject, run: step(1, false),
  });
  registerCommand({
    id: 'cursor.jumpBack', titleKey: 'cmd.timeline.split', shortcuts: ['shift+arrowleft'],
    palette: false, available: needProject, run: step(-1, true),
  });
  registerCommand({
    id: 'cursor.jumpFwd', titleKey: 'cmd.timeline.split', shortcuts: ['shift+arrowright'],
    palette: false, available: needProject, run: step(1, true),
  });
}

/** Bulk-команда на все выбранные дорожки (одна undo-единица). */
async function trackBulk(name: string, extra: Record<string, unknown>): Promise<void> {
  const doc = useProject.getState().doc;
  const sel = useView.getState().trackSelection;
  if (!doc?.sequences[0] || !sel.length) return;
  await useProject.getState().sendCommand(name, {
    sequenceId: doc.sequences[0].id,
    trackIds: sel,
    ...extra,
  });
}

/** Добавить выбранный в библиотеке файл в конец подходящей дорожки. */
export async function addAssetToTimeline(): Promise<void> {
  const doc = useProject.getState().doc;
  const assetId = useLibrary.getState().selectedId;
  const asset = useLibrary.getState().items.find((a) => a.id === assetId);
  if (!doc || !asset) return;
  const seq = doc.sequences[0];
  if (!seq) return;
  // Уже на таймлайне? Не дублировать (генерация могла вставить автоматически).
  for (const tr of seq.tracks) {
    for (const c of clipsOf(tr)) {
      if (c.assetId === asset.id) {
        useUI.getState().pushToast({ message: t('lib.alreadyOnTimeline') });
        return;
      }
    }
  }
  const wantTrack = asset.kind === 'audio' ? 'audio' : 'video';
  let track = seq.tracks.find((tr) => tr.kind === wantTrack && !tr.locked);
  if (!track) track = seq.tracks.find((tr) => tr.kind === wantTrack);
  if (!track) {
    useUI.getState().pushToast({ message: t('err.noProject') });
    return;
  }
  await useProject.getState().sendCommand('clip.add', {
    sequenceId: seq.id,
    trackId: track.id,
    assetId: asset.id,
    name: asset.name,
    mode: 'insert',
  });
}
