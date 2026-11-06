// Редактор субтитров: вычитка, CPS, импорт/экспорт, глифы, стиль (§8).
import { useEffect, useRef, useState } from 'react';
import { api, getToken } from '../api/client';
import { clipsOf, cueWordsOf, fmtTime, toBase, type Clip } from '../api/types';
import { readVoiceSetup, saveVoiceSetup } from '../commands/insert';
import { useWordKeys } from '../commands/useWordKeys';
import { useT } from '../i18n';
import { useJobs } from '../store/jobs';
import { useProject } from '../store/project';
import { useUI } from '../store/ui';
import { useView } from '../store/view';
import { SubStylePanel, type FontItem } from './SubStylePanel';
import { VoiceSettings, type VoiceValue } from './VoiceSettings';

function cpsOf(text: string, durTicks: number): number {
  if (durTicks <= 0) return 0;
  let n = 0;
  for (const ch of text) {
    if (ch !== ' ' && ch !== '\n' && ch !== '\t') n++;
  }
  return n / (durTicks / 60000);
}

function SegRow({
  seqId,
  clip,
  maxCPS,
  onVoice,
}: {
  seqId: string;
  clip: Clip;
  maxCPS: number;
  onVoice: (id: string) => void;
}) {
  const t = useT();
  const sendCommand = useProject((s) => s.sendCommand);
  const [text, setText] = useState(clip.text || '');
  useEffect(() => setText(clip.text || ''), [clip.text, clip.id]);
  const cps = cpsOf(clip.text || '', toBase(clip.range.dur));
  const start = toBase(clip.range.start);
  const wordSel = useView((s) => s.wordSel);
  const setWordSel = useView((s) => s.setWordSel);
  const setCursor = useView((s) => s.setCursor);
  const words = cueWordsOf(clip);
  const commit = () => {
    if (text !== (clip.text || '')) {
      void sendCommand('clip.setText', { sequenceId: seqId, clipId: clip.id, text });
    }
  };
  return (
    <li className="rounded border border-edge p-1.5">
      <div className="mb-1 flex items-center gap-2 font-mono text-[11px] text-gray-400">
        <span>
          {fmtTime(start)} → {fmtTime(start + toBase(clip.range.dur))}
        </span>
        <span className={cps > maxCPS ? 'text-bad' : ''}>
          {cps.toFixed(1)} {t('subs.cps')}
        </span>
        {clip.approx && <span className="text-warn">{t('subs.approx')}</span>}
        {!!clip.conf && clip.conf < 0.7 && (
          <span className="text-bad">
            {t('subs.lowConf')} {Math.round(clip.conf * 100)}%
          </span>
        )}
        <span className="flex-1" />
        <button
          title={t('voice.one')}
          onClick={() => onVoice(clip.id)}
          className="rounded border border-edge px-1 hover:border-accent"
        >
          🔊
        </button>
        <button
          title={t('subs.splitSeg')}
          onClick={() =>
            void sendCommand('clip.split', {
              sequenceId: seqId,
              clipId: clip.id,
              atTicks: start + Math.round(toBase(clip.range.dur) / 2),
            })
          }
          className="rounded border border-edge px-1 hover:border-accent"
        >
          ✂
        </button>
        <button
          title={t('subs.delSeg')}
          aria-label={t('subs.delSeg')}
          onClick={() => void sendCommand('clip.remove', { sequenceId: seqId, clipId: clip.id })}
          className="rounded border border-edge px-1 text-bad hover:border-bad"
        >
          ✕
        </button>
      </div>
      <textarea
        value={text}
        onChange={(e) => setText(e.target.value)}
        onBlur={commit}
        rows={2}
        className="w-full resize-y rounded border border-edge bg-panel2 px-1.5 py-1 text-xs outline-none focus:border-accent"
      />
      <div className="mt-1 flex flex-wrap gap-1" title={t('subs.wordsTitle')}>
        {words.map((w, i) => {
          const on = wordSel?.clipId === clip.id && wordSel.index === i;
          const edited = !!(w.scale || w.dx || w.dy || w.color);
          return (
            <button
              key={i}
              onClick={() => {
                setWordSel(on ? null : { clipId: clip.id, index: i });
                // Курсор — на слово: в превью видно именно его звучащим.
                if (!on) setCursor({ ticks: start + Math.max(0, w.start) + 600, timescale: 60000 });
              }}
              className={`rounded border px-1 py-0.5 text-[11px] ${
                on ? 'border-accent bg-accent/15 text-accent' : edited ? 'border-warn text-gray-200' : 'border-edge text-gray-400 hover:border-gray-500'
              }`}
              style={w.color ? { color: `#${w.color}` } : undefined}
            >
              {w.text}
            </button>
          );
        })}
      </div>
      {wordSel?.clipId === clip.id && <p className="mt-1 text-[10px] text-gray-500">{t('subs.wordHint')}</p>}
    </li>
  );
}

