// Редактор клавиш: пресет + свои поверх, конфликты подсвечены (§4.4).
import { useState } from 'react';
import {
  findConflicts,
  formatShortcut,
  KEYMAP_NAMES,
  KEYMAPS,
  resolvedShortcuts,
  useKeymap,
  type KeymapId,
} from '../commands/keymaps';
import { eventToShortcut, listCommands } from '../commands/registry';
import { useT } from '../i18n';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';

export function KeyboardModal() {
  const t = useT();
  const setKeys = useUI((s) => s.setKeys);
  const preset = useKeymap((s) => s.preset);
  const setPreset = useKeymap((s) => s.setPreset);
  const custom = useKeymap((s) => s.custom);
  const setCustom = useKeymap((s) => s.setCustom);
  const resetCustom = useKeymap((s) => s.resetCustom);
  const [recording, setRecording] = useState<string | null>(null);
  useEsc(() => {
    if (!recording) setKeys(false);
  });
  const dialog = useDialog<HTMLDivElement>(t('kb.title'));

  const cmds = listCommands().filter((c) => c.palette !== false);
  const conflicts = findConflicts(
    cmds.map((c) => c.id),
    (id) => resolvedShortcuts(id, cmds.find((c) => c.id === id)?.shortcuts),
  );

  const onKeyDown = (e: React.KeyboardEvent, id: string) => {
    e.preventDefault();
    e.stopPropagation();
    if (e.key === 'Escape') {
      setRecording(null);
      return;
    }
    const sc = eventToShortcut(e.nativeEvent);
    // Голые модификаторы — не комбинация.
    if (['ctrl', 'alt', 'shift'].includes(sc) || sc === '') return;
    setCustom(id, [sc]);
    setRecording(null);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/60 p-4"
      onClick={() => setKeys(false)}
    >
      <div
        {...dialog}
        className="w-[520px] rounded-lg border border-edge bg-panel p-4 outline-none"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-3 flex items-center gap-2">
          <h3 className="font-semibold">⌨ {t('kb.title')}</h3>
          <span className="flex-1" />
          <label className="text-xs text-gray-500">
            {t('kb.preset')}{' '}
            <select
              value={preset}
              onChange={(e) => setPreset(e.target.value as KeymapId)}
              className="rounded border border-edge bg-panel2 px-1.5 py-1"
            >
              {(Object.keys(KEYMAPS) as KeymapId[]).map((k) => (
                <option key={k} value={k}>
                  {KEYMAP_NAMES[k]}
                </option>
              ))}
            </select>
          </label>
          <button onClick={() => setKeys(false)} aria-label={t('common.close')} className="text-gray-500 hover:text-gray-300">
            ✕
          </button>
        </div>
        <ul className="max-h-[50vh] space-y-1 overflow-y-auto">
          {cmds.map((cmd) => {
            const keys = resolvedShortcuts(cmd.id, cmd.shortcuts);
            const isCustom = !!custom[cmd.id];
            const conflict = conflicts.includes(cmd.id);
            return (
              <li
                key={cmd.id}
                className={`flex items-center gap-2 rounded border px-2 py-1.5 ${conflict ? 'border-bad' : 'border-edge'}`}
              >
                <span className="min-w-0 flex-1 truncate text-xs">
                  {t(cmd.longTitleKey ?? cmd.titleKey)}
                  {isCustom && <span className="ml-1 text-[10px] text-accent">({t('kb.custom')})</span>}
                  {conflict && <span className="ml-1 text-[10px] text-bad">{t('kb.conflict')}</span>}
                </span>
                {recording === cmd.id ? (
                  <input
                    autoFocus
                    placeholder={t('kb.press')}
                    onKeyDown={(e) => onKeyDown(e, cmd.id)}
                    onBlur={() => setRecording(null)}
                    className="w-44 rounded border border-accent bg-panel2 px-1.5 py-0.5 font-mono text-[11px] outline-none"
                  />
                ) : (
                  <>
                    <span className="font-mono text-[11px] text-gray-400">
                      {keys.map(formatShortcut).join(' / ') || '—'}
                    </span>
                    <button
                      onClick={() => setRecording(cmd.id)}
                      className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
                    >
                      {t('kb.record')}
                    </button>
                    {isCustom && (
                      <button
                        onClick={() => resetCustom(cmd.id)}
                        className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
                      >
                        {t('kb.resetOne')}
                      </button>
                    )}
                  </>
                )}
              </li>
            );
          })}
        </ul>
        <div className="mt-3 flex justify-end">
          <button
            onClick={() => resetCustom()}
            className="rounded border border-edge px-2 py-1 text-xs hover:border-accent"
          >
            {t('kb.reset')}
          </button>
        </div>
      </div>
    </div>
  );
}
