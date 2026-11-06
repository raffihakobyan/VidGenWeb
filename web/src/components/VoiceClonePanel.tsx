// Свои голоса записи (ElevenLabs): список + клонирование.
// Поток: имя → образец (5+ сек) → транскрипция на проверку → создать.
import { useEffect, useRef, useState } from 'react';
import { api, APIException, postForm } from '../api/client';
import { useT } from '../i18n';
import { useUI } from '../store/ui';

interface Voice {
  id: string;
  name: string;
  category?: string;
}

export function VoiceClonePanel({ recordId }: { recordId: string }) {
  const t = useT();
  const pushToast = useUI((s) => s.pushToast);
  const fileRef = useRef<HTMLInputElement>(null);
  const [voices, setVoices] = useState<Voice[]>([]);
  const [loading, setLoading] = useState(false);
  const [name, setName] = useState('');
  const [desc, setDesc] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [transcript, setTranscript] = useState('');
  const [transcribing, setTranscribing] = useState(false);
  const [creating, setCreating] = useState(false);

  const report = (e: unknown) => {
    if (e instanceof APIException) {
      pushToast({ message: e.message, action: e.action, details: e.details });
    } else {
      pushToast({ message: (e as Error).message });
    }
  };

  const refresh = () => {
    setLoading(true);
    api<{ items: Voice[] }>(`/api/v1/providers/${recordId}/voices`)
      .then((d) => setVoices(d.items))
      .catch(report)
      .finally(() => setLoading(false));
  };

  useEffect(() => {
    refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [recordId]);

  const transcribe = () => {
    if (!file) return;
    setTranscribing(true);
    setTranscript('');
    const fd = new FormData();
    fd.append('file', file);
    postForm<{ text: string }>(`/api/v1/providers/${recordId}/voices/transcribe`, fd)
      .then((d) => {
        setTranscript(d.text);
        if (!desc) setDesc(d.text.slice(0, 200));
      })
      .catch(report)
      .finally(() => setTranscribing(false));
  };

  const create = () => {
    if (!file || !name.trim()) return;
    setCreating(true);
    const fd = new FormData();
    fd.append('name', name.trim());
    if (desc.trim()) fd.append('description', desc.trim());
    fd.append('file', file);
    postForm<{ id: string; name: string }>(`/api/v1/providers/${recordId}/voices`, fd)
      .then(() => {
        pushToast({ message: t('prov.voiceCreated') });
        setName('');
        setDesc('');
        setFile(null);
        setTranscript('');
        refresh();
      })
      .catch(report)
      .finally(() => setCreating(false));
  };

  const inp = 'w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs outline-none';

  return (
    <div className="mt-2 space-y-2 rounded border border-edge p-2">
      <div className="flex items-center">
        <h5 className="text-xs font-semibold">{t('prov.voices')}</h5>
        <span className="flex-1" />
        <button
          onClick={refresh}
          disabled={loading}
          className="rounded border border-edge px-1.5 py-0.5 text-[11px] hover:border-accent disabled:opacity-40"
        >
          {t('prov.refresh')}
        </button>
      </div>
      {loading && voices.length === 0 && <p className="text-xs text-gray-500">…</p>}
      {voices.length > 0 && (
        <ul className="max-h-28 space-y-0.5 overflow-y-auto font-mono text-[11px] text-gray-400">
          {voices.map((v) => (
            <li key={v.id} title={v.id} className="truncate">
              {v.name} <span className="text-gray-600">· {v.id.slice(0, 8)}…</span>
              {v.category && v.category !== 'premade' && (
                <span className="ml-1 text-accent">· {t('voice.mineBadge')}</span>
              )}
            </li>
          ))}
        </ul>
      )}
      <div className="grid grid-cols-2 gap-1.5">
        <label className="text-xs text-gray-500">
          {t('prov.voiceName')}
          <input value={name} onChange={(e) => setName(e.target.value)} className={`${inp} mt-0.5`} />
        </label>
        <label className="text-xs text-gray-500">
          {t('prov.voiceDesc')}
          <input
            value={desc}
            onChange={(e) => setDesc(e.target.value)}
            className={`${inp} mt-0.5`}
          />
        </label>
      </div>
      <input
        ref={fileRef}
        type="file"
        accept="audio/*,.mp3,.wav,.m4a,.ogg,.flac"
        className="hidden"
        onChange={(e) => {
          setFile(e.target.files?.[0] ?? null);
          setTranscript('');
        }}
      />
      <button
        onClick={() => fileRef.current?.click()}
        className="w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
      >
        {file ? file.name : t('prov.voicePickFile')}
      </button>
      {file && !transcript && (
        <button
          onClick={transcribe}
          disabled={transcribing}
          className="w-full rounded border border-edge px-2 py-1 text-xs hover:border-accent disabled:opacity-40"
        >
          {transcribing ? t('prov.voiceTranscribing') : t('prov.voiceTranscribe')}
        </button>
      )}
      {transcript && (
        <p className="rounded border border-edge bg-panel2 p-1.5 text-xs text-gray-300">
          <span className="text-gray-500">{t('prov.voiceTranscript')}: </span>
          {transcript || '—'}
        </p>
      )}
      <button
        onClick={create}
        disabled={!file || !name.trim() || creating}
        className="w-full rounded border border-accent px-2 py-1 text-xs text-accent disabled:opacity-40"
      >
        {t('prov.voiceCreate')}
      </button>
      <p className="text-[11px] text-gray-500">{t('prov.voiceSampleHint')}</p>
    </div>
  );
}
