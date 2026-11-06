// Ручка положения субтитров поверх кадра превью: тянем — блок переезжает.
// Кадр рисует бэкенд, поэтому во время перетаскивания двигается сама ручка,
// а субтитры встают на место, когда её отпустили (одна команда — один undo).
import { useRef, useState } from 'react';
import { useT } from '../i18n';
import { useProject } from '../store/project';

interface Frame {
  x: number;
  y: number;
  w: number;
  h: number;
}

export function SubMoveHandle({ frame }: { frame: Frame }) {
  const t = useT();
  const seq = useProject((s) => s.doc?.sequences[0]);
  const projH = useProject((s) => s.doc?.project.height ?? 1920);
  const sendCommand = useProject((s) => s.sendCommand);
  const [drag, setDrag] = useState<{ x: number; y: number } | null>(null);
  const grab = useRef<{ px: number; py: number; x: number; y: number } | null>(null);
  if (!seq || frame.w <= 0 || frame.h <= 0) return null;
  const st = seq.subtitle ?? {};
  // Размеры стиля заданы при высоте кадра 1080; блок без posY стоит от низа.
  const k = projH / 1080;
  const blockH = ((st.sizePx || 54) * 2.6 * k) / projH;
  const restY = st.posY ?? 1 - ((st.marginV || 60) * k) / projH - blockH / 2;
  const pos = drag ?? { x: st.posX ?? 0.5, y: restY };
  const w = frame.w * 0.84;
  const h = Math.max(28, frame.h * blockH);
  const clamp = (v: number) => Math.min(0.97, Math.max(0.03, v));

  return (
    <div
      role="slider"
      aria-label={t('subs.moveInPreview')}
      aria-valuenow={Math.round(pos.y * 100)}
      tabIndex={0}
      title={t('subs.moveHint')}
      onPointerDown={(e) => {
        e.stopPropagation();
        e.currentTarget.setPointerCapture(e.pointerId);
        grab.current = { px: e.clientX, py: e.clientY, x: pos.x, y: pos.y };
        setDrag(pos);
      }}
      onPointerMove={(e) => {
        const g = grab.current;
        if (!g) return;
        let x = clamp(g.x + (e.clientX - g.px) / frame.w);
        const y = clamp(g.y + (e.clientY - g.py) / frame.h);
        if (Math.abs(x - 0.5) < 0.02) x = 0.5; // магнит к центру кадра
        setDrag({ x, y });
      }}
      onPointerUp={() => {
        const g = grab.current;
        grab.current = null;
        if (!g || !drag) return;
        if (drag.x === g.x && drag.y === g.y) {
          setDrag(null);
          return;
        }
        void sendCommand('seq.setSubStyle', {
          sequenceId: seq.id,
          posX: Math.round(drag.x * 1000) / 1000,
          posY: Math.round(drag.y * 1000) / 1000,
        }).then(() => setDrag(null));
      }}
      onDoubleClick={(e) => e.stopPropagation()}
      className="absolute z-30 cursor-move rounded border-2 border-accent bg-accent/15 shadow-[0_0_0_1px_rgba(0,0,0,0.7)]"
      style={{
        left: frame.x + pos.x * frame.w - w / 2,
        top: frame.y + pos.y * frame.h - h / 2,
        width: w,
        height: h,
        touchAction: 'none',
      }}
    >
      {/* Подпись — над рамкой, чтобы не закрывать сами субтитры. */}
      <span className="absolute -top-5 left-0 whitespace-nowrap rounded bg-accent px-1.5 text-[10px] font-semibold leading-4 text-black">
        ✥ {t('subs.moveLabel')}
      </span>
    </div>
  );
}
