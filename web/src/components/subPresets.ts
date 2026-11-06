// Готовые стили субтитров — десять ходовых сочетаний для вертикальных роликов.
// Пресет — полный стиль (без шрифта и позиции: их выбор остаётся за человеком).
import type { MsgKey } from '../i18n';
import type { SubStyle } from '../api/types';

export interface SubPreset {
  id: string;
  nameKey: MsgKey;
  /** Цвета образца на кнопке: фон плашки, текст, выделенное слово. */
  swatch: { bg: string; text: string; accent: string; accentBg?: string };
  style: SubStyle;
}

const base = { sizePx: 64, outline: 5, outlineColor: '000000', color: 'FFFFFF', uppercase: true, bold: true };

export const SUB_PRESETS: SubPreset[] = [
  {
    id: 'classic',
    nameKey: 'subp.classic',
    swatch: { bg: '', text: 'FFFFFF', accent: 'FFFFFF' },
    style: { sizePx: 54, outline: 3, outlineColor: '000000', color: 'FFFFFF' },
  },
  {
    id: 'yellow',
    nameKey: 'subp.yellow',
    swatch: { bg: '', text: 'FFFFFF', accent: 'FFE600' },
    style: { ...base, wordsPerScreen: 4, active: { mode: 'color', color: 'FFE600', effect: 'pop', scale: 1.2 } },
  },
  {
    id: 'green',
    nameKey: 'subp.green',
    swatch: { bg: '', text: 'FFFFFF', accent: '39FF14' },
    style: { ...base, wordsPerScreen: 3, active: { mode: 'color', color: '39FF14', effect: 'zoom', scale: 1.2 } },
  },
  {
    id: 'red',
    nameKey: 'subp.red',
    swatch: { bg: '', text: 'FFFFFF', accent: 'FF3B30' },
    style: {
      ...base,
      sizePx: 76,
      outline: 7,
      wordsPerScreen: 2,
      active: { mode: 'color', color: 'FF3B30', effect: 'pop', scale: 1.3 },
    },
  },
  {
    id: 'pink',
    nameKey: 'subp.pink',
    swatch: { bg: '', text: 'FFFFFF', accent: 'FF2D95' },
    style: { ...base, wordsPerScreen: 4, active: { mode: 'color', color: 'FF2D95', effect: 'lift' } },
  },
  {
    id: 'ice',
    nameKey: 'subp.ice',
    swatch: { bg: '0B1E3A', text: 'FFFFFF', accent: '00E5FF' },
    style: {
      sizePx: 58,
      outline: 0,
      color: 'FFFFFF',
      bold: true,
      wordsPerScreen: 5,
      box: { color: '0B1E3A', opacity: 0.8, radius: 22, padX: 26, padY: 14 },
      active: { mode: 'color', color: '00E5FF', effect: 'zoom', scale: 1.12 },
    },
  },
  {
    id: 'dark',
    nameKey: 'subp.dark',
    swatch: { bg: '000000', text: 'FFFFFF', accent: 'FFE600' },
    style: {
      sizePx: 56,
      outline: 0,
      color: 'FFFFFF',
      bold: true,
      wordsPerScreen: 5,
      box: { color: '000000', opacity: 0.65, radius: 18, padX: 24, padY: 12 },
      active: { mode: 'color', color: 'FFE600' },
    },
  },
  {
    id: 'purple',
    nameKey: 'subp.purple',
    swatch: { bg: '', text: 'FFFFFF', accent: 'FFFFFF', accentBg: '7C3AED' },
    style: {
      ...base,
      outline: 4,
      wordsPerScreen: 4,
      active: { mode: 'box', color: 'FFFFFF', boxColor: '7C3AED', boxOpacity: 1, boxRadius: 14 },
    },
  },
  {
    id: 'marker',
    nameKey: 'subp.marker',
    swatch: { bg: '', text: 'FFFFFF', accent: '000000', accentBg: 'FFD60A' },
    style: {
      ...base,
      outline: 4,
      wordsPerScreen: 3,
      active: { mode: 'box', color: '000000', boxColor: 'FFD60A', boxOpacity: 1, boxRadius: 10, effect: 'pop', scale: 1.15 },
    },
  },
  {
    id: 'paper',
    nameKey: 'subp.paper',
    swatch: { bg: 'FFFFFF', text: '111111', accent: 'FFFFFF', accentBg: 'FF5A1F' },
    style: {
      sizePx: 56,
      outline: 0,
      color: '111111',
      bold: true,
      wordsPerScreen: 4,
      box: { color: 'FFFFFF', opacity: 0.95, radius: 20, padX: 24, padY: 12 },
      active: { mode: 'box', color: 'FFFFFF', boxColor: 'FF5A1F', boxOpacity: 1, boxRadius: 12 },
    },
  },
];
