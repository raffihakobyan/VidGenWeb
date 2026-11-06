// Ввод текста для вставки (текст/субтитр/озвучка). Открывается командами меню,
// точка вставки едет в сторе вместе с видом (useUI.textPrompt).
// Вид voice — с полными настройками озвучки (общие с Субтитрами)
// и блоками диалога: каждый блок — свой диктор.
import { useRef, useState } from 'react';
import { insertTextAt, readVoiceSetup, saveVoiceSetup, voiceoverTextAt } from '../commands/insert';
import { useT, type MsgKey } from '../i18n';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';
import { useSpeechRecs } from './useSpeechRecs';
import { VoiceSelect } from './VoiceSelect';
import { VoiceSettings, type VoiceValue } from './VoiceSettings';

const TITLES = {
  text: 'prompt.textTitle',
  sub: 'prompt.subTitle',
  voice: 'prompt.voiceTitle',
} satisfies Record<string, MsgKey>;

function setupToValue(): VoiceValue {
  const s = readVoiceSetup();
  return {
    recordId: s.rec,
    model: s.model,
    voice: s.name,
    lang: s.lang,
    rate: s.rate,
    format: s.format,
    stability: s.stability,
    similarity: s.similarity,
  };
}

export function TextPromptModal() {
  const prompt = useUI((s) => s.textPrompt);
  if (!prompt) return null;
  return <PromptForm key={prompt.nonce} kind={prompt.kind} />;
}

interface Block {
  key: number;
  text: string;
  voice: string;
}

function PromptForm({ kind }: { kind: 'text' | 'sub' | 'voice' }) {
  const t = useT();
  const prompt = useUI((s) => s.textPrompt);
  const setPrompt = useUI((s) => s.setTextPrompt);
  const [text, setText] = useState('');
  const [vs, setVs] = useState<VoiceValue>(setupToValue);
  const [blocks, setBlocks] = useState<Block[]>([]);
  const recs = useSpeechRecs();
  const keyRef = useRef(1);
  useEsc(() => setPrompt(null));
  const dialog = useDialog<HTMLFormElement>(t(TITLES[kind]));
  if (!prompt) return null;
  const isVoice = kind === 'voice';

  const patchBlock = (key: number, p: Partial<Block>) =>
    setBlocks((s) => s.map((b) => (b.key === key ? { ...b, ...p } : b)));

  const totalChars =
    text.trim().length + blocks.reduce((n, b) => n + b.text.trim().length, 0);

  const submit = () => {
    if (!prompt) return;
    const turns = [
      { text: text.trim(), voice: vs.voice },
      ...blocks.map((b) => ({ text: b.text.trim(), voice: b.voice || vs.voice })),
    ].filter((x) => x.text);
    if (turns.length === 0) return;
    const point = prompt.point;
    setPrompt(null);
    if (kind === 'voice') {
      saveVoiceSetup({
        ...readVoiceSetup(),
        rec: vs.recordId,
        model: vs.model,
        name: vs.voice,
        lang: vs.lang,
        rate: vs.rate,
        format: vs.format,
        stability: vs.stability,
        similarity: vs.similarity,
      });
      void voiceoverTextAt(
        point,
        text.trim(),
        blocks.length ? turns : undefined,
      );
    } else {
      void insertTextAt(point, kind === 'sub' ? 'subtitle' : 'text', turns[0].text);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24"
      onClick={() => setPrompt(null)}
    >
      <form
        {...dialog}
        className={`${isVoice ? 'w-[480px]' : 'w-96'} max-h-[80vh] overflow-y-auto rounded-lg border border-edge bg-panel p-4 outline-none`}
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <h3 className="mb-3 font-semibold">{t(TITLES[kind])}</h3>
        {isVoice && (
          <div className="mb-3">
            <VoiceSettings
              v={vs}
              onChange={(p) => setVs((s) => ({ ...s, ...p }))}
              chars={totalChars}
            />
          </div>
        )}
        <textarea
          autoFocus
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={t('prompt.ph')}
          rows={isVoice ? 5 : 3}
          className="mb-3 w-full resize-y rounded border border-edge bg-panel2 px-2 py-1.5 text-sm outline-none focus:border-accent"
        />
        {isVoice &&
          blocks.map((b) => (
            <div key={b.key} className="mb-3 space-y-1.5 rounded border border-edge p-2">
              <div className="flex items-end gap-1.5">
                <VoiceSelect
                  recordId={vs.recordId}
                  recs={recs}
                  model={vs.model}
                  value={b.voice}
                  onSelect={(voice) => patchBlock(b.key, { voice })}
                />
                <button
                  type="button"
                  title={t('prompt.removeBlock')}
                  aria-label={t('prompt.removeBlock')}
                  onClick={() => setBlocks((s) => s.filter((x) => x.key !== b.key))}
                  className="rounded border border-edge px-2 py-1 text-xs text-gray-500 hover:border-bad hover:text-bad"
                >
                  ✕
                </button>
              </div>
              <textarea
                value={b.text}
                onChange={(e) => patchBlock(b.key, { text: e.target.value })}
                placeholder={t('prompt.ph')}
                rows={3}
                className="w-full resize-y rounded border border-edge bg-panel2 px-2 py-1.5 text-sm outline-none focus:border-accent"
              />
            </div>
          ))}
        <div className={`flex gap-2 ${isVoice ? 'justify-between' : 'justify-end'}`}>
          {isVoice && (
            <button
              type="button"
              onClick={() => {
                keyRef.current += 1;
                setBlocks((s) => [...s, { key: keyRef.current, text: '', voice: vs.voice }]);
              }}
              className="rounded border border-edge px-3 py-1 text-sm hover:border-accent"
            >
              {t('prompt.addBlock')}
            </button>
          )}
          <span className="flex gap-2">
            <button
              type="button"
              onClick={() => setPrompt(null)}
              className="rounded border border-edge px-3 py-1 text-sm hover:border-accent"
            >
              {t('proj.cancel')}
            </button>
            <button
              disabled={totalChars === 0}
              className="rounded border border-accent px-3 py-1 text-sm text-accent disabled:opacity-40"
            >
              {isVoice ? t('voice.queue') : t('insp.apply')}
            </button>
          </span>
        </div>
      </form>
    </div>
  );
}
