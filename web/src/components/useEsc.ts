// Закрытие оверлеев по Esc (доступность). Оверлеи складываются в стек:
// Esc получает только верхний (палитра поверх справки закрывает палитру).
// Слушаем на всплытии и уступаем вложенным обработчикам: поле записи клавиши
// или открытый список внутри окна гасят событие сами (preventDefault) —
// раньше перехват на погружении отбирал у них Esc и закрывал всё окно.
import { useEffect, useRef } from 'react';

const stack: { current: () => void }[] = [];

/** Открыт ли хоть один оверлей (модалка, контекстное меню). */
export function overlayOpen(): boolean {
  return stack.length > 0;
}

if (typeof window !== 'undefined') {
  window.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || e.defaultPrevented || stack.length === 0) return;
    e.preventDefault();
    stack[stack.length - 1].current();
  });
}

export function useEsc(onClose: () => void): void {
  const ref = useRef(onClose);
  useEffect(() => {
    ref.current = onClose;
  });
  useEffect(() => {
    stack.push(ref);
    return () => {
      const i = stack.lastIndexOf(ref);
      if (i >= 0) stack.splice(i, 1);
    };
  }, []);
}

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/**
 * Свойства окна-диалога: роль и имя для экранных читалок и работа с фокусом —
 * при открытии он уходит в окно, Tab ходит по кругу внутри, при закрытии
 * возвращается туда, откуда окно открыли. Без этого Tab уводил под затемнение,
 * а после закрытия фокус терялся.
 */
export function useDialog<T extends HTMLElement>(label: string) {
  const ref = useRef<T>(null);
  useEffect(() => {
    const el = ref.current;
    const prev = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (el && !el.contains(document.activeElement)) el.focus({ preventScroll: true });
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Tab' || !el) return;
      const items = [...el.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((x) => x.offsetParent !== null);
      if (items.length === 0) {
        e.preventDefault();
        return;
      }
      const first = items[0];
      const last = items[items.length - 1];
      const cur = document.activeElement;
      if (e.shiftKey && (cur === first || cur === el)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && cur === last) {
        e.preventDefault();
        first.focus();
      }
    };
    el?.addEventListener('keydown', onKey);
    return () => {
      el?.removeEventListener('keydown', onKey);
      // Возвращаем, только если фокус остался «нигде»: окно могло передать его дальше само.
      const cur = document.activeElement;
      if (prev?.isConnected && (!cur || cur === document.body)) prev.focus({ preventScroll: true });
    };
  }, []);
  return { ref, role: 'dialog', 'aria-modal': true, 'aria-label': label, tabIndex: -1 } as const;
}
