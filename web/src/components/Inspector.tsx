// Инспектор: свойства клипа, просмотр исходника на позиции курсора,
// фейды, переход, эффекты и вписывание в кадр. Каталог эффектов и переходов
// приходит с бэкенда (/api/v1/fx) — своей копии таблицы здесь нет.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { api, fileUrl } from '../api/client';
import { fmtTime, toBase, type Clip } from '../api/types';
import { useT, type MsgKey } from '../i18n';
import { findClipInDoc, useProject } from '../store/project';
import { useView } from '../store/view';
import { clipKindName } from './kindNames';

export function Inspector() {
  const t = useT();
  const doc = useProject((s) => s.doc);
  const sendCommand = useProject((s) => s.sendCommand);
  const selection = useView((s) => s.selection);
  const cursor = useView((s) => s.cursor);
  const videoRef = useRef<HTMLVideoElement>(null);
  const [name, setName] = useState('');
  const [gain, setGain] = useState(100);
  const [opacity, setOpacity] = useState(100);

  const found = selection.length === 1 ? findClipInDoc(doc, selection[0]) : null;
  const clip = found?.clip ?? null;

  useEffect(() => {
    if (clip) {
      setName(clip.name);
      setGain(Math.round(clip.gain * 100));
      setOpacity(Math.round(clip.opacity * 100));
    }
  }, [clip?.id, clip?.name, clip?.gain, clip?.opacity]); // eslint-disable-line react-hooks/exhaustive-deps

  // Кадр под курсором (если курсор внутри клипа).
  useEffect(() => {
    const v = videoRef.current;
    if (!v || !clip) return;
    const s = toBase(clip.range.start);
    const cur = toBase(cursor);
    if (cur >= s && cur <= s + toBase(clip.range.dur)) {
      const srcSec = (toBase(clip.sourceIn) + (cur - s)) / 60000;
      if (Math.abs(v.currentTime - srcSec) > 0.05) {
        try {
          v.currentTime = srcSec;
        } catch {
          /* источник ещё не готов */
        }
      }
    }
  }, [clip, cursor]);

  if (!clip || !found) {
    return <SequencePanel key={doc?.project.id ?? ''} />;
  }

  const start = toBase(clip.range.start);
  const showVideo = clip.kind === 'video' && clip.assetId;
  const showAudio = clip.kind === 'audio' && clip.assetId;
  const showImage = clip.kind === 'image' && clip.assetId;

  return (
    <section className="flex h-full flex-col overflow-y-auto bg-panel">
      <h2 className="px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-gray-400">
        {t('panel.inspector')}
      </h2>
      <div className="space-y-2 px-3 pb-3 text-xs">
        {(showVideo || showImage) && (
          <div className="overflow-hidden rounded border border-edge bg-black">
            {showVideo ? (
              <video
                key={clip.id}
                ref={videoRef}
                src={fileUrl(clip.assetId!, 'original')}
                controls
                muted
                playsInline
                className="max-h-48 w-full"
              />
            ) : (
              <img src={fileUrl(clip.assetId!, 'original')} alt="" className="max-h-48 w-full object-contain" />
            )}
          </div>
        )}
        {showAudio && (
          <audio key={clip.id} src={fileUrl(clip.assetId!, 'original')} controls className="w-full" />
        )}
        <label className="block">
          <span className="text-gray-500">{t('insp.name')}</span>
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1 outline-none focus:border-accent"
          />
        </label>
        <p>
          <span className="text-gray-500">{t('insp.kind')}: </span>
          {clipKindName(clip.kind, t)}
        </p>
        <p>
          <span className="text-gray-500">{t('insp.range')}: </span>
          <span className="font-mono">{fmtTime(start)}</span>
        </p>
        <p>
          <span className="text-gray-500">{t('insp.duration')}: </span>
          <span className="font-mono">{fmtTime(toBase(clip.range.dur))}</span>
        </p>
        <p>
          <span className="text-gray-500">{t('insp.source')}: </span>
          <span className="font-mono">{fmtTime(toBase(clip.sourceIn))}</span>
        </p>
        <label className="block">
          <span className="text-gray-500">
            {t('insp.gain')}: {gain}%
          </span>
          <input
            type="range"
            min={0}
            max={400}
            value={gain}
            onChange={(e) => setGain(Number(e.target.value))}
            className="w-full"
          />
        </label>
        {clip.kind !== 'audio' && (
          <label className="block">
            <span className="text-gray-500">
              {t('insp.opacity')}: {opacity}%
            </span>
            <input
              type="range"
              min={0}
              max={100}
              value={opacity}
              onChange={(e) => setOpacity(Number(e.target.value))}
              className="w-full"
            />
          </label>
        )}
        <button
          onClick={() =>
            void sendCommand('clip.setProps', {
              sequenceId: found.seqId,
              clipId: clip.id,
              name,
              gainPermille: gain * 10,
              opacityPermille: opacity * 10,
            })
          }
          className="rounded border border-edge bg-panel2 px-3 py-1 hover:border-accent"
        >
          {t('insp.apply')}
        </button>
        {(clip.kind === 'text' || clip.kind === 'subtitle') && (
          <ClipText key={clip.id} seqId={found.seqId} clip={clip} />
        )}
        {clip.kind !== 'text' && clip.kind !== 'subtitle' && (
          <ClipFades key={`f-${clip.id}`} seqId={found.seqId} clip={clip} />
        )}
        {(clip.kind === 'video' || clip.kind === 'image') && (
          <>
            <ClipTransition key={`t-${clip.id}`} seqId={found.seqId} clip={clip} />
            <ClipEffects key={`e-${clip.id}`} seqId={found.seqId} clip={clip} />
            <ClipFrame key={`r-${clip.id}`} seqId={found.seqId} clip={clip} />
          </>
        )}
      </div>
    </section>
  );
}

