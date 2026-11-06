// t(): форматные строки с параметрами {name} (§19).
// Языки hy/ru/en полноценно; переключатель — в TopBar, выбор хранится локально.
import { create } from 'zustand';
import { setHttpFailedText } from '../api/client';
import { en } from './en';
import { hy } from './hy';
import { ru, type RuKey } from './ru';

export type MsgKey = RuKey;
export type Lang = 'ru' | 'en' | 'hy';

const dicts: Record<Lang, Record<MsgKey, string>> = { ru, en, hy };

export const langNames: Record<Lang, string> = {
  ru: 'Рус',
  en: 'Eng',
  hy: 'Հայ',
};

interface LangState {
  lang: Lang;
  setLang: (l: Lang) => void;
}

function initialLang(): Lang {
  const saved = localStorage.getItem('vidgen_lang');
  if (saved === 'en' || saved === 'hy' || saved === 'ru') return saved;
  return 'ru';
}

export const useLang = create<LangState>((set) => ({
  lang: initialLang(),
  setLang: (lang) => {
    localStorage.setItem('vidgen_lang', lang);
    set({ lang });
  },
}));

/** Подписка на язык — компонент перерисуется при смене. */
export function useT(): (key: MsgKey, params?: Record<string, string | number>) => string {
  const lang = useLang((s) => s.lang);
  return (key, params) => {
    let s: string = dicts[lang][key] ?? ru[key] ?? key;
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        s = s.replaceAll(`{${k}}`, String(v));
      }
    }
    return s;
  };
}

/** Вне React (команды): читает текущий язык без подписки. */
export function t(key: MsgKey, params?: Record<string, string | number>): string {
  const lang = useLang.getState().lang;
  let s: string = dicts[lang][key] ?? ru[key] ?? key;
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      s = s.replaceAll(`{${k}}`, String(v));
    }
  }
  return s;
}

// Язык документа — для экранных читалок и переносов (lang в index.html — ru).
document.documentElement.lang = useLang.getState().lang;
useLang.subscribe((s) => {
  document.documentElement.lang = s.lang;
});

// Сетевой клиент о словарях не знает — текст «запрос не удался» даём отсюда.
setHttpFailedText((status) => t('err.http', { status }));
