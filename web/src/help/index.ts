// Офлайн-справка в сборке (§19).
import { enTopics } from './en';
import { hyTopics } from './hy';
import { ruTopics } from './ru';
import type { Lang } from '../i18n';

export type HelpBlock = { h: string } | { p: string } | { list: string[] } | { code: string };

export interface HelpTopic {
  id: string;
  title: string;
  blocks: HelpBlock[];
}

const topics: Record<Lang, HelpTopic[]> = { ru: ruTopics, en: enTopics, hy: hyTopics };

export function getTopics(lang: Lang): HelpTopic[] {
  return topics[lang] ?? ruTopics;
}

export interface ChangelogEntry {
  version: string;
  date: string;
  items: string[];
}

export const changelog: Record<Lang, ChangelogEntry[]> = {
  ru: [
    {
      version: '1.0.0',
      date: '2026-10',
      items: [
        'Монтаж: сплит, трим, roll/slip/slide, группы, магнит.',
        'Превью-граф, 7 переходов, 12 эффектов, прямые манипуляции.',
        'Озвучка через API (hy/ru/en), дакинг, LUFS, субтитры.',
        'Конвейер «тема → ролик»: авто, пошагово, пакет.',
        'Экспорт 8 пресетов, детерминированный; стоки и yt-dlp.',
      ],
    },
  ],
  en: [
    {
      version: '1.0.0',
      date: '2026-10',
      items: [
        'Editing: split, trim, roll/slip/slide, groups, snapping.',
        'Preview graph, 7 transitions, 12 effects, direct manipulation.',
        'API voiceover (hy/ru/en), ducking, LUFS, subtitles.',
        'Pipeline “topic → video”: auto, step-by-step, batch.',
        '8 export presets, deterministic; stock and yt-dlp.',
      ],
    },
  ],
  hy: [
    {
      version: '1.0.0',
      date: '2026-10',
      items: [
        'Մոնտաժ․ կտրում, եզրեր, roll/slip/slide, խմբեր, մագնիս։',
        'Նախադիտման գրաֆ, 7 անցում, 12 էֆեկտ, ուղիղ մանիպուլյացիաներ։',
        'API հնչյունավորում (hy/ru/en), դաքինգ, LUFS, ենթագրեր։',
        'Կոնվեյեր «թեմա → հոլովակ»․ ավտո, քայլ առ քայլ, փաթեթ։',
        '8 արտահանման նախադրյալներ, դետերմինիստական, սթոքեր և yt-dlp։',
      ],
    },
  ],
};
