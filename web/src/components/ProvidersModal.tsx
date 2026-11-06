// Настройки провайдеров: записи, ключи (в keyring, наружу не отдаются),
// проверка, порядок цепочки. Ключ вводится отдельно от записи.
import { useEffect, useState } from 'react';
import { api } from '../api/client';
import { useT, type MsgKey } from '../i18n';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';
import { VoiceClonePanel } from './VoiceClonePanel';

interface ProviderRec {
  id: string;
  name: string;
  baseUrl: string;
  kind: string;
  dialect: string;
  models: string[];
  priceUnit: string;
  price: number;
  priceOut: number;
  currency: string;
  headers: Record<string, string>;
  extra: Record<string, string>;
  authHeader: string;
  authPrefix: string;
  keySlot: string;
  keyShared: number;
  preferOrder: number;
  enabled: boolean;
  hasKey: boolean;
  fails: number;
  restUntil?: string;
}

const DIALECTS = [
  'openAICompatible',
  'predictions',
  'gemini',
  'anthropic',
  'elevenLabs',
  'fishAudio',
  'boson',
  'atlas',
  'huggingface',
  'cloudflare',
  'inworld',
  'kie',
];

const UNITS = ['', '1k_tokens', '1m_tokens', '1k_chars', 'image', 'audio_min', 'request'];

const KIND_LABEL: Record<string, MsgKey> = {
  text: 'prov.kindText',
  image: 'prov.kindImage',
  speech: 'prov.kindSpeech',
  transcription: 'prov.kindTransc',
};

function kvParse(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const i = line.search(/[:=]/);
    if (i > 0) {
      const k = line.slice(0, i).trim();
      const v = line.slice(i + 1).trim();
      if (k) out[k] = v;
    }
  }
  return out;
}

function kvFormat(m?: Record<string, string>): string {
  if (!m) return '';
  return Object.entries(m)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
}

interface FormState {
  name: string;
  baseUrl: string;
  kind: string;
  dialect: string;
  models: string;
  priceUnit: string;
  price: string;
  priceOut: string;
  currency: string;
  headers: string;
  extra: string;
  authHeader: string;
  authPrefix: string;
  keySlot: string;
  enabled: boolean;
}

const blankForm: FormState = {
  name: '',
  baseUrl: '',
  kind: 'text',
  dialect: 'openAICompatible',
  models: '',
  priceUnit: '',
  price: '',
  priceOut: '',
  currency: 'USD',
  headers: '',
  extra: '',
  authHeader: '',
  authPrefix: '',
  keySlot: '',
  enabled: true,
};

function toForm(r: ProviderRec): FormState {
  return {
    name: r.name,
    baseUrl: r.baseUrl,
    kind: r.kind,
    dialect: r.dialect,
    models: r.models.join(', '),
    priceUnit: r.priceUnit,
    price: r.price ? String(r.price) : '',
    priceOut: r.priceOut ? String(r.priceOut) : '',
    currency: r.currency || 'USD',
    headers: kvFormat(r.headers),
    extra: kvFormat(r.extra),
    authHeader: r.authHeader,
    authPrefix: r.authPrefix,
    keySlot: r.keySlot || '',
    enabled: r.enabled,
  };
}

