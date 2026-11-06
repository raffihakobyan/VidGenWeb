// Локализованные имена видов дорожек/клипов/ассетов.
import type { MsgKey } from '../i18n';

export const TRACK_KIND: Record<string, MsgKey> = {
  video: 'track.kindVideo',
  audio: 'track.kindAudio',
  subtitle: 'track.kindSubtitle',
  overlay: 'track.kindOverlay',
};

export const CLIP_KIND: Record<string, MsgKey> = {
  video: 'track.kindVideo',
  image: 'clip.kindImage',
  audio: 'track.kindAudio',
  text: 'clip.kindText',
  subtitle: 'clip.kindSubtitle',
};

export function trackKindName(kind: string, t: (k: MsgKey) => string): string {
  return TRACK_KIND[kind] ? t(TRACK_KIND[kind]) : kind;
}

export function clipKindName(kind: string, t: (k: MsgKey) => string): string {
  return CLIP_KIND[kind] ? t(CLIP_KIND[kind]) : kind;
}
