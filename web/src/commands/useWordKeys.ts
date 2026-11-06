// Правка выбранного слова реплики с клавиатуры: стрелки двигают, + и −
// меняют размер, C перебирает цвета, 0 возвращает слово к стилю реплики.
// Клавишу можно держать: изменения копятся и уходят командами не чаще, чем
// раз в FLUSH_MS, — превью успевает за рукой, а очередь команд не растёт.
import { useEffect } from 'react';
import { cueWordsOf, toBase } from '../api/types';
import { overlayOpen } from '../components/useEsc';
import { findClipInDoc, useProject } from '../store/project';
import { useView } from '../store/view';

const COLORS = ['', 'FFE600', '39FF14', '00E5FF', 'FF2D95', 'FF3B30', 'FFFFFF', '000000'];
const FLUSH_MS = 220;

interface Pending {
  clipId: string;
  index: number;
  scale: number;
  dx: number;
  dy: number;
  color: string;
}

export function useWordKeys(): void {
  useEffect(() => {
    let pending: Pending | null = null;
    let dirty = false;
    let lastFlush = 0;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let epoch = 0; // растёт с каждым нажатием: устаревший ответ не сбросит накопленное

    const locate = (clipId: string) => findClipInDoc(useProject.getState().doc, clipId);

    const load = (clipId: string, index: number): Pending | null => {
      const w = locate(clipId) && cueWordsOf(locate(clipId)!.clip)[index];
      if (!w) return null;
      return { clipId, index, scale: w.scale || 1, dx: w.dx || 0, dy: w.dy || 0, color: w.color || '' };
    };

    const flush = () => {
      if (timer) clearTimeout(timer);
      timer = null;
      if (!pending || !dirty) return;
      const p = pending;
      const found = locate(p.clipId);
      if (!found) return;
      dirty = false;
      lastFlush = Date.now();
      const at = epoch;
      void useProject
        .getState()
        .sendCommand('subtitle.setWord', {
          sequenceId: found.seqId,
          clipId: p.clipId,
          index: p.index,
          scale: Math.round(p.scale * 1000) / 1000,
          dx: Math.round(p.dx * 10000) / 10000,
          dy: Math.round(p.dy * 10000) / 10000,
          color: p.color,
        })
        .then(() => {
          // Клавиш с тех пор не было — дальше снова читаем слово из проекта
          // (там могла пройти отмена).
          if (at === epoch && !dirty) pending = null;
        });
    };

    const touch = () => {
      dirty = true;
      epoch += 1;
      const wait = FLUSH_MS - (Date.now() - lastFlush);
      if (wait <= 0) flush();
      else if (!timer) timer = setTimeout(flush, wait);
    };

    const onKey = (e: KeyboardEvent) => {
      const view = useView.getState();
      const sel = view.wordSel;
      if (!sel || overlayOpen() || e.ctrlKey || e.metaKey || e.altKey) return;
      const tgt = e.target as HTMLElement;
      if (['INPUT', 'TEXTAREA', 'SELECT'].includes(tgt.tagName) || tgt.isContentEditable) return;
      if (!pending || pending.clipId !== sel.clipId || pending.index !== sel.index) {
        flush();
        pending = load(sel.clipId, sel.index);
      }
      if (!pending) return;
      const p = pending;
      const step = e.shiftKey ? 0.02 : 0.005;
      const select = (index: number) => {
        const found = locate(sel.clipId);
        const words = found ? cueWordsOf(found.clip) : [];
        if (!found || words.length === 0) return;
        const i = (index + words.length) % words.length;
        flush();
        view.setWordSel({ clipId: sel.clipId, index: i });
        view.setCursor({ ticks: toBase(found.clip.range.start) + Math.max(0, words[i].start) + 600, timescale: 60000 });
      };
      switch (e.code) {
        case 'ArrowLeft':
          p.dx = Math.max(-1, p.dx - step);
          break;
        case 'ArrowRight':
          p.dx = Math.min(1, p.dx + step);
          break;
        case 'ArrowUp':
          p.dy = Math.max(-1, p.dy - step);
          break;
        case 'ArrowDown':
          p.dy = Math.min(1, p.dy + step);
          break;
        case 'Equal':
        case 'NumpadAdd':
          p.scale = Math.min(4, p.scale * 1.05);
          break;
        case 'Minus':
        case 'NumpadSubtract':
          p.scale = Math.max(0.3, p.scale / 1.05);
          break;
        case 'KeyC':
          if (e.repeat) {
            // Удержание не перебирает цвета, но и до команд монтажа не доходит.
            e.preventDefault();
            e.stopImmediatePropagation();
            return;
          }
          p.color = COLORS[(COLORS.indexOf(p.color) + 1) % COLORS.length];
          break;
        case 'Digit0':
        case 'Numpad0':
        case 'Backspace':
        case 'Delete':
          p.scale = 1;
          p.dx = 0;
          p.dy = 0;
          p.color = '';
          break;
        case 'Tab':
          e.preventDefault();
          e.stopImmediatePropagation();
          return select(sel.index + (e.shiftKey ? -1 : 1));
        case 'Escape':
          e.preventDefault();
          e.stopImmediatePropagation();
          flush();
          return view.setWordSel(null);
        default:
          return; // прочие клавиши — как обычно
      }
      // Клавиша наша: глобальные команды (курсор, удаление клипа) её не получат.
      e.preventDefault();
      e.stopImmediatePropagation();
      touch();
    };
    const onUp = () => flush();
    // Выбор слова живёт, пока работают в панели субтитров: клик в любом
    // другом месте (таймлайн, превью, инспектор) его снимает.
    const onDown = (e: PointerEvent) => {
      if (!useView.getState().wordSel) return;
      if (e.target instanceof Element && e.target.closest('[data-word-scope]')) return;
      flush();
      useView.getState().setWordSel(null);
    };

    window.addEventListener('keydown', onKey, true);
    window.addEventListener('keyup', onUp, true);
    window.addEventListener('pointerdown', onDown, true);
    return () => {
      flush();
      window.removeEventListener('keydown', onKey, true);
      window.removeEventListener('keyup', onUp, true);
      window.removeEventListener('pointerdown', onDown, true);
      useView.getState().setWordSel(null);
    };
  }, []);
}
