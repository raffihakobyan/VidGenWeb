// Глобальные горячие клавиши из реестра команд.
// В текстовых полях работает только палитра: Ctrl+Z там — отмена набора, а не
// правки на таймлайне. Под открытым окном команды монтажа молчат: Backspace
// по тексту справки не должен удалять клип за ней.
// Пробел (плеер) — везде, кроме набора текста: иначе после клика по кнопке
// фокус остаётся на ней и пробел уходит в кнопку, а не в play/pause.
import { useEffect } from 'react';
import { resolvedShortcuts } from './keymaps';
import { overlayOpen } from '../components/useEsc';
import { eventToShortcut, listCommands, runCommand } from './registry';

const ALWAYS = new Set(['palette.toggle', 'project.undo', 'project.redo']);

// Типы <input>, в которые не печатают: ползунок, галочка, цвет… Раньше любой
// INPUT считался набором текста, и после движения ползунка Ctrl+Z, пробел и
// Delete молчали, пока не кликнешь мимо.
const NON_TEXT_INPUTS = new Set(['range', 'checkbox', 'radio', 'color', 'file', 'button', 'submit', 'reset', 'image']);
const NAV_KEYS = new Set(['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End', 'PageUp', 'PageDown']);

function inputType(el: HTMLElement): string {
  return el.tagName === 'INPUT' ? (el as HTMLInputElement).type : '';
}

/** В элементе набирают текст — клавиши принадлежат ему целиком. */
function isTyping(el: HTMLElement): boolean {
  if (el.isContentEditable || el.tagName === 'TEXTAREA') return true;
  return el.tagName === 'INPUT' && !NON_TEXT_INPUTS.has(inputType(el));
}

/** Нужна ли эта клавиша самому элементу в фокусе (стрелки ползунку, Enter кнопке). */
function consumesKey(el: HTMLElement, e: KeyboardEvent): boolean {
  if (isTyping(el) || el.tagName === 'SELECT') return true;
  const nav = NAV_KEYS.has(e.key);
  const act = e.key === 'Enter' || e.key === ' ';
  switch (el.tagName) {
    case 'BUTTON':
      return act;
    case 'A':
      return e.key === 'Enter';
    case 'VIDEO':
    case 'AUDIO':
      return nav || act;
    case 'INPUT':
      return inputType(el) === 'range' ? nav : nav || act;
    default:
      return false;
  }
}

/** Пробел здесь печатает или переключает — плеер не трогаем. */
function spaceIsNative(el: HTMLElement): boolean {
  if (isTyping(el) || el.tagName === 'SELECT') return true;
  return el.tagName === 'INPUT' && inputType(el) !== 'range';
}

export function useKeyboard(): void {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement;
      const typing = isTyping(target);
      const modal = overlayOpen();
      const shortcut = eventToShortcut(e);
      for (const cmd of listCommands()) {
        if (resolvedShortcuts(cmd.id, cmd.shortcuts).includes(shortcut)) {
          if ((typing || modal) && cmd.id !== 'palette.toggle') continue;
          if (cmd.id === 'player.toggle') {
            if (spaceIsNative(target)) continue;
            e.preventDefault();
            if (!e.repeat) void runCommand(cmd.id);
            return;
          }
          if (consumesKey(target, e) && !ALWAYS.has(cmd.id)) continue;
          e.preventDefault();
          void runCommand(cmd.id);
          return;
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
}
