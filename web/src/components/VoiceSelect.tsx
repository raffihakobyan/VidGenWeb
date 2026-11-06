// Выбор голоса с поиском: стандартные + свои (клоны) со всех
// доступных записей речи. Выбор голоса из записи в режиме «Авто»
// фиксирует эту запись (голос работает только у своего провайдера).
// Без списков (не та запись, нет ключа) — ручной ввод id.
import { useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../api/client';
import type { ProviderRecord } from '../api/pricing';
import { useT } from '../i18n';

export interface ListedVoice {
  id: string;
  name: string;
  category: string;
  recordId: string;
  recordName: string;
}

interface Props {
  recordId: string; // '' = авто (все записи)
  recs: ProviderRecord[];
  model: string; // '' = первая модель записи (нужна kie для выбора донора)
  value: string; // voice id
  onSelect: (voiceId: string, recordId: string) => void;
}

interface CacheHit {
  at: number;
  items: ListedVoice[];
  offline: boolean;
}

/** Кэш списков (модалка и субтитры делят): запись → голоса, 60 с. */
const cache = new Map<string, CacheHit>();
const CACHE_TTL = 60_000;

async function loadRecordVoices(rec: ProviderRecord): Promise<CacheHit> {
  const hit = cache.get(rec.id);
  if (hit && Date.now() - hit.at < CACHE_TTL) return hit;
  const d = await api<{
    items: { id: string; name: string; category?: string }[];
    offline?: boolean;
  }>(`/api/v1/providers/${rec.id}/voices`);
  const fresh: CacheHit = {
    at: Date.now(),
    items: d.items.map((x) => ({
      id: x.id,
      name: x.name,
      category: x.category ?? '',
      recordId: rec.id,
      recordName: rec.name,
    })),
    offline: d.offline ?? false,
  };
  cache.set(rec.id, fresh);
  return fresh;
}

// Стандартные категории обоих провайдеров: eleven premade, gemini prebuilt.
const isMine = (v: ListedVoice) =>
  v.category !== '' && v.category !== 'premade' && v.category !== 'prebuilt';

interface Section {
  header: string | null;
  rows: ListedVoice[];
}

export function VoiceSelect({ recordId, recs, model, value, onSelect }: Props) {
  const t = useT();
  const [listState, setListState] = useState<{ key: string; items: ListedVoice[]; offline: boolean }>({
    key: '…',
    items: [],
    offline: false,
  });
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [hi, setHi] = useState(0);
  const boxRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const rowRefs = useRef(new Map<number, HTMLButtonElement>());

  // kie — роутер без своего списка: голоса берём у записи-донора
  // по префиксу модели (elevenlabs/*, google/*), только публичные.
  // Приватные голоса живут в чужих аккаунтах и через kie недоступны:
  // роутер ходит дальше со своим ключом, а не с ключом донора.
  const { targets, kieOwner } = useMemo(() => {
    const cur = recs.find((r) => r.id === recordId);
    if (!recordId || cur?.dialect !== 'kie') {
      return {
        targets: recordId ? recs.filter((r) => r.id === recordId) : recs,
        kieOwner: '',
      };
    }
    const eff = model || cur.models[0] || '';
    const donorDialect = eff.startsWith('elevenlabs/')
      ? 'elevenLabs'
      : eff.startsWith('google/')
        ? 'gemini'
        : '';
    const donor = recs.find((r) => r.dialect === donorDialect);
    return { targets: donor ? [donor] : [], kieOwner: recordId };
  }, [recordId, recs, model]);

  useEffect(() => {
    let live = true;
    const k = targets.map((r) => r.id).join(',');
    Promise.allSettled(targets.map(loadRecordVoices)).then((rs) => {
      if (!live) return;
      const ok = rs.flatMap((r) => (r.status === 'fulfilled' ? [r.value] : []));
      let items = ok.flatMap((h) => h.items);
      if (kieOwner) {
        // Строки помечаем записью kie (выбор не должен уводить с роутера).
        items = items.filter((v) => !isMine(v)).map((v) => ({ ...v, recordId: kieOwner }));
      }
      setListState({ key: k, items, offline: ok.some((h) => h.offline) });
    });
    return () => {
      live = false;
    };
  }, [targets, kieOwner]);

  const targetsKey = targets.map((r) => r.id).join(',');
  const loaded = listState.key === targetsKey;
  const all = loaded ? listState.items : [];
  const offline = loaded && listState.offline;

  // Закрытие кликом мимо.
  useEffect(() => {
    if (!open) return;
    const outside = (e: MouseEvent) => {
      if (!boxRef.current?.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener('mousedown', outside);
    return () => window.removeEventListener('mousedown', outside);
  }, [open ]);

  const q = query.trim().toLowerCase();
  const filtered = q
    ? all.filter((v) => v.name.toLowerCase().includes(q) || v.id.toLowerCase().includes(q))
    : all;

  // Секции: в авто — по записям, в записи — «мои / стандартные».
  const sections: Section[] = useMemo(() => {
    if (!recordId) {
      const byRec = new Map<string, ListedVoice[]>();
      for (const v of filtered) {
        const arr = byRec.get(v.recordId) ?? [];
        arr.push(v);
        byRec.set(v.recordId, arr);
      }
      return [...byRec.entries()].map(([rid, rows]) => ({
        header: rows[0]?.recordName ?? rid,
        rows: [...rows].sort((a, b) => Number(isMine(b)) - Number(isMine(a))),
      }));
    }
    const mine = filtered.filter(isMine);
    const std = filtered.filter((v) => !isMine(v));
    if (mine.length && std.length) {
      return [
        { header: t('voice.mine'), rows: mine },
        { header: t('voice.standard'), rows: std },
      ];
    }
    return [{ header: null, rows: filtered }];
  }, [filtered, recordId, t]);

  const flat: ListedVoice[] = sections.flatMap((s) => s.rows);
  const exactHit =
    q !== '' && flat.some((v) => v.name.toLowerCase() === q || v.id.toLowerCase() === q);
  const showTyped = q !== '' && !exactHit;

  // Подсветка в границах + прокрутка.
  const hiMax = flat.length + (showTyped ? 1 : 0);
  const hiSafe = hiMax === 0 ? 0 : Math.min(hi, hiMax - 1);
  useEffect(() => {
    rowRefs.current.get(hiSafe)?.scrollIntoView({ block: 'nearest' });
  }, [hiSafe, open]);

  const selectedName = all.find((v) => v.id === value)?.name ?? value;

  const pick = (v: ListedVoice | null) => {
    setOpen(false);
    setQuery('');
    if (v) onSelect(v.id, v.recordId);
    else if (q) onSelect(query.trim(), '');
  };

  // Списков нет вообще — ручной ввод id.
  if (loaded && all.length === 0) {
    return (
      <label className="flex-1 text-xs text-gray-500">
        {t('voice.voice')}
        <input
          value={value}
          onChange={(e) => onSelect(e.target.value, '')}
          placeholder="voice-id…"
          className="mt-0.5 w-full rounded border border-edge bg-panel2 px-1 py-1 font-mono text-xs outline-none"
        />
      </label>
    );
  }

  return (
    <div ref={boxRef} className="relative flex-1">
      <label className="block text-xs text-gray-500">
        {t('voice.voice')}
        <input
          ref={inputRef}
          value={open ? query : selectedName}
          onChange={(e) => {
            setQuery(e.target.value);
            setHi(0);
            setOpen(true);
          }}
          onFocus={() => {
            setQuery('');
            setHi(0);
            setOpen(true);
          }}
          onKeyDown={(e) => {
            if (!open) return; // закрыто: Enter сабмитит форму как обычно
            if (e.key === 'Escape') {
              e.preventDefault(); // закрыть список, а не всё окно
              setOpen(false);
              inputRef.current?.blur();
            } else if (e.key === 'ArrowDown') {
              e.preventDefault();
              setHi((h) => (hiMax ? (h + 1) % hiMax : 0));
            } else if (e.key === 'ArrowUp') {
              e.preventDefault();
              setHi((h) => (hiMax ? (h - 1 + hiMax) % hiMax : 0));
            } else if (e.key === 'Enter') {
              e.preventDefault();
              if (hiSafe < flat.length) pick(flat[hiSafe] ?? null);
              else if (showTyped) pick(null);
            }
          }}
          placeholder={t('voice.searchPh')}
          className="mt-0.5 w-full rounded border border-edge bg-panel2 px-1 py-1 text-xs outline-none"
        />
      </label>
      {open && (
        <div className="absolute z-50 mt-1 max-h-56 w-full overflow-y-auto rounded-md border border-edge bg-panel py-1 shadow-xl">
          {!loaded && <p className="px-3 py-1.5 text-xs text-gray-500">…</p>}
          {loaded && offline && (
            <p className="border-b border-edge px-3 py-1.5 text-[11px] text-warn">
              {t('voice.offlineList')}
            </p>
          )}
          {loaded && flat.length === 0 && !showTyped && (
            <p className="px-3 py-1.5 text-xs text-gray-500">{t('voice.noMatch')}</p>
          )}
          {sections.map((s, si) => (
            <div key={s.header ?? `s${si}`}>
              {s.header && (
                <p className="px-3 pb-0.5 pt-1.5 text-[10px] font-semibold uppercase tracking-wide text-gray-500">
                  {s.header}
                </p>
              )}
              {s.rows.map((v) => {
                const idx = flat.indexOf(v);
                return (
                  <button
                    key={`${v.recordId}:${v.id}`}
                    ref={(el) => {
                      if (el) rowRefs.current.set(idx, el);
                      else rowRefs.current.delete(idx);
                    }}
                    onClick={() => pick(v)}
                    onMouseEnter={() => setHi(idx)}
                    className={`flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs ${
                      idx === hiSafe ? 'bg-panel2' : ''
                    }`}
                  >
                    <span className="min-w-0 flex-1 truncate" title={v.id}>
                      {v.name}
                    </span>
                    {isMine(v) && (
                      <span className="shrink-0 rounded border border-edge px-1 text-[10px] text-accent">
                        {t('voice.mineBadge')}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          ))}
          {showTyped && (
            <button
              ref={(el) => {
                if (el) rowRefs.current.set(flat.length, el);
                else rowRefs.current.delete(flat.length);
              }}
              onClick={() => pick(null)}
              onMouseEnter={() => setHi(flat.length)}
              className={`w-full truncate px-3 py-1.5 text-left font-mono text-xs text-gray-400 ${
                hiSafe === flat.length ? 'bg-panel2' : ''
              }`}
            >
              {t('voice.useTyped', { q: query.trim() })}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