export function SubsPanel() {
  const t = useT();
  useWordKeys();
  const doc = useProject((s) => s.doc);
  const projectId = useProject((s) => s.projectId);
  const sendCommand = useProject((s) => s.sendCommand);
  const open = useProject((s) => s.open);
  const cursor = useView((s) => s.cursor);
  const pushToast = useUI((s) => s.pushToast);
  const fileRef = useRef<HTMLInputElement>(null);
  const [fileName, setFileName] = useState('');
  const [fileText, setFileText] = useState('');
  // Лимит скорости чтения живёт в стиле секвенции; черновик — пока поле правят.
  const [maxDraft, setMaxCPS] = useState<number | null>(null);
  const [voicing, setVoicing] = useState(false);
  const [glyphs, setGlyphs] = useState<{ font: string; missing: string[] } | null>(null);
  const [fonts, setFonts] = useState<FontItem[]>([]);
  // Настройки голоса — общие с модалкой таймлайна (читай/пиши через setup).
  const [voiceTrack, setVoiceTrack] = useState(() => readVoiceSetup().track);
  const [vs, setVs] = useState<VoiceValue>(() => {
    const s = readVoiceSetup();
    return {
      recordId: s.rec,
      model: s.model,
      voice: s.name,
      lang: s.lang || 'hy',
      rate: s.rate,
      format: s.format,
      stability: s.stability,
      similarity: s.similarity,
    };
  });
  const refreshJobs = useJobs((s) => s.refresh);

  const seq = doc?.sequences[0];
  const clips: { clip: Clip }[] = [];
  if (seq) {
    for (const tr of seq.tracks) {
      if (tr.kind !== 'subtitle') continue;
      for (const c of clipsOf(tr)) {
        if (c.kind === 'subtitle' || c.kind === 'text') clips.push({ clip: c });
      }
    }
    clips.sort((a, b) => toBase(a.clip.range.start) - toBase(b.clip.range.start));
  }
  const styleMaxCPS = seq?.subtitle?.maxCPS || 20;
  const maxCPS = maxDraft ?? styleMaxCPS;

  useEffect(() => {
    api<{ items: FontItem[] }>('/api/v1/fonts')
      .then((d) => setFonts(d.items))
      .catch(() => {});
  }, []);

  useEffect(() => {
    saveVoiceSetup({
      rec: vs.recordId,
      model: vs.model,
      name: vs.voice,
      lang: vs.lang,
      track: voiceTrack,
      rate: vs.rate,
      format: vs.format,
      stability: vs.stability,
      similarity: vs.similarity,
    });
  }, [vs, voiceTrack]);

  if (!doc || !seq || !projectId) {
    return <p className="p-3 text-xs text-gray-500">{t('err.noProject')}</p>;
  }

  const audioTracks = seq.tracks.filter((tr) => tr.kind === 'audio');
  const effTrack = voiceTrack || audioTracks[0]?.id || '';
  const totalChars = clips.reduce((n, c) => n + [...(c.clip.text || '')].length, 0);

  const voiceCues = (ids: string[]) => {
    if (!effTrack) {
      pushToast({ message: t('voice.noTrack') });
      return;
    }
    const extra: Record<string, string> = {};
    if (vs.stability !== '') extra.stability = vs.stability;
    if (vs.similarity !== '') extra.similarity_boost = vs.similarity;
    if (voicing) return; // двойной клик — это две платные задачи
    setVoicing(true);
    api('/api/v1/jobs', {
      method: 'POST',
      body: JSON.stringify({
        kind: 'speech.voiceover',
        params: {
          mode: 'cues',
          projectId,
          seqId: seq.id,
          cueIds: ids,
          trackId: effTrack,
          voice: vs.voice || undefined,
          model: vs.model || undefined,
          recordId: vs.recordId || undefined,
          lang: vs.lang,
          rate: vs.rate ? Number(vs.rate) : undefined,
          format: vs.format || undefined,
          ...(Object.keys(extra).length ? { extra } : {}),
        },
      }),
    })
      .then(() => {
        pushToast({ message: t('voice.queued') });
        void refreshJobs();
      })
      .catch((e: Error) => pushToast({ message: e.message }))
      .finally(() => setVoicing(false));
  };

  const download = (format: string) => {
    fetch(`/api/v1/projects/${projectId}/subtitles/export?format=${format}`, {
      headers: { Authorization: `Bearer ${getToken()}` },
    })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const blob = await res.blob();
        const a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = `subs.${format}`;
        a.click();
        URL.revokeObjectURL(a.href);
      })
      .catch((e: Error) => pushToast({ message: e.message }));
  };

  return (
    // data-word-scope: клики внутри панели не снимают выбор слова (useWordKeys).
    <div className="flex h-full flex-col" data-word-scope>
      <div className="space-y-2 overflow-y-auto p-2">
        <DictEditor />
        <button
          onClick={() =>
            void sendCommand('clip.add', {
              sequenceId: seq.id,
              trackId: seq.tracks.find((tr) => tr.kind === 'subtitle')?.id,
              kind: 'subtitle',
              text: '',
              name: t('subs.newCue'),
              atTicks: toBase(cursor),
              durTicks: 120000,
              mode: 'insert',
            })
          }
          className="w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
        >
          {t('subs.add')}
        </button>
        <div className="space-y-1.5 rounded border border-edge p-2">
          <VoiceSettings v={vs} onChange={(p) => setVs((s) => ({ ...s, ...p }))} chars={totalChars} />
          <label className="block text-xs text-gray-500">
            {t('voice.track')}
            <select
              value={effTrack}
              onChange={(e) => setVoiceTrack(e.target.value)}
              className="mt-0.5 w-full rounded border border-edge bg-panel2 px-1 py-1"
            >
              {audioTracks.map((tr) => (
                <option key={tr.id} value={tr.id}>
                  {tr.name}
                </option>
              ))}
            </select>
          </label>
          <button
            disabled={clips.length === 0 || voicing}
            onClick={() => voiceCues(clips.map((c) => c.clip.id))}
            className="w-full rounded border border-accent px-2 py-1 text-xs text-accent disabled:opacity-40"
          >
            🔊 {t('voice.all')}
          </button>
        </div>
        <ul className="space-y-1.5">
          {clips.length === 0 && <li className="text-xs text-gray-500">{t('subs.empty')}</li>}
          {clips.map(({ clip }) => (
            <SegRow
              key={clip.id}
              seqId={seq.id}
              clip={clip}
              maxCPS={styleMaxCPS}
              onVoice={(id) => voiceCues([id])}
            />
          ))}
        </ul>
        <details className="rounded border border-edge p-2">
          <summary className="cursor-pointer text-xs">{t('subs.importTitle')}</summary>
          <div className="mt-2 space-y-1.5">
            <input
              ref={fileRef}
              type="file"
              accept=".srt,.vtt,.ass,.ssa,.csv"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0];
                if (!f) return;
                setFileName(f.name);
                void f.text().then(setFileText);
              }}
            />
            <button
              onClick={() => fileRef.current?.click()}
              className="w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
            >
              {fileName || t('subs.pickFile')}
            </button>
            <button
              disabled={!fileText}
              onClick={() =>
                api<{ imported: number }>(`/api/v1/projects/${projectId}/subtitles/import`, {
                  method: 'POST',
                  body: JSON.stringify({ filename: fileName, content: fileText }),
                })
                  .then(() => {
                    setFileName('');
                    setFileText('');
                    return open(projectId);
                  })
                  .catch((e: Error) => pushToast({ message: e.message }))
              }
              className="w-full rounded border border-accent px-2 py-1 text-xs text-accent disabled:opacity-40"
            >
              {t('subs.importBtn')}
            </button>
          </div>
        </details>
        <details className="rounded border border-edge p-2">
          <summary className="cursor-pointer text-xs">{t('subs.exportTitle')}</summary>
          <div className="mt-2 flex gap-1">
            {['srt', 'vtt', 'ass', 'csv'].map((f) => (
              <button
                key={f}
                onClick={() => download(f)}
                className="flex-1 rounded border border-edge bg-panel2 px-1 py-1 font-mono text-xs hover:border-accent"
              >
                {f}
              </button>
            ))}
          </div>
        </details>
        <div className="flex items-center gap-1.5 rounded border border-edge p-2">
          <span className="text-xs text-gray-500">{t('subs.maxCPS')}</span>
          <input
            type="number"
            value={maxCPS}
            onChange={(e) => setMaxCPS(Number(e.target.value))}
            onBlur={() => {
              if (maxCPS > 0 && maxCPS !== styleMaxCPS) {
                void sendCommand('seq.setSubStyle', { sequenceId: seq.id, maxCPS }).then(() => setMaxCPS(null));
              } else setMaxCPS(null);
            }}
            className="w-14 rounded border border-edge bg-panel2 px-1 py-0.5 text-xs outline-none"
          />
          <button
            onClick={() => void sendCommand('subtitle.splitCPS', { sequenceId: seq.id, maxCPS })}
            className="flex-1 rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
          >
            {t('subs.splitCPS')}
          </button>
        </div>
        <div className="rounded border border-edge p-2">
          <button
            onClick={() =>
              api<{ font: string; missing: string[] }>(
                `/api/v1/projects/${projectId}/subtitles/glyphs`,
              )
                .then(setGlyphs)
                .catch((e: Error) => pushToast({ message: e.message }))
            }
            className="w-full rounded border border-edge bg-panel2 px-2 py-1 text-xs hover:border-accent"
          >
            {t('subs.glyphs')}
          </button>
          {glyphs && (
            <p className="mt-1.5 text-xs">
              {glyphs.missing.length === 0 ? (
                <span className="text-ok">{t('subs.glyphsOk')}</span>
              ) : (
                <span className="text-bad">
                  {t('subs.glyphsMissing')} {glyphs.missing.join(' ')}
                </span>
              )}
            </p>
          )}
        </div>
        <details open className="rounded border border-edge p-2">
          <summary className="cursor-pointer text-xs">{t('subs.style')}</summary>
          <SubStylePanel key={seq.id} seq={seq} fonts={fonts} />
        </details>
      </div>
    </div>
  );
}

