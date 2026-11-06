// «Сгенерировать субтитры»: язык и сервис распознавания перед запуском.
// Язык обязателен по смыслу: без него часть сервисов «слышит» только
// английский и армянскую речь превращает в английские слова.
import { useState } from 'react';
import { queueTranscribe, readSttSetup, saveSttSetup, type SttSetup } from '../commands/transcribe';
import { useT } from '../i18n';
import { useUI } from '../store/ui';
import { RecordPicker } from './RecordPicker';
import { useDialog, useEsc } from './useEsc';

const LANGS: [string, string][] = [
  ['hy', 'Հայերեն'],
  ['ru', 'Русский'],
  ['en', 'English'],
];

export function TranscribeModal() {
  const prompt = useUI((s) => s.sttPrompt);
  if (!prompt) return null;
  return <SttForm key={prompt.nonce} />;
}

function SttForm() {
  const t = useT();
  const prompt = useUI((s) => s.sttPrompt);
  const setPrompt = useUI((s) => s.setSttPrompt);
  const [v, setV] = useState<SttSetup>(readSttSetup);
  useEsc(() => setPrompt(null));
  const dialog = useDialog<HTMLFormElement>(t('cmd.track.transcribe'));
  if (!prompt) return null;
  const onTimeline = prompt.targets.some((tg) => tg.clips.length > 0);

  const submit = () => {
    saveSttSetup(v);
    setPrompt(null);
    void queueTranscribe(prompt, v);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24"
      onClick={() => setPrompt(null)}
    >
      <form
        {...dialog}
        className="w-96 rounded-lg border border-edge bg-panel p-4 outline-none"
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <h3 className="mb-3 font-semibold">{t('stt.title')}</h3>
        <label className="mb-1.5 block text-xs text-gray-500">
          {t('voice.lang')}
          <select
            autoFocus
            value={v.lang}
            onChange={(e) => setV((s) => ({ ...s, lang: e.target.value }))}
            className="mt-0.5 w-full rounded border border-edge bg-panel2 px-1.5 py-1 text-xs outline-none"
          >
            {LANGS.map(([code, name]) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
            <option value="">{t('stt.langAuto')}</option>
          </select>
        </label>
        {!v.lang && <p className="mb-1.5 text-[11px] text-warn">{t('stt.autoHint')}</p>}
        <RecordPicker
          kind="transcription"
          recordId={v.rec}
          model={v.model}
          onRecord={(rec) => setV((s) => ({ ...s, rec }))}
          onModel={(model) => setV((s) => ({ ...s, model }))}
        />
        <p className="mb-3 mt-2 text-[11px] text-gray-500">
          {t(onTimeline ? 'stt.replaceNote' : 'stt.wholeNote')}
        </p>
        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={() => setPrompt(null)}
            className="rounded border border-edge px-3 py-1 text-sm hover:border-accent"
          >
            {t('proj.cancel')}
          </button>
          <button className="rounded border border-accent px-3 py-1 text-sm text-accent">
            {t('stt.run')}
          </button>
        </div>
      </form>
    </div>
  );
}
