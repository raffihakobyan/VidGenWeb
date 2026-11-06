// Заглушки панелей W0: честно говорят, на каком этапе появятся.
import type { ReactNode } from 'react';

export function Panel({
  title,
  note,
  children,
  className = '',
}: {
  title: string;
  note: string;
  children?: ReactNode;
  className?: string;
}) {
  return (
    <section className={`flex flex-col bg-panel ${className}`}>
      <h2 className="px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-gray-400">
        {title}
      </h2>
      <div className="flex flex-1 items-center justify-center p-3 text-center text-xs text-gray-500">
        {children ?? <p>{note}</p>}
      </div>
    </section>
  );
}