const SEC = 60000;
const sel = 'mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1';

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="space-y-1.5 border-t border-edge pt-2">
      <h3 className="text-[11px] font-semibold uppercase tracking-wide text-gray-400">{title}</h3>
      {children}
    </div>
  );
}

/** Ползунок с отложенной записью: команда уходит, когда его отпустили. */
function Slider(p: {
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  text: string;
  onChange: (v: number) => void;
  onCommit: () => void;
}) {
  return (
    <label className="block">
      <span className="text-gray-500">
        {p.label}: {p.text}
      </span>
      <input
        type="range"
        min={p.min}
        max={p.max}
        step={p.step}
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

interface ClipProps {
  seqId: string;
  clip: Clip;
}

function ClipText({ seqId, clip }: ClipProps) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  // Черновик живёт, пока поле в работе; иначе показываем текст документа
  // (undo и правки из панели субтитров видны сразу).
  const [draft, setDraft] = useState<string | null>(null);
  const text = draft ?? clip.text ?? '';
  // Клик по таймлайну меняет выделение раньше, чем поле потеряет фокус, и
  // панель размонтируется без blur — несохранённую правку отправляем сами.
  const pending = useRef<{ text: string | null; saved: string }>({ text: null, saved: clip.text ?? '' });
  useEffect(() => {
    pending.current = { text: draft, saved: clip.text ?? '' };
  });
  useEffect(
    () => () => {
      const p = pending.current;
      if (p.text !== null && p.text !== p.saved) {
        void sendCommand('clip.setText', { sequenceId: seqId, clipId: clip.id, text: p.text });
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );
  return (
    <Section title={t('insp.text')}>
      <textarea
        value={text}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          if (draft === null) return;
          if (draft === (clip.text ?? '')) setDraft(null);
          else {
            pending.current.text = null; // уже отправлено — при размонтировании не дублировать
            void sendCommand('clip.setText', { sequenceId: seqId, clipId: clip.id, text: draft }).then(() =>
              setDraft(null),
            );
          }
        }}
        rows={3}
        className="w-full resize-y rounded border border-edge bg-panel2 px-2 py-1 outline-none focus:border-accent"
      />
    </Section>
  );
}

function ClipFades({ seqId, clip }: ClipProps) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  const [draft, setDraft] = useState<{ fi?: number; fo?: number }>({});
  const fi = draft.fi ?? clip.fadeInTicks ?? 0;
  const fo = draft.fo ?? clip.fadeOutTicks ?? 0;
  // Бэкенд не даёт фейду занять больше половины клипа.
  const step = SEC / 10;
  const max = Math.floor(Math.min(toBase(clip.range.dur) / 2, 5 * SEC) / step) * step;
  if (max <= 0) return null;
  const commit = () => {
    if (draft.fi === undefined && draft.fo === undefined) return;
    void sendCommand('clip.setFades', {
      sequenceId: seqId,
      clipId: clip.id,
      fadeInTicks: Math.min(fi, max),
      fadeOutTicks: Math.min(fo, max),
    }).then(() => setDraft({}));
  };
  const sec = (v: number) => t('tasks.sec', { n: (v / SEC).toFixed(1) });
  return (
    <Section title={t('insp.fades')}>
      <Slider label={t('insp.fadeIn')} value={fi} min={0} max={max} step={step} text={sec(fi)} onChange={(v) => setDraft((d) => ({ ...d, fi: v }))} onCommit={commit} />
      <Slider label={t('insp.fadeOut')} value={fo} min={0} max={max} step={step} text={sec(fo)} onChange={(v) => setDraft((d) => ({ ...d, fo: v }))} onCommit={commit} />
    </Section>
  );
}

