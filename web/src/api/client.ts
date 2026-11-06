// API-клиент: docs/API-v1.md. Токен — из window (подставляет бэкенд)
// либо из localStorage (dev-режим через vite).
export interface APIErrorBody {
  message: string;
  action?: string;
  details?: string;
  code: string;
}

export class APIException extends Error {
  action: string;
  details: string;
  code: string;
  status: number;
  constructor(status: number, body: APIErrorBody) {
    super(body.message);
    this.status = status;
    this.action = body.action ?? '';
    this.details = body.details ?? '';
    this.code = body.code;
  }
}

declare global {
  interface Window {
    VIDGEN_TOKEN?: string;
  }
}

const PLACEHOLDER = '__VIDGEN_TOKEN__';

export function getToken(): string {
  const injected = window.VIDGEN_TOKEN;
  if (injected && injected !== PLACEHOLDER) return injected;
  return localStorage.getItem('vidgen_token') ?? '';
}

export function setManualToken(tok: string): void {
  localStorage.setItem('vidgen_token', tok);
}

export function tokenSource(): 'server' | 'manual' | 'none' {
  const injected = window.VIDGEN_TOKEN;
  if (injected && injected !== PLACEHOLDER) return 'server';
  return localStorage.getItem('vidgen_token') ? 'manual' : 'none';
}

export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${getToken()}`,
      ...(init?.headers ?? {}),
    },
  });
  if (res.status === 204) return undefined as T;
  const data: unknown = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = (data as { error?: APIErrorBody }).error ?? {
      message: httpFailed(res.status),
      code: 'http_error',
    };
    throw new APIException(res.status, err);
  }
  return data as T;
}

/** Сообщение об ответе без тела ошибки. Задаёт слой i18n (клиент о нём не знает). */
let httpFailed: (status: number) => string = (status) => `HTTP ${status}`;

export function setHttpFailedText(fn: (status: number) => string): void {
  httpFailed = fn;
}

/** POST multipart/form-data (загрузка файлов): ошибки — тем же APIException. */
export async function postForm<T>(path: string, fd: FormData): Promise<T> {
  const res = await fetch(path, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${getToken()}`,
    },
    body: fd,
  });
  const data: unknown = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = (data as { error?: APIErrorBody }).error ?? {
      message: httpFailed(res.status),
      code: 'http_error',
    };
    throw new APIException(res.status, err);
  }
  return data as T;
}

export interface Health {
  ok: boolean;
  version: string;
  ffmpeg: string;
  ytdlp?: string;
}

export const fetchHealth = () => api<Health>('/api/v1/health');

/** URL файла ассета для <img>/<video> (токен — query, т.к. заголовки не поставить). */
export function fileUrl(assetId: string, kind: 'original' | 'proxy' | 'thumb' | 'wave'): string {
  return `/api/v1/library/${assetId}/file?kind=${kind}&token=${encodeURIComponent(getToken())}`;
}

/** Скачивает готовый файл экспорта через браузер. */
export async function downloadExport(path: string): Promise<void> {
  const res = await fetch(`/api/v1/exports/file?path=${encodeURIComponent(path)}`, {
    headers: { Authorization: `Bearer ${getToken()}` },
  });
  if (!res.ok) throw new Error(res.status === 404 ? 'not_found' : `HTTP ${res.status}`);
  const blob = await res.blob();
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = path.split(/[\\/]/).pop() || 'video';
  a.click();
  // Отзываем позже: сразу после click() часть браузеров не успевает начать загрузку.
  setTimeout(() => URL.revokeObjectURL(a.href), 60_000);
}
