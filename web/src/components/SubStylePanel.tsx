// Оформление субтитров: пресеты, текст, раскладка и позиция, плашка,
// звучащее слово. Правка уходит командой сразу (ползунок — когда отпущен),
// стиль шлётся целиком — что видно в панели, то и записано в проект.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Sequence, SubActive, SubBox, SubStyle } from '../api/types';
import { useT, type MsgKey } from '../i18n';
import { useProject } from '../store/project';
import { useView } from '../store/view';
import { SUB_PRESETS } from './subPresets';

export interface FontItem {
  name: string;
  path: string;
  usable: boolean;
  /** Какие языки шрифт умеет: армянский, русский, английский. */
  hy?: boolean;
  ru?: boolean;
  en?: boolean;
  /** У семейства есть настоящее жирное начертание. */
  bold?: boolean;
}

/** Шрифты по языкам, которые они покрывают: человек видит, чем можно набрать его текст. */
const FONT_GROUPS: { key: MsgKey; has: (f: FontItem) => boolean }[] = [
  { key: 'subs.fontsAll', has: (f) => !!f.hy && !!f.ru && !!f.en },
  { key: 'subs.fontsHy', has: (f) => !!f.hy && !f.ru },
  { key: 'subs.fontsRu', has: (f) => !!f.ru && !f.hy },
  { key: 'subs.fontsEn', has: (f) => !!f.en && !f.hy && !f.ru },
  { key: 'subs.fontsOther', has: (f) => !f.en && !f.hy && !f.ru },
];

function fileName(ref: string): string {
  return ref.replace(/#\d+$/, '').split('/').pop() || ref;
}

const DEF_BOX: SubBox = { color: '000000', opacity: 0.6, radius: 18, padX: 24, padY: 12 };
const sel = 'mt-0.5 w-full rounded border border-edge bg-panel2 px-1.5 py-1 outline-none';

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="space-y-1.5 border-t border-edge pt-2">
      <h4 className="text-[11px] font-semibold uppercase tracking-wide text-gray-400">{title}</h4>
      {children}
    </div>
  );
}

function Range(p: {
  label: string;
  value: number;
  min: number;
  max: number;
  step?: number;
  text?: string;
  onChange: (v: number) => void;
  onCommit: () => void;
}) {
  return (
    <label className="block">
      <span className="text-gray-500">
        {p.label}: {p.text ?? p.value}
      </span>
      <input
        type="range"
        min={p.min}
        max={p.max}
        step={p.step ?? 1}
        value={p.value}
        onChange={(e) => p.onChange(Number(e.target.value))}
        onMouseUp={p.onCommit}
        onTouchEnd={p.onCommit}
        onKeyUp={p.onCommit}
        className="w-full"
      />
    </label>
  );
}

function Color(p: { label: string; value: string; onChange: (hex: string) => void }) {
  return (
    <label className="flex items-center gap-1.5">
      <input
        type="color"
        value={`#${p.value}`}
        onChange={(e) => p.onChange(e.target.value.slice(1).toUpperCase())}
        className="h-6 w-8 shrink-0 cursor-pointer rounded border border-edge bg-panel2"
      />
      <span className="text-gray-500">{p.label}</span>
    </label>
  );
}

function Check(p: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="flex items-center gap-1.5">
      <input type="checkbox" checked={p.checked} onChange={(e) => p.onChange(e.target.checked)} />
      {p.label}
    </label>
  );
}