interface FxCatalog {
  effects: { id: string; params: { name: string; default: number; min: number; max: number }[] }[];
  transitions: string[];
}

let fxCatalog: Promise<FxCatalog> | null = null;

function useFx(): FxCatalog | null {
  const [cat, setCat] = useState<FxCatalog | null>(null);
  useEffect(() => {
    let alive = true;
    fxCatalog ??= api<FxCatalog>('/api/v1/fx');
    fxCatalog
      .then((c) => alive && setCat(c))
      .catch(() => {
        fxCatalog = null; // следующий выбор клипа попробует снова
      });
    return () => {
      alive = false;
    };
  }, []);
  return cat;
}

function ClipTransition({ seqId, clip }: ClipProps) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  const cat = useFx();
  const step = SEC / 10;
  const max = Math.floor(Math.min(toBase(clip.range.dur) / 2, 2 * SEC) / step) * step;
  const type = clip.transition?.type ?? 'none';
  const [draft, setDraft] = useState<number | null>(null);
  const dur = draft ?? clip.transition?.durTicks ?? SEC / 2;
  if (!cat || max < step) return null;
  const send = (nextType: string, nextDur: number) =>
    void sendCommand('clip.setTransition', {
      sequenceId: seqId,
      clipId: clip.id,
      type: nextType,
      durTicks: Math.max(step, Math.min(nextDur, max)),
    }).then(() => setDraft(null));
  return (
    <Section title={t('insp.transition')}>
      <select value={type} onChange={(e) => send(e.target.value, dur)} className={sel}>
        <option value="none">{t('insp.none2')}</option>
        {cat.transitions.map((id) => (
          <option key={id} value={id}>
            {t(`tr.${id}` as MsgKey)}
          </option>
        ))}
      </select>
      {type !== 'none' && (
        <Slider
          label={t('insp.transDur')}
          value={Math.min(dur, max)}
          min={step}
          max={max}
          step={step}
          text={t('tasks.sec', { n: (Math.min(dur, max) / SEC).toFixed(1) })}
          onChange={setDraft}
          onCommit={() => draft !== null && send(type, draft)}
        />
      )}
    </Section>
  );
}

function ClipEffects({ seqId, clip }: ClipProps) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  const cat = useFx();
  // Черновик параметров, пока ползунок не отпущен: «эффект.параметр» → значение.
  const [draft, setDraft] = useState<Record<string, number>>({});
  if (!cat) return null;
  const active = new Map((clip.effects ?? []).map((e) => [e.effect, e.params ?? {}]));
  const send = (next: Map<string, Record<string, number>>) =>
    void sendCommand('clip.setEffects', {
      sequenceId: seqId,
      clipId: clip.id,
      // Порядок применения — порядок каталога, а не порядок кликов.
      effects: cat.effects
        .filter((e) => next.has(e.id))
        .map((e) => ({ effect: e.id, params: next.get(e.id) })),
    }).then(() => setDraft({}));
  return (
    <Section title={t('insp.effects')}>
      <div className="grid grid-cols-2 gap-x-2 gap-y-1">
        {cat.effects.map((e) => (
          <label key={e.id} className="flex items-center gap-1.5">
            <input
              type="checkbox"
              checked={active.has(e.id)}
              onChange={(ev) => {
                const next = new Map(active);
                if (ev.target.checked) next.set(e.id, {});
                else next.delete(e.id);
                send(next);
              }}
            />
            {t(`fx.${e.id}` as MsgKey)}
          </label>
        ))}
      </div>
      {cat.effects
        .filter((e) => active.has(e.id))
        .flatMap((e) =>
          e.params.map((pm) => {
            const key = `${e.id}.${pm.name}`;
            const value = draft[key] ?? active.get(e.id)?.[pm.name] ?? pm.default;
            return (
              <Slider
                key={key}
                label={`${t(`fx.${e.id}` as MsgKey)} · ${t(`fxp.${pm.name}` as MsgKey)}`}
                value={value}
                min={pm.min}
                max={pm.max}
                step={(pm.max - pm.min) / 100}
                text={String(Math.round(value * 100) / 100)}
                onChange={(v) => setDraft((d) => ({ ...d, [key]: v }))}
                onCommit={() => {
                  if (draft[key] === undefined) return;
                  const next = new Map(active);
                  next.set(e.id, { ...active.get(e.id), [pm.name]: draft[key] });
                  send(next);
                }}
              />
            );
          }),
        )}
    </Section>
  );
}

