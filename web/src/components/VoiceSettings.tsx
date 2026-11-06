// Настройки озвучки (общие для Субтитров и модалки таймлайна):
// запись → модель → голос → язык, темп, формат, extras ElevenLabs.
// Набор полей зависит от диалекта записи (свои настройки у каждой).
import {
  estimateSpeech,
  fmtCost,
  priced,
} from '../api/pricing';
import { langNames, useT, type Lang } from '../i18n';
import { RecordPicker } from './RecordPicker';
import { useSpeechRecs } from './useSpeechRecs';
import { VoiceSelect } from './VoiceSelect';

export interface VoiceValue {
  recordId: string;
  model: string;
  voice: string;
  lang: string;
  rate: string;
  format: string;
  stability: string;
  similarity: string;
}

/** Темп: диалект → [min, max] (зеркало SynthesizeSpeech). */
const RATE_RANGE: Record<string, [number, number]> = {
  openAICompatible: [0.5, 2],
  inworld: [0.5, 2],
  kie: [0.7, 1.2],
};

/** Формат файла: диалект → варианты ('' = mp3 по умолчанию). */
const FORMATS: Record<string, string[]> = {
  openAICompatible: ['mp3', 'wav', 'opus', 'flac'],
  fishAudio: ['mp3', 'wav'],
  boson: ['mp3', 'wav'],
};

interface Props {
  v: VoiceValue;
  onChange: (patch: Partial<VoiceValue>) => void;
  /** Символов к озвучке — показать оценку цены. */
  chars?: number;
}

export function VoiceSettings({ v, onChange, chars }: Props) {
  const t = useT();
  const recs = useSpeechRecs();

  const dialect = recs.find((r) => r.id === v.recordId)?.dialect ?? '';

  const inp = 'mt-0.5 w-full rounded border border-edge bg-panel2 px-1 py-1 text-xs outline-none';
  const rateRange = RATE_RANGE[dialect];
  const formats = FORMATS[dialect];
  const priceRec = (v.recordId && recs.find((r) => r.id === v.recordId)) || priced(recs);

  return (
    <div className="space-y-1.5">
      <RecordPicker
        kind="speech"
        recordId={v.recordId}
        model={v.model}
        onRecord={(recordId) => onChange({ recordId, voice: '' })}
        onModel={(model) => onChange({ model })}
      />
      <div className="flex gap-1.5">
        <VoiceSelect
          recordId={v.recordId}
          recs={recs}
          model={v.model}
          value={v.voice}
          onSelect={(voice, recId) =>
            onChange(
              recId && recId !== v.recordId
                ? { voice, recordId: recId, model: '' } // чужая модель записи не подходит
                : { voice },
            )
          }
        />
        <label className="text-xs text-gray-500">
          {t('voice.lang')}
          <select value={v.lang} onChange={(e) => onChange({ lang: e.target.value })} className={inp}>
            {(Object.keys(langNames) as Lang[]).map((l) => (
              <option key={l} value={l}>
                {langNames[l]}
              </option>
            ))}
          </select>
        </label>
      </div>
      {(rateRange || formats || dialect === 'elevenLabs') && (
        <div className="flex gap-1.5">
          {rateRange && (
            <label className="flex-1 text-xs text-gray-500">
              {t('voice.rate')}: {v.rate || '1'}
              <input
                type="range"
                min={rateRange[0]}
                max={rateRange[1]}
                step={0.05}
                value={v.rate || '1'}
                onChange={(e) => onChange({ rate: e.target.value })}
                className="w-full"
              />
            </label>
          )}
          {formats && (
            <label className="text-xs text-gray-500">
              {t('voice.format')}
              <select
                value={v.format}
                onChange={(e) => onChange({ format: e.target.value })}
                className={inp}
              >
                <option value="">{t('voice.formatAuto')}</option>
                {formats
                  .filter((f) => f !== 'mp3')
                  .map((f) => (
                    <option key={f} value={f}>
                      {f}
                    </option>
                  ))}
              </select>
            </label>
          )}
          {dialect === 'elevenLabs' && (
            <>
              <label className="flex-1 text-xs text-gray-500">
                {t('voice.stability')}
                <input
                  type="number"
                  min={0}
                  max={1}
                  step={0.05}
                  value={v.stability}
                  onChange={(e) => onChange({ stability: e.target.value })}
                  placeholder={t('voice.byRecord')}
                  className={inp}
                />
              </label>
              <label className="flex-1 text-xs text-gray-500">
                {t('voice.similarity')}
                <input
                  type="number"
                  min={0}
                  max={1}
                  step={0.05}
                  value={v.similarity}
                  onChange={(e) => onChange({ similarity: e.target.value })}
                  placeholder={t('voice.byRecord')}
                  className={inp}
                />
              </label>
            </>
          )}
        </div>
      )}
      {chars !== undefined && (
        <p className="text-[11px] text-gray-500">
          {priceRec
            ? `${t('voice.estimate')}: ${fmtCost(estimateSpeech(priceRec, chars), priceRec.currency)} · ${priceRec.name}`
            : t('voice.noRecord')}
        </p>
      )}
    </div>
  );
}