export function SubStylePanel({ seq, fonts }: { seq: Sequence; fonts: FontItem[] }) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  const subMove = useView((s) => s.subMove);
  const setSubMove = useView((s) => s.setSubMove);
  // Черновик поверх стиля из проекта: пока его нет, панель показывает документ
  // (после отмены или смены проекта — сразу новое состояние).
  const [draft, setDraft] = useState<SubStyle | null>(null);
  const st: SubStyle = draft ?? seq.subtitle ?? {};
  // Свежий стиль для обработчиков: ползунок шлёт команду по отпусканию,
  // когда его замыкание уже устарело.
  const latest = useRef(st);
  useEffect(() => {
    latest.current = st;
  });
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  // Номер последней правки: ответ на команду снимает черновик, только если
  // с её отправки ничего не меняли, — иначе свежая правка терялась.
  const rev = useRef(0);
  useEffect(() => () => {
    if (timer.current) clearTimeout(timer.current);
  }, []);
  // Ручка в превью нужна, пока открыта панель оформления.
  useEffect(() => () => useView.getState().setSubMove(false), []);

  const commit = (next: SubStyle = latest.current) => {
    if (timer.current) clearTimeout(timer.current);
    timer.current = null;
    const sent = rev.current;
    void sendCommand('seq.setSubStyle', {
      sequenceId: seq.id,
      replace: true,
      fontPath: next.fontPath ?? '',
      sizePx: next.sizePx ?? 0,
      color: next.color ?? '',
      outline: next.outline ?? null,
      outlineColor: next.outlineColor ?? '',
      marginV: next.marginV ?? 0,
      maxCPS: next.maxCPS ?? 0,
      uppercase: !!next.uppercase,
      bold: !!next.bold,
      posX: next.posX ?? null,
      posY: next.posY ?? null,
      wordsPerScreen: next.wordsPerScreen ?? 0,
      box: next.box ?? null,
      active: next.active ?? null,
      preset: next.preset ?? '',
    }).then(() => {
      if (rev.current === sent) setDraft(null);
    });
  };
  type Mode = 'now' | 'soon' | 'hold';
  /** Ставит стиль целиком. now — записать сразу; soon — после паузы (цвет); hold — по отпусканию ползунка. */
  const apply = (next: SubStyle, mode: Mode) => {
    rev.current += 1;
    latest.current = next;
    setDraft(next);
    if (mode === 'now') commit(next);
    if (mode === 'soon') {
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => commit(), 350);
    }
  };
  // Ручная правка — стиль уже не «чистый» пресет.
  const patch = (p: Partial<SubStyle>, mode: Mode = 'hold') => apply({ ...latest.current, preset: '', ...p }, mode);

  const box = st.box;
  const act: SubActive = st.active ?? {};
  const setBox = (p: Partial<SubBox>, mode: 'now' | 'soon' | 'hold' = 'hold') =>
    patch({ box: { ...DEF_BOX, ...latest.current.box, ...p } }, mode);
  const setAct = (p: Partial<SubActive>, mode: 'now' | 'soon' | 'hold' = 'hold') => {
    const next = { ...latest.current.active, ...p };
    const off = !next.mode && !next.effect;
    patch({ active: off ? undefined : next }, mode);
  };
  const size = st.sizePx || 54;
  // Служебные шрифты системы (имя с точки) в списке — шум.
  const listed = fonts.filter((f) => f.usable && (!f.name.startsWith('.') || f.path === st.fontPath));
  const posY = st.posY ?? null;

  return (
    <div className="mt-2 space-y-2 text-xs">
      <div className="grid grid-cols-2 gap-1.5">
        {SUB_PRESETS.map((p) => (
          <button
            key={p.id}
            onClick={() =>
              // Пресет — стиль целиком, а не поверх текущего: иначе плашка или
              // подсветка прошлого пресета оставались, и вид зависел от порядка
              // кликов. Шрифт и положение — выбор человека, их пресет не трогает.
              apply(
                { ...p.style, fontPath: st.fontPath, posX: st.posX, posY: st.posY, marginV: st.marginV, maxCPS: st.maxCPS, preset: p.id },
                'now',
              )
            }
            title={t(p.nameKey)}
            className={`rounded border px-1 py-1.5 text-center ${st.preset === p.id ? 'border-accent' : 'border-edge hover:border-gray-500'}`}
            style={{ background: '#3a4654' }}
          >
            <span
              className="inline-block rounded px-1.5 py-0.5 text-[11px] font-bold leading-tight"
              style={{
                background: p.swatch.bg ? `#${p.swatch.bg}` : 'transparent',
                color: `#${p.swatch.text}`,
                textShadow: p.swatch.bg ? 'none' : '0 0 2px #000, 0 0 2px #000, 1px 1px 0 #000',
                textTransform: p.style.uppercase ? 'uppercase' : 'none',
              }}
            >
              {t('subp.sampleA')}{' '}
              <span
                className="rounded px-0.5"
                style={{
                  color: `#${p.swatch.accent}`,
                  background: p.swatch.accentBg ? `#${p.swatch.accentBg}` : 'transparent',
                  textShadow: p.swatch.accentBg || p.swatch.bg ? 'none' : undefined,
                }}
              >
                {t('subp.sampleB')}
              </span>
            </span>
            <span className="mt-0.5 block truncate text-[10px] text-gray-300">{t(p.nameKey)}</span>
          </button>
        ))}
      </div>

      <Group title={t('subs.grpText')}>
        <label className="block text-gray-500">
          {t('subs.font')}
          <select value={st.fontPath ?? ''} onChange={(e) => patch({ fontPath: e.target.value }, 'now')} className={sel}>
            <option value="">{t('subs.fontAuto')}</option>
            {st.fontPath && !listed.some((f) => f.path === st.fontPath) && (
              <option value={st.fontPath}>{fileName(st.fontPath)}</option>
            )}
            {FONT_GROUPS.map((g) => {
              const items = listed.filter(g.has);
              return items.length === 0 ? null : (
                <optgroup key={g.key} label={t(g.key)}>
                  {items.map((f) => (
                    <option key={f.path} value={f.path}>
                      {f.name}
                    </option>
                  ))}
                </optgroup>
              );
            })}
          </select>
        </label>
        <Range label={t('subs.size')} value={size} min={24} max={160} onChange={(v) => patch({ sizePx: v })} onCommit={() => commit()} />
        <div className="grid grid-cols-2 gap-1.5">
          <Color label={t('subs.color')} value={st.color || 'FFFFFF'} onChange={(c) => patch({ color: c }, 'soon')} />
          <Color label={t('subs.outlineColor')} value={st.outlineColor || '000000'} onChange={(c) => patch({ outlineColor: c }, 'soon')} />
        </div>
        <Range
          label={t('subs.outline')}
          value={st.outline ?? 2}
          min={0}
          max={14}
          onChange={(v) => patch({ outline: v })}
          onCommit={() => commit()}
        />
        <div className="flex gap-3">
          <Check label={t('subs.uppercase')} checked={!!st.uppercase} onChange={(v) => patch({ uppercase: v }, 'now')} />
          <Check label={t('subs.bold')} checked={!!st.bold} onChange={(v) => patch({ bold: v }, 'now')} />
        </div>
      </Group>

      <Group title={t('subs.grpLayout')}>
        <label className="block text-gray-500">
          {t('subs.wordsPerScreen')}
          <select
            value={st.wordsPerScreen ?? 0}
            onChange={(e) => patch({ wordsPerScreen: Number(e.target.value) }, 'now')}
            className={sel}
          >
            <option value={0}>{t('subs.wordsAll')}</option>
            {[1, 2, 3, 4, 5, 6, 8].map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <Range
          label={t('subs.posX')}
          value={Math.round((st.posX ?? 0.5) * 100)}
          min={5}
          max={95}
          text={`${Math.round((st.posX ?? 0.5) * 100)}%`}
          onChange={(v) => patch({ posX: v / 100 })}
          onCommit={() => commit()}
        />
        <Range
          label={t('subs.posY')}
          value={Math.round((posY ?? 0.88) * 100)}
          min={5}
          max={95}
          text={posY === null ? t('subs.posBottom') : `${Math.round(posY * 100)}%`}
          onChange={(v) => patch({ posY: v / 100 })}
          onCommit={() => commit()}
        />
        <div className="flex gap-1.5">
          <button
            onClick={() => setSubMove(!subMove)}
            className={`flex-1 rounded border px-2 py-1 ${subMove ? 'border-accent text-accent' : 'border-edge hover:border-accent'}`}
          >
            {t('subs.moveInPreview')}
          </button>
          {(st.posX !== undefined || st.posY !== undefined) && (
            <button
              onClick={() => patch({ posX: undefined, posY: undefined }, 'now')}
              className="rounded border border-edge px-2 py-1 hover:border-accent"
            >
              {t('subs.posReset')}
            </button>
          )}
        </div>
      </Group>

      <Group title={t('subs.grpBox')}>
        <Check
          label={t('subs.boxOn')}
          checked={!!box}
          onChange={(v) => patch({ box: v ? { ...DEF_BOX } : undefined }, 'now')}
        />
        {box && (
          <>
            <Color label={t('subs.boxColor')} value={box.color || '000000'} onChange={(c) => setBox({ color: c }, 'soon')} />
            <Range
              label={t('subs.opacity')}
              value={Math.round(box.opacity * 100)}
              min={5}
              max={100}
              text={`${Math.round(box.opacity * 100)}%`}
              onChange={(v) => setBox({ opacity: v / 100 })}
              onCommit={() => commit()}
            />
            <Range label={t('subs.radius')} value={box.radius} min={0} max={80} onChange={(v) => setBox({ radius: v })} onCommit={() => commit()} />
            <div className="grid grid-cols-2 gap-1.5">
              <Range label={t('subs.padX')} value={box.padX} min={0} max={80} onChange={(v) => setBox({ padX: v })} onCommit={() => commit()} />
              <Range label={t('subs.padY')} value={box.padY} min={0} max={60} onChange={(v) => setBox({ padY: v })} onCommit={() => commit()} />
            </div>
          </>
        )}
      </Group>

      <Group title={t('subs.grpActive')}>
        <label className="block text-gray-500">
          {t('subs.actMode')}
          <select value={act.mode ?? ''} onChange={(e) => setAct({ mode: e.target.value as SubActive['mode'] }, 'now')} className={sel}>
            <option value="">{t('subs.actNone')}</option>
            <option value="color">{t('subs.actColor')}</option>
            <option value="box">{t('subs.actBox')}</option>
          </select>
        </label>
        {act.mode && (
          <Color label={t('subs.actWordColor')} value={act.color || 'FFE600'} onChange={(c) => setAct({ color: c }, 'soon')} />
        )}
        {act.mode === 'box' && (
          <>
            <Color label={t('subs.boxColor')} value={act.boxColor || 'FFE600'} onChange={(c) => setAct({ boxColor: c }, 'soon')} />
            <Range
              label={t('subs.opacity')}
              value={Math.round((act.boxOpacity || 1) * 100)}
              min={10}
              max={100}
              text={`${Math.round((act.boxOpacity || 1) * 100)}%`}
              onChange={(v) => setAct({ boxOpacity: v / 100 })}
              onCommit={() => commit()}
            />
            <Range
              label={t('subs.radius')}
              value={act.boxRadius ?? 0}
              min={0}
              max={60}
              onChange={(v) => setAct({ boxRadius: v })}
              onCommit={() => commit()}
            />
          </>
        )}
        <label className="block text-gray-500">
          {t('subs.effect')}
          <select value={act.effect ?? ''} onChange={(e) => setAct({ effect: e.target.value as SubActive['effect'] }, 'now')} className={sel}>
            {(['', 'zoom', 'pop', 'lift'] as const).map((e) => (
              <option key={e} value={e}>
                {t(`subs.fx.${e || 'none'}` as MsgKey)}
              </option>
            ))}
          </select>
        </label>
        {(act.effect === 'zoom' || act.effect === 'pop') && (
          <Range
            label={t('subs.fxScale')}
            value={Math.round((act.scale || 1.2) * 100)}
            min={105}
            max={180}
            text={`${Math.round((act.scale || 1.2) * 100)}%`}
            onChange={(v) => setAct({ scale: v / 100 })}
            onCommit={() => commit()}
          />
        )}
      </Group>
    </div>
  );
}
