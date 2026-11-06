// Раскладки горячих клавиш (§4.4): VidGen, CapCut, Filmora, Premiere Pro,
// Final Cut Pro + свои поверх любого пресета. Конфликты подсвечиваются.
// Пресеты сторонних редакторов — приближение по основным командам монтажа.
import { create } from 'zustand';

export type KeymapId = 'vidgen' | 'capcut' | 'filmora' | 'premiere' | 'finalcut';

export const KEYMAP_NAMES: Record<KeymapId, string> = {
  vidgen: 'VidGen',
  capcut: 'CapCut',
  filmora: 'Filmora',
  premiere: 'Premiere Pro',
  finalcut: 'Final Cut Pro',
};

type Keys = Record<string, string[]>;

const BASE: Keys = {
  'palette.toggle': ['ctrl+k'],
  'project.undo': ['ctrl+z'],
  'project.redo': ['ctrl+shift+z', 'ctrl+y'],
  'player.toggle': ['space'],
  'cursor.back': ['arrowleft'],
  'cursor.fwd': ['arrowright'],
  'cursor.jumpBack': ['shift+arrowleft'],
  'cursor.jumpFwd': ['shift+arrowright'],
};

export const KEYMAPS: Record<KeymapId, Keys> = {
  vidgen: {
    ...BASE,
    'timeline.split': ['s'],
    'timeline.splitAll': ['shift+s'],
    'timeline.delete': ['delete', 'backspace'],
  },
  capcut: {
    ...BASE,
    'timeline.split': ['ctrl+b'],
    'timeline.splitAll': ['ctrl+shift+b'],
    'timeline.delete': ['delete'],
  },
  filmora: {
    ...BASE,
    'timeline.split': ['ctrl+b'],
    'timeline.splitAll': ['ctrl+shift+b'],
    'timeline.delete': ['delete'],
  },
  premiere: {
    ...BASE,
    'timeline.split': ['c'],
    'timeline.splitAll': ['shift+c'],
    'timeline.delete': ['delete', 'backspace'],
  },
  finalcut: {
    ...BASE,
    'timeline.split': ['ctrl+b'],
    'timeline.splitAll': ['ctrl+shift+b'],
    'timeline.delete': ['delete', 'backspace'],
  },
};

interface KeymapState {
  preset: KeymapId;
  custom: Record<string, string[]>;
  setPreset: (p: KeymapId) => void;
  setCustom: (id: string, keys: string[]) => void;
  resetCustom: (id?: string) => void;
}

function load(): { preset: KeymapId; custom: Record<string, string[]> } {
  try {
    const raw = localStorage.getItem('vidgen_keymap');
    if (raw) {
      const v = JSON.parse(raw) as { preset?: KeymapId; custom?: Record<string, string[]> };
      if (v.preset && KEYMAPS[v.preset]) {
        return { preset: v.preset, custom: v.custom ?? {} };
      }
    }
  } catch { /* noop */ }
  return { preset: 'vidgen', custom: {} };
}

function save(preset: KeymapId, custom: Record<string, string[]>) {
  localStorage.setItem('vidgen_keymap', JSON.stringify({ preset, custom }));
}

export const useKeymap = create<KeymapState>((set) => {
  const initial = load();
  return {
    ...initial,
    setPreset: (preset) =>
      set((s) => {
        save(preset, s.custom);
        return { preset };
      }),
    setCustom: (id, keys) =>
      set((s) => {
        const custom = { ...s.custom, [id]: keys };
        save(s.preset, custom);
        return { custom };
      }),
    resetCustom: (id) =>
      set((s) => {
        const custom = { ...s.custom };
        if (id) delete custom[id];
        else for (const k of Object.keys(custom)) delete custom[k];
        save(s.preset, custom);
        return { custom };
      }),
  };
});

/** Итоговые клавиши команды: свои → пресет → дефолт регистрации. */
export function resolvedShortcuts(cmdId: string, fallback?: string[]): string[] {
  const { preset, custom } = useKeymap.getState();
  if (custom[cmdId]) return custom[cmdId];
  if (KEYMAPS[preset][cmdId]) return KEYMAPS[preset][cmdId];
  return fallback ?? [];
}

/** Конфликты: шорткат → команды (больше одной). */
export function findConflicts(ids: string[], shortcutsOf: (id: string) => string[]): string[] {
  const byKey = new Map<string, string[]>();
  for (const id of ids) {
    for (const k of shortcutsOf(id)) {
      const list = byKey.get(k) ?? [];
      list.push(id);
      byKey.set(k, list);
    }
  }
  const out: string[] = [];
  for (const [, list] of byKey) {
    if (list.length > 1) out.push(...list);
  }
  return [...new Set(out)];
}

const IS_MAC = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

const KEY_NAMES: Record<string, string> = {
  arrowleft: '←',
  arrowright: '→',
  arrowup: '↑',
  arrowdown: '↓',
  space: 'Space',
  enter: 'Enter',
  escape: 'Esc',
  delete: 'Del',
  backspace: '⌫',
  tab: 'Tab',
  home: 'Home',
  end: 'End',
};

/**
 * Клавиши для показа человеку: «ctrl+shift+z» → «⇧⌘Z» на Mac и «Ctrl+Shift+Z»
 * на остальных. В нотации реестра ctrl — это Ctrl или ⌘ (см. eventToShortcut).
 */
export function formatShortcut(sc: string): string {
  const parts = sc.split('+');
  const key = parts.pop() ?? '';
  const name = KEY_NAMES[key] ?? (key.length === 1 ? key.toUpperCase() : key.charAt(0).toUpperCase() + key.slice(1));
  if (IS_MAC) {
    const mods = (parts.includes('alt') ? '⌥' : '') + (parts.includes('shift') ? '⇧' : '') + (parts.includes('ctrl') ? '⌘' : '');
    return mods + name;
  }
  const mods = parts.map((m) => m.charAt(0).toUpperCase() + m.slice(1));
  return [...mods, name].join('+');
}
