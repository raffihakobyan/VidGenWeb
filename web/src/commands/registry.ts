// Единый реестр команд (§4.4): единственный путь «кнопка → логика».
// Меню, тулбары, палитра Ctrl+K и горячие клавиши идут только отсюда.
// Пресеты раскладок (CapCut/Premiere/...) — этап W6, свои клавиши — тогда же.
import type { MsgKey } from '../i18n';

export interface Command {
  id: string;
  titleKey: MsgKey;
  /** Полное имя для палитры и списка клавиш, когда короткое (из меню) без контекста неясно. */
  longTitleKey?: MsgKey;
  /** Горячие клавиши в нотации "ctrl+k", "s", "delete". */
  shortcuts?: string[];
  /** false = только клавиша, в палитре не показывать (микрокоманды курсора). */
  palette?: boolean;
  /** null = доступна; строка = причина недоступности (§4.4). */
  available?: () => string | null;
  run: () => void | Promise<void>;
}

const registry = new Map<string, Command>();

export function registerCommand(cmd: Command): void {
  if (registry.has(cmd.id)) {
    console.warn(`Команда ${cmd.id} уже зарегистрирована — перезаписана.`);
  }
  registry.set(cmd.id, cmd);
}

export function listCommands(): Command[] {
  return [...registry.values()];
}

export function getCommand(id: string): Command | undefined {
  return registry.get(id);
}

let explain: (reason: string) => void = () => {};

/** Куда сообщать причину недоступности (тост) — задаёт слой интерфейса. */
export function setExplainer(fn: (reason: string) => void): void {
  explain = fn;
}

/**
 * Запускает команду. Недоступная по клавише молчит (причина видна в палитре),
 * а по явному нажатию кнопки (tell) — говорит причину: кнопка, которая
 * ничего не делает и ничего не объясняет, выглядит сломанной.
 */
export async function runCommand(id: string, tell = false): Promise<void> {
  const cmd = registry.get(id);
  if (!cmd) return;
  const reason = cmd.available?.() ?? null;
  if (reason) {
    if (tell) explain(reason);
    return;
  }
  await cmd.run();
}

/** Нормализация KeyboardEvent в нотацию реестра. */
export function eventToShortcut(e: KeyboardEvent): string {
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push('ctrl');
  if (e.altKey) parts.push('alt');
  if (e.shiftKey) parts.push('shift');
  // Буквы и цифры — по физической клавише (e.code), а не по символу: в
  // русской или армянской раскладке S даёт «ы»/«ս», и команды молчали бы.
  // e.key пробела — символ ' ', а не слово: приводим к нотации реестра.
  const phys = /^(?:Key([A-Z])|Digit(\d))$/.exec(e.code);
  const key = phys ? (phys[1] ?? phys[2]).toLowerCase() : e.key === ' ' ? 'space' : e.key.toLowerCase();
  if (!['control', 'alt', 'shift', 'meta'].includes(key)) parts.push(key);
  return parts.join('+');
}
