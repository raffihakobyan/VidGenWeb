// Оценка цены до запуска (§6.4): по первому usable-тарифу цепочки.
import { api } from './client';

export interface ProviderRecord {
  id: string;
  name: string;
  kind: string;
  dialect: string;
  models: string[];
  priceUnit: string;
  price: number;
  priceOut: number;
  currency: string;
  enabled: boolean;
  hasKey: boolean;
  preferOrder: number;
}

export async function speechRecords(): Promise<ProviderRecord[]> {
  const d = await api<{ items: ProviderRecord[] }>('/api/v1/providers?kind=speech');
  return d.items
    .filter((r) => r.enabled && r.hasKey)
    .sort((a, b) => a.preferOrder - b.preferOrder);
}

export async function imageRecords(): Promise<ProviderRecord[]> {
  const d = await api<{ items: ProviderRecord[] }>('/api/v1/providers?kind=image');
  return d.items
    .filter((r) => r.enabled && r.hasKey)
    .sort((a, b) => a.preferOrder - b.preferOrder);
}

/** Первая запись с ценой. null — оценить не по кому. */
export function priced(recs: ProviderRecord[]): ProviderRecord | null {
  return recs.find((r) => r.price > 0) ?? null;
}

/** Оценка озвучки: символы → цена. audio_min ≈ 900 символов/минута. */
export function estimateSpeech(rec: ProviderRecord, chars: number): number {
  switch (rec.priceUnit) {
    case '1k_chars':
      return (chars / 1000) * rec.price;
    case 'audio_min':
      return (chars / 900) * rec.price;
    case 'request':
      return rec.price;
    default:
      return 0;
  }
}

export function estimateImage(rec: ProviderRecord): number {
  return rec.priceUnit === 'image' || rec.priceUnit === 'request' ? rec.price : 0;
}

export function fmtCost(v: number, currency: string): string {
  if (v <= 0) return '—';
  return `${currency === 'USD' ? '$' : currency + ' '}${v < 0.01 ? '<0.01' : v.toFixed(v < 1 ? 3 : 2)}`;
}