interface DictEntry {
  lang: string;
  match: string;
  replace: string;
}

function DictEditor() {
  const t = useT();
  const doc = useProject((s) => s.doc);
  const sendCommand = useProject((s) => s.sendCommand);
  const pushToast = useUI((s) => s.pushToast);
  const [global, setGlobal] = useState<DictEntry[]>([]);
  const [scope, setScope] = useState<'global' | 'project'>('global');
  const [match, setMatch] = useState('');
  const [replace, setReplace] = useState('');

  const reload = () =>
    api<{ items: DictEntry[] }>('/api/v1/dict')
      .then((d) => setGlobal(d.items))
      .catch(() => {});
  useEffect(() => {
    void reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const projectDict: DictEntry[] = (doc?.project.dict ?? []).map((e) => ({
    lang: e.lang || '',
    match: e.match,
    replace: e.replace,
  }));
  const shown = scope === 'global' ? global : projectDict;

  const add = () => {
    if (!match.trim()) return;
    if (scope === 'global') {
      api('/api/v1/dict', {
        method: 'POST',
        body: JSON.stringify({ match: match.trim(), replace }),
      })
        .then(() => {
          setMatch('');
          setReplace('');
          void reload();
        })
        .catch((e: Error) => pushToast({ message: e.message }));
    } else {
      void sendCommand('project.dictSet', {
        entries: [...projectDict, { match: match.trim(), replace, lang: '' }],
      }).then(() => {
        setMatch('');
        setReplace('');
      });
    }
  };

  const del = (m: string, lang: string) => {
    if (scope === 'global') {
      api(`/api/v1/dict?lang=${encodeURIComponent(lang)}&match=${encodeURIComponent(m)}`, {
        method: 'DELETE',
      })
        .then(() => void reload())
        .catch((e: Error) => pushToast({ message: e.message }));
    } else {
      void sendCommand('project.dictSet', {
        entries: projectDict.filter((e) => !(e.match === m && (e.lang || '') === lang)),
      });
    }
  };

  return (
    <details className="rounded border border-edge p-2">
      <summary className="cursor-pointer text-xs">{t('dict.title')}</summary>
      <div className="mt-2 space-y-1.5">
        <div className="flex gap-1 text-xs">
          <button
            onClick={() => setScope('global')}
            className={`flex-1 rounded border px-1 py-0.5 ${scope === 'global' ? 'border-accent text-accent' : 'border-edge'}`}
          >
            {t('dict.global')}
          </button>
          <button
            onClick={() => setScope('project')}
            className={`flex-1 rounded border px-1 py-0.5 ${scope === 'project' ? 'border-accent text-accent' : 'border-edge'}`}
          >
            {t('dict.project')}
          </button>
        </div>
        <ul className="max-h-24 space-y-0.5 overflow-y-auto text-xs">
          {shown.length === 0 && <li className="text-gray-500">{t('dict.empty')}</li>}
          {shown.map((e) => (
            <li key={e.lang + '|' + e.match} className="flex items-center gap-1">
              <span className="min-w-0 flex-1 truncate font-mono text-[11px]">
                {e.match} → {e.replace}
              </span>
              <button
                onClick={() => del(e.match, e.lang || '')}
                aria-label={t('subs.delSeg')}
                className="text-bad hover:opacity-70"
              >
                ✕
              </button>
            </li>
          ))}
        </ul>
        <div className="flex gap-1">
          <input
            value={match}
            onChange={(e) => setMatch(e.target.value)}
            placeholder={t('dict.match')}
            className="min-w-0 flex-1 rounded border border-edge bg-panel2 px-1.5 py-1 text-xs outline-none"
          />
          <input
            value={replace}
            onChange={(e) => setReplace(e.target.value)}
            placeholder={t('dict.replace')}
            className="min-w-0 flex-1 rounded border border-edge bg-panel2 px-1.5 py-1 text-xs outline-none"
          />
          <button
            onClick={add}
            className="shrink-0 rounded border border-edge px-2 py-1 text-xs hover:border-accent"
          >
            +
          </button>
        </div>
      </div>
    </details>
  );
}