export function ProvidersModal({ onClose }: { onClose: () => void }) {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const [items, setItems] = useState<ProviderRec[]>([]);
  const [editing, setEditing] = useState<string | 'new' | null>(null);
  const [form, setForm] = useState<FormState>(blankForm);
  const [keyFor, setKeyFor] = useState<string | null>(null);
  const [keyDraft, setKeyDraft] = useState('');
  const [checking, setChecking] = useState<string | null>(null);
  const [voicesFor, setVoicesFor] = useState<string | null>(null);
  useEsc(onClose);
  const dialog = useDialog<HTMLDivElement>(t('prov.title'));

  const refresh = () =>
    api<{ items: ProviderRec[] }>('/api/v1/providers')
      .then((d) => setItems(d.items))
      .catch((e: Error) => pushToast({ message: e.message }));

  useEffect(() => {
    void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const save = () => {
    const body = {
      name: form.name,
      baseUrl: form.baseUrl,
      kind: form.kind,
      dialect: form.dialect,
      models: form.models
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      priceUnit: form.priceUnit,
      price: Number(form.price) || 0,
      priceOut: Number(form.priceOut) || 0,
      currency: form.currency || 'USD',
      headers: kvParse(form.headers),
      extra: kvParse(form.extra),
      authHeader: form.authHeader,
      authPrefix: form.authPrefix,
      keySlot: form.keySlot,
      enabled: form.enabled,
      // Место в цепочке резерва сохраняется: без поля сервер ставил 0, и
      // запись после любой правки молча уезжала в начало. Новая — в конец.
      preferOrder:
        items.find((r) => r.id === editing)?.preferOrder ??
        Math.max(-1, ...items.filter((r) => r.kind === form.kind).map((r) => r.preferOrder)) + 1,
    };
    const req =
      editing === 'new'
        ? api('/api/v1/providers', { method: 'POST', body: JSON.stringify(body) })
        : api(`/api/v1/providers/${editing}`, { method: 'PUT', body: JSON.stringify(body) });
    req
      .then(() => {
        setEditing(null);
        void refresh();
      })
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  const check = (id: string) => {
    setChecking(id);
    api<{ ok: boolean; message: string; models?: string[] }>(`/api/v1/providers/${id}/check`, {
      method: 'POST',
    })
      .then((r) => {
        pushToast({ message: r.message });
        void refresh();
      })
      .catch((e: Error) => pushToast({ message: e.message }))
      .finally(() => setChecking(null));
  };

  // Сдвиг в цепочке — обмен с соседом и сквозная перенумерация группы:
  // «±1» при равных номерах не двигал строку или перебрасывал через несколько.
  const move = (recs: ProviderRec[], i: number, dir: -1 | 1) => {
    const order = [...recs];
    [order[i], order[i + dir]] = [order[i + dir], order[i]];
    Promise.all(
      order
        .map((r, n) => ({ r, n }))
        .filter(({ r, n }) => r.preferOrder !== n)
        .map(({ r, n }) =>
          api(`/api/v1/providers/${r.id}`, {
            method: 'PUT',
            body: JSON.stringify({ ...r, preferOrder: n }),
          }),
        ),
    )
      .catch((e: Error) => pushToast({ message: e.message }))
      .finally(() => void refresh());
  };



  const grouped = ['text', 'image', 'speech', 'transcription'].map((kind) => ({
    kind,
    recs: items
      .filter((r) => r.kind === kind)
      .sort((a, b) => a.preferOrder - b.preferOrder),
  }));

  const set = (patch: Partial<FormState>) => setForm({ ...form, ...patch });
  const inp =
    'w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none focus:border-accent';

  const renderForm = () => (
            <div className="mb-3 space-y-2 rounded border border-accent p-3">
              <div className="grid grid-cols-2 gap-2">
                <label className="text-xs text-gray-500">
                  {t('prov.name')}
                  <input value={form.name} onChange={(e) => set({ name: e.target.value })} className={inp} />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.base')}
                  <input
                    value={form.baseUrl}
                    onChange={(e) => set({ baseUrl: e.target.value })}
                    className={`${inp} font-mono`}
                  />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.kind')}
                  <select value={form.kind} onChange={(e) => set({ kind: e.target.value })} className={inp}>
                    {Object.keys(KIND_LABEL).map((k) => (
                      <option key={k} value={k}>
                        {t(KIND_LABEL[k])}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.dialect')}
                  <select
                    value={form.dialect}
                    onChange={(e) => set({ dialect: e.target.value })}
                    className={`${inp} font-mono`}
                  >
                    {DIALECTS.map((d) => (
                      <option key={d} value={d}>
                        {d}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              <label className="block text-xs text-gray-500">
                {t('prov.models')}
                <input
                  value={form.models}
                  onChange={(e) => set({ models: e.target.value })}
                  placeholder="model-id-1, model-id-2"
                  className={`${inp} font-mono`}
                />
                <span className="text-[11px]">{t('prov.modelsHint')}</span>
              </label>
              <div className="grid grid-cols-4 gap-2">
                <label className="text-xs text-gray-500">
                  {t('prov.unit')}
                  <select
                    value={form.priceUnit}
                    onChange={(e) => set({ priceUnit: e.target.value })}
                    className={inp}
                  >
                    {UNITS.map((u) => (
                      <option key={u} value={u}>
                        {u || '—'}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.price')}
                  <input value={form.price} onChange={(e) => set({ price: e.target.value })} className={inp} />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.priceOut')}
                  <input
                    value={form.priceOut}
                    onChange={(e) => set({ priceOut: e.target.value })}
                    className={inp}
                  />
                </label>
                <label className="flex items-end gap-1 pb-1 text-xs">
                  <input
                    type="checkbox"
                    checked={form.enabled}
                    onChange={(e) => set({ enabled: e.target.checked })}
                  />
                  {t('prov.enabled')}
                </label>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <label className="text-xs text-gray-500">
                  {t('prov.headers')}
                  <textarea
                    value={form.headers}
                    onChange={(e) => set({ headers: e.target.value })}
                    rows={2}
                    className={`${inp} font-mono`}
                  />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.extra')}
                  <textarea
                    value={form.extra}
                    onChange={(e) => set({ extra: e.target.value })}
                    rows={2}
                    className={`${inp} font-mono`}
                  />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.authH')}
                  <input
                    value={form.authHeader}
                    onChange={(e) => set({ authHeader: e.target.value })}
                    placeholder="Authorization"
                    className={`${inp} font-mono`}
                  />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.authP')}
                  <input
                    value={form.authPrefix}
                    onChange={(e) => set({ authPrefix: e.target.value })}
                    placeholder="Bearer "
                    className={`${inp} font-mono`}
                  />
                </label>
                <label className="text-xs text-gray-500">
                  {t('prov.keySlot')}
                  <input
                    value={form.keySlot}
                    onChange={(e) => set({ keySlot: e.target.value })}
                    placeholder="atlas"
                    className={`${inp} font-mono`}
                  />
                </label>
              </div>
              <div className="flex justify-end gap-2">
                <button
                  onClick={() => setEditing(null)}
                  className="rounded border border-edge px-3 py-1 text-xs"
                >
                  {t('prov.cancel')}
                </button>
                <button
                  onClick={save}
                  className="rounded border border-accent px-3 py-1 text-xs text-accent"
                >
                  {t('prov.save')}
                </button>
              </div>
            </div>
  );

  return (
    <div
      className="fixed inset-0 z-[60] flex items-start justify-center overflow-y-auto bg-black/60 p-6"
      onClick={onClose}
    >
      <div
        {...dialog}
        className="w-[640px] rounded-lg border border-edge bg-panel p-4 outline-none"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-3 flex items-center">
          <h3 className="font-semibold">{t('prov.title')}</h3>
          <span className="flex-1" />
          <button
            onClick={() => {
              setEditing('new');
              setForm(blankForm);
            }}
            className="rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
          >
            {t('prov.add')}
          </button>
          <button onClick={onClose} aria-label={t('common.close')} className="ml-2 text-gray-500 hover:text-gray-300">
            ✕
          </button>
        </div>

        {editing === 'new' && renderForm()}

        {grouped.map(
          (g) =>
            g.recs.length > 0 && (
              <div key={g.kind} className="mb-3">
                <h4 className="mb-1 text-xs font-semibold uppercase text-gray-500">
                  {t(KIND_LABEL[g.kind])}
                </h4>
                <ul className="space-y-1">
                  {g.recs.map((r, i) => (
                    <li key={r.id} className="rounded border border-edge p-2">
                      <div className="flex items-center gap-2">
                        <button
                          onClick={() => {
                            setEditing(r.id);
                            setForm(toForm(r));
                          }}
                          className="text-xs font-medium hover:text-accent"
                        >
                          {r.name}
                        </button>
                        <span className="font-mono text-[11px] text-gray-500">{r.dialect}</span>
                        <span
                          className={`text-[11px] ${r.hasKey ? 'text-ok' : 'text-warn'}`}
                          title={t('prov.key')}
                        >
                          {r.hasKey ? t('prov.hasKey') : t('prov.noKey')}
                        </span>
                        {r.keySlot && (r.keyShared || 0) > 1 && (
                          <span className="text-[11px] text-accent" title={r.keySlot}>
                            🔑 {t('prov.shared')} ×{r.keyShared}
                          </span>
                        )}
                        {r.restUntil && (
                          <span className="text-[11px] text-bad">
                            {t('prov.resting')} {r.restUntil.slice(11, 19)}
                          </span>
                        )}
                        {!r.enabled && <span className="text-[11px] text-gray-500">{t('prov.off')}</span>}
                        <span className="flex-1" />
                        <button
                          onClick={() => move(g.recs, i, -1)}
                          disabled={i === 0}
                          title={t('prov.moveUp')}
                          aria-label={t('prov.moveUp')}
                          className="text-gray-500 hover:text-gray-200 disabled:opacity-30"
                        >
                          ▲
                        </button>
                        <button
                          onClick={() => move(g.recs, i, 1)}
                          disabled={i === g.recs.length - 1}
                          title={t('prov.moveDown')}
                          aria-label={t('prov.moveDown')}
                          className="text-gray-500 hover:text-gray-200 disabled:opacity-30"
                        >
                          ▼
                        </button>
                        <button
                          onClick={() => {
                            if (editing === r.id) {
                              setEditing(null);
                            } else {
                              setEditing(r.id);
                              setForm(toForm(r));
                            }
                          }}
                          className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
                        >
                          {t('prov.edit')}
                        </button>
                        <button
                          onClick={() => {
                            setKeyFor(r.id);
                            setKeyDraft('');
                          }}
                          className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
                        >
                          {t('prov.key')}
                        </button>
                        <button
                          onClick={() => check(r.id)}
                          disabled={checking === r.id}
                          className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent disabled:opacity-40"
                        >
                          {t('prov.check')}
                        </button>
                        {r.kind === 'speech' && r.dialect === 'elevenLabs' && r.hasKey && (
                          <button
                            onClick={() => setVoicesFor(voicesFor === r.id ? null : r.id)}
                            className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent"
                          >
                            {t('prov.voices')}
                          </button>
                        )}
                        <button
                          onClick={() => {
                            if (window.confirm(t('prov.confirmDelete'))) {
                              api(`/api/v1/providers/${r.id}`, { method: 'DELETE' })
                                .then(() => void refresh())
                                .catch((e: Error) => pushToast({ message: e.message }));
                            }
                          }}
                          className="rounded border border-edge px-1.5 py-0.5 text-[11px] text-bad hover:border-bad"
                        >
                          {t('prov.delete')}
                        </button>
                      </div>
                      {r.models.length > 0 && (
                        <p className="mt-1 truncate font-mono text-[11px] text-gray-500">
                          {r.models.join(', ')}
                        </p>
                      )}
                      {editing === r.id && renderForm()}
                      {voicesFor === r.id && <VoiceClonePanel recordId={r.id} />}
                      {keyFor === r.id && (
                        <form
                          className="mt-2 flex flex-wrap gap-1"
                          onSubmit={(e) => {
                            e.preventDefault();
                            if (!keyDraft.trim()) return;
                            api(`/api/v1/providers/${r.id}/key`, {
                              method: 'PUT',
                              body: JSON.stringify({ key: keyDraft }),
                            })
                              .then(() => {
                                setKeyFor(null);
                                void refresh();
                              })
                              .catch((e2: Error) => pushToast({ message: e2.message }));
                          }}
                        >
                          {r.hasKey && !keyDraft && (
                            <span className="w-full text-[11px] text-ok">● {t('prov.keySet')}</span>
                          )}
                          <input
                            type="password"
                            value={keyDraft}
                            onChange={(e) => setKeyDraft(e.target.value)}
                            placeholder={t('prov.keyPh')}
                            autoFocus
                            className="min-w-0 flex-1 rounded border border-edge bg-panel2 px-2 py-1 font-mono text-xs outline-none"
                          />
                          <button disabled={!keyDraft.trim()} className="rounded border border-accent px-2 py-1 text-xs text-accent disabled:opacity-40">
                            {t('prov.saveKey')}
                          </button>
                          {r.keySlot && (r.keyShared || 0) > 1 && (
                            <span className="w-full text-[11px] text-accent">
                              🔑 {t('prov.shared')} ×{r.keyShared}
                            </span>
                          )}
                          {r.hasKey && (
                            <button
                              type="button"
                              onClick={() => {
                                const extra = r.keySlot && (r.keyShared || 0) > 1 ? ` (${t('prov.shared')} ×${r.keyShared})` : '';
                                if (!window.confirm(`${t('prov.confirmClearKey')}${extra}`)) return;
                                api(`/api/v1/providers/${r.id}/key`, { method: 'DELETE' })
                                  .then(() => {
                                    setKeyFor(null);
                                    setKeyDraft('');
                                    void refresh();
                                  })
                                  .catch((e2: Error) => pushToast({ message: e2.message }));
                              }}
                              className="rounded border border-edge px-2 py-1 text-xs text-bad"
                            >
                              {t('prov.clearKey')}
                            </button>
                          )}
                        </form>
                      )}
                    </li>
                  ))}
                </ul>
              </div>
            ),
        )}
        {items.length === 0 && <p className="text-xs text-gray-500">{t('prov.empty')}</p>}
      </div>
    </div>
  );
}