const FITS = ['auto', 'cover', 'contain', 'fill', 'original'];
const BACKDROPS = ['none', 'color', 'gradient', 'blurredSource'];
const KB_CENTER = { fromX: '1/2', fromY: '1/2', toX: '1/2', toY: '1/2' };

function ratio(s: string | undefined, def: number): number {
  const [a, b] = (s ?? '').split('/').map(Number);
  return b ? a / b : def;
}

function ClipFrame({ seqId, clip }: ClipProps) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  const tf = clip.transform;
  const [colorDraft, setColorDraft] = useState<string | null>(null);
  const color = colorDraft ?? (tf.bgColor || '000000');
  const send = (args: Record<string, unknown>) =>
    void sendCommand('clip.setTransform', { sequenceId: seqId, clipId: clip.id, ...args }).then(() =>
      setColorDraft(null),
    );
  const fit = tf.fit || 'auto';
  const kb = tf.kenBurns;
  const motion = !kb ? 'none' : ratio(kb.toScale, 1) >= ratio(kb.fromScale, 1) ? 'in' : 'out';
  const moved =
    ratio(tf.offset?.[0], 0) !== 0 ||
    ratio(tf.offset?.[1], 0) !== 0 ||
    ratio(tf.scale, 1) !== 1 ||
    !!tf.rotate ||
    !!tf.crop;
  return (
    <Section title={t('insp.frame')}>
      <label className="block">
        <span className="text-gray-500">{t('insp.fit')}</span>
        <select value={fit} onChange={(e) => send({ fit: e.target.value })} className={sel}>
          {FITS.map((f) => (
            <option key={f} value={f}>
              {t(`fit.${f}` as MsgKey)}
            </option>
          ))}
        </select>
      </label>
      {fit === 'contain' && (
        <label className="block">
          <span className="text-gray-500">{t('insp.backdrop')}</span>
          <span className="flex gap-1.5">
            <select
              value={tf.backdrop || 'none'}
              onChange={(e) => send({ backdrop: e.target.value })}
              className={sel}
            >
              {BACKDROPS.map((b) => (
                <option key={b} value={b}>
                  {t(`backdrop.${b}` as MsgKey)}
                </option>
              ))}
            </select>
            {tf.backdrop === 'color' && (
              <input
                type="color"
                value={`#${color}`}
                onChange={(e) => setColorDraft(e.target.value.slice(1).toUpperCase())}
                onBlur={() => colorDraft !== null && send({ bgColor: colorDraft })}
                className="mt-0.5 h-7 w-10 shrink-0 cursor-pointer rounded border border-edge bg-panel2"
              />
            )}
          </span>
        </label>
      )}
      <label className="block">
        <span className="text-gray-500">{t('insp.kenBurns')}</span>
        <select
          value={motion}
          onChange={(e) =>
            send({
              kenBurns:
                e.target.value === 'none'
                  ? null
                  : e.target.value === 'in'
                    ? { fromScale: '1/1', toScale: '6/5', ...KB_CENTER }
                    : { fromScale: '6/5', toScale: '1/1', ...KB_CENTER },
            })
          }
          className={sel}
        >
          <option value="none">{t('insp.none2')}</option>
          <option value="in">{t('kb.in')}</option>
          <option value="out">{t('kb.out')}</option>
        </select>
      </label>
      {moved && (
        <button
          onClick={() => send({ offsetX: '0/1', offsetY: '0/1', scale: '1/1', rotate: 0, crop: null })}
          className="rounded border border-edge bg-panel2 px-3 py-1 hover:border-accent"
        >
          {t('insp.resetTransform')}
        </button>
      )}
    </Section>
  );
}

