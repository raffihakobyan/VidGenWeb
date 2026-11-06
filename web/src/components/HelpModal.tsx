// Офлайн-справка: топики, Что нового, диагностика, клавиши.
import { useEffect, useState } from 'react';
import { changelog, getTopics, type HelpBlock } from '../help';
import { useLang, useT } from '../i18n';
import { useUI } from '../store/ui';
import { useDialog, useEsc } from './useEsc';

function Block({ b }: { b: HelpBlock }) {
  if ('h' in b) return <h4 className="mt-3 font-semibold">{b.h}</h4>;
  if ('p' in b) return <p className="mt-1.5 text-gray-300">{b.p}</p>;
  if ('list' in b)
    return (
      <ul className="mt-1.5 list-disc space-y-1 pl-5 text-gray-300">
        {b.list.map((x, i) => (
          <li key={i}>{x}</li>
        ))}
      </ul>
    );
  return <pre className="mt-1.5 overflow-auto rounded bg-panel2 p-2 font-mono text-[11px]">{b.code}</pre>;
}

export function HelpModal() {
  const t = useT();
  const lang = useLang((s) => s.lang);
  const topic = useUI((s) => s.helpTopic);
  const setHelp = useUI((s) => s.setHelp);
  const setKeys = useUI((s) => s.setKeys);
  const [tab, setTab] = useState<string>(topic || 'basics');
  useEsc(() => setHelp(null));
  const dialog = useDialog<HTMLDivElement>(t('help.title'));

  useEffect(() => {
    if (topic) setTab(topic);
  }, [topic]);

  const topics = getTopics(lang);
  const cur = topics.find((x) => x.id === tab);

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/60 p-4" onClick={() => setHelp(null)}>
      <div {...dialog} className="flex max-h-[85vh] w-[680px] rounded-lg border border-edge bg-panel outline-none" onClick={(e) => e.stopPropagation()}>
        <div className="w-44 shrink-0 border-r border-edge p-2">
          <h3 className="px-2 py-1 font-semibold">? {t('help.title')}</h3>
          <ul className="space-y-0.5">
            {topics.map((x) => (
              <li key={x.id}>
                <button onClick={() => setTab(x.id)} className={`w-full rounded px-2 py-1 text-left text-xs ${tab === x.id ? 'bg-panel2 text-accent' : 'hover:bg-panel2'}`}>
                  {x.title}
                </button>
              </li>
            ))}
            <li>
              <button onClick={() => setTab('__new')} className={`w-full rounded px-2 py-1 text-left text-xs ${tab === '__new' ? 'bg-panel2 text-accent' : 'hover:bg-panel2'}`}>
                ✨ {t('help.whatsnew')}
              </button>
            </li>
          </ul>
          <div className="mt-3 space-y-1 border-t border-edge pt-2">
            <button onClick={() => { setHelp(null); setKeys(true); }} className="w-full rounded border border-edge px-2 py-1 text-xs hover:border-accent">
              ⌨ {t('help.keys')}
            </button>
          </div>
        </div>
        <div className="min-w-0 flex-1 overflow-y-auto p-4 text-sm">
          {tab === '__new' ? (
            <div>
              <h3 className="font-semibold">✨ {t('help.whatsnew')}</h3>
              {changelog[lang].map((c) => (
                <div key={c.version} className="mt-2">
                  <p className="font-mono text-xs text-gray-500">{c.version} · {c.date}</p>
                  <ul className="mt-1 list-disc space-y-1 pl-5 text-gray-300">
                    {c.items.map((x, i) => (
                      <li key={i}>{x}</li>
                    ))}
                  </ul>
                </div>
              ))}
            </div>
          ) : (
            cur && (
              <div>
                <h3 className="font-semibold">{cur.title}</h3>
                {cur.blocks.map((b, i) => (
                  <Block key={i} b={b} />
                ))}
              </div>
            )
          )}
        </div>
        <button onClick={() => setHelp(null)} aria-label={t('common.close')} className="p-2 text-gray-500 hover:text-gray-300">✕</button>
      </div>
    </div>
  );
}

// HelpDot — контекстный «?» у панелей.
export function HelpDot({ topic }: { topic: string }) {
  const t = useT();
  const setHelp = useUI((s) => s.setHelp);
  return (
    <button
      onClick={() => setHelp(topic)}
      title={t('help.title')}
      aria-label={t('help.title')}
      className="ml-1 rounded-full border border-edge px-1 text-[10px] text-gray-500 hover:border-accent hover:text-accent"
    >
      ?
    </button>
  );
}