// SequencePanel — звук секвенции, когда клип не выбран.
function SequencePanel() {
  const t = useT();
  const doc = useProject((s) => s.doc);
  const sendCommand = useProject((s) => s.sendCommand);
  const seq = doc?.sequences[0];
  // Черновики поверх документа: без правки поля показывают то, что в
  // проекте сейчас (после отмены или смены проекта — уже новое), а не то,
  // что запомнилось при первом показе панели.
  const [masterDraft, setMasterDraft] = useState<number | null>(null);
  const [lufsDraft, setLufsDraft] = useState<string | null>(null);
  const [bgDraft, setBgDraft] = useState<string | null>(null);
  const audio = seq?.audio;
  const master = masterDraft ?? Math.round((audio?.masterGain ?? 1) * 100);
  const lufs = lufsDraft ?? (audio?.lufsOff ? 'off' : String(audio?.lufsTarget || -14));
  const bg = bgDraft ?? (doc?.project.background || '');
  const setMaster = setMasterDraft;
  const setLufs = setLufsDraft;
  const setBg = setBgDraft;
  const applied = () => {
    setMasterDraft(null);
    setLufsDraft(null);
    setBgDraft(null);
  };

  if (!seq) {
    return (
      <section className="flex h-full flex-col bg-panel">
        <h2 className="px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-gray-400">
          {t('panel.inspector')}
        </h2>
        <p className="p-3 text-xs text-gray-500">{t('insp.none')}</p>
      </section>
    );
  }
  return (
    <section className="flex h-full flex-col bg-panel">
      <h2 className="px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-gray-400">
        {t('seq.audio')}
      </h2>
      <div className="space-y-3 px-3 pb-3 text-xs">
        <label className="block">
          <span className="text-gray-500">
            {t('seq.master')}: {master}%
          </span>
          <input
            type="range"
            min={0}
            max={200}
            value={master}
            onChange={(e) => setMaster(Number(e.target.value))}
            className="w-full"
          />
        </label>
        <label className="block">
          <span className="text-gray-500">{t('seq.lufs')}</span>
          <select
            value={lufs}
            onChange={(e) => setLufs(e.target.value)}
            className="mt-0.5 w-full rounded border border-edge bg-panel2 px-2 py-1"
          >
            <option value="-14">−14 (Shorts/Reels)</option>
            <option value="-13">−13 (TikTok)</option>
            <option value="off">{t('seq.lufsOff')}</option>
          </select>
        </label>
        <button
          onClick={() =>
            void sendCommand('seq.setAudio', {
              sequenceId: seq.id,
              masterGain: master / 100,
              lufsOff: lufs === 'off',
              lufsTarget: lufs === 'off' ? undefined : Number(lufs),
            }).then(applied)
          }
          className="rounded border border-edge bg-panel2 px-3 py-1 hover:border-accent"
        >
          {t('seq.apply')}
        </button>
      </div>
      <h2 className="px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-gray-400">
        {t('seq.bg')}
      </h2>
      <div className="flex items-center gap-2 px-3 pb-3 text-xs">
        <input
          type="color"
          value={bg ? `#${bg}` : '#000000'}
          onChange={(e) => setBg(e.target.value.slice(1).toUpperCase())}
          className="h-8 w-12 cursor-pointer rounded border border-edge bg-panel2"
        />
        <button
          onClick={() => void sendCommand('project.setBackground', { color: bg }).then(applied)}
          className="rounded border border-edge bg-panel2 px-3 py-1 hover:border-accent"
        >
          {t('seq.apply')}
        </button>
        {bg && (
          <button
            onClick={() => void sendCommand('project.setBackground', { color: '' }).then(applied)}
            className="rounded border border-edge px-3 py-1 text-gray-500 hover:border-accent"
          >
            {t('seq.bgReset')}
          </button>
        )}
      </div>
    </section>
  );
}
