// Offline help (en).
import type { HelpTopic } from './index';

export const enTopics: HelpTopic[] = [
  {
    id: 'basics',
    title: 'Basics',
    blocks: [
      { p: 'VidGen Web edits short vertical videos with voiceover. The backend runs on your PC (http://127.0.0.1:12797); the browser is only the view: projects, queue and files live in the backend.' },
      { h: 'Screen' },
      { list: ['Left — library, subtitles, search.', 'Center — player and timeline.', 'Right — clip inspector or sequence audio.', 'Bottom — job queue.'] },
      { h: 'First steps' },
      { list: ['1. Import files in the library (paste a path).', '2. Create a project (+) and add files with “To timeline”.', '3. Cut (S), move, watch the player.', '4. Export with a preset ⤴.'] },
      { p: 'Every command lives in the Ctrl+K palette (⌘K on a Mac). Undo is Ctrl+Z (⌘Z); the project saves itself after each command.' },
    ],
  },
  {
    id: 'editing',
    title: 'Editing',
    blocks: [
      { p: 'Timeline: clips on video/audio/subtitle/overlay tracks. Time is exact (ticks) — edits never drift.' },
      { h: 'Operations' },
      { list: ['S splits the clip under the cursor, Shift+S splits everything.', 'Del deletes. Arrows step a frame, Shift+arrows a second.', 'Drag a body to move, edges to trim. The 🧲 magnet snaps to edges (⌘ disables).'] },
      { h: 'Groups' },
      { p: 'Linked clips (sound + video) move and split together. Splitting preserves groups.' },
      { h: 'Preview' },
      { p: 'The player frame is an exact render of (document, time). Green/yellow frames are safe zones, red masks are the TikTok UI. Drag the clip frame: body moves, corners scale, edges crop in crop mode.' },
    ],
  },
  {
    id: 'audio',
    title: 'Audio',
    blocks: [
      { p: 'Four-level volume: clip × envelope × track fader × master. You hear all of it in preview and export.' },
      { list: ['Fader and role (voice/music/sfx) live in the track header.', '🦆 Ducking writes music dips under voice into the envelope.', 'Master: gain and LUFS target (−14 social, −13 TikTok) — in the inspector with nothing selected.'] },
    ],
  },
  {
    id: 'library',
    title: 'Library',
    blocks: [
      { p: 'Import probes the file (ffprobe) and hashes SHA-256: duplicates collapse. The file is not copied — the library references the path.' },
      { list: ['Heavy video (4K, high bitrate) gets an automatic 720p proxy. Export always uses the original.', 'Thumbs and loudness waves build at import.', 'File moved — the card shows ⚠; relink: same hash restores quietly, else asks.', 'Tags live in the card; search covers name, path, tag, kind.'] },
      { p: 'Attribution (source/author/license) shows in the card and lands in export metadata.' },
    ],
  },
  {
    id: 'subs',
    title: 'Subtitles',
    blocks: [
      { p: 'The Subtitles tab: proofing, edits, SRT/VTT/ASS/CSV import/export, CPS splitting, font glyph check, style.' },
      { list: ['≈ means approximate timings (uniform, not from a provider).', 'Red CPS is too fast; the split button cuts by words.', '🔊 voices a cue (or all) onto the chosen track.', '📝 on a library file transcribes it into subtitles.'] },
      { p: 'Look lives under “Style”: ten ready presets, font, size, colors, UPPERCASE, a box behind the text, and how many words are on screen. Changes apply at once.' },
      { list: ['The spoken word can be highlighted by color or its own box, with an effect: zoom, pop, lift.', '“Move in preview” shows a frame over the picture — drag it and the subtitles follow.', 'Click a word under a cue to pick it: arrows move it, + and − resize, C changes color, 0 resets. Keys can be held.', 'Highlight follows word timings: exact for recognized cues, split by word length for typed ones.'] },
    ],
  },
  {
    id: 'pipeline',
    title: 'Pipeline',
    blocks: [
      { p: 'The 🎬 button: from a topic to a finished project. 8 steps: script → facts → scenes → voice → prompts → images → music → assembly.' },
      { list: ['Auto: launch and wait; steps can be disabled upfront.', 'Step by step: each step awaits review — accept/edit/regenerate/another model.', 'Batch: topics as a list, strictly one by one; batch never renders.', 'Repeating a topic reuses the cache. Editing resets only later steps.'] },
      { p: 'The assembled project is fully hand-editable: it is a regular editor project.' },
    ],
  },
  {
    id: 'providers',
    title: 'Providers',
    blocks: [
      { p: 'The ⚙ button: AI provider records by kind (text/image/speech/transcription). List order is the failover chain order.' },
      { list: ['Keys live only in the OS keyring and are never sent out.', 'Check validates the key with a cheap call and pulls the model list.', 'Failure (429/5xx) retries up to 3 times; 401/403 jumps to the next record; 3 failures in a row rest for 5 minutes.', 'Enter prices by hand (tariffs change) — then costs and pre-run estimates work.'] },
      { p: 'Own model: an OpenAI-compatible router record (Ollama, vLLM) — “Custom router”.' },
    ],
  },
  {
    id: 'nomodels',
    title: 'Why no local models',
    blocks: [
      { p: 'VidGen Web v1 neither downloads nor runs neural nets locally: generation goes only through API providers you configure yourself.' },
      { list: ['Pros: runs on any PC, models stay fresh, pay as you go.', 'Cons: needs internet and keys; generative steps need network (editing and export work offline).', 'Offline: previously imported media edits and exports without network.'] },
    ],
  },
  {
    id: 'export',
    title: 'Export',
    blocks: [
      { p: 'The ⤴ button: Shorts/TikTok/Reels presets, YouTube 1080p/4K, master, audio-only. Queue several presets at once.' },
      { list: ['Preflight runs first: errors (missing files, duration limit, disk space) block, warnings (glyphs, upscale, CPS) do not.', 'Bitrate derives from pixels × fps; audio AAC 192/48k; master is ProRes+PCM without normalization.', 'Double export is bit-identical (except container stamps).', 'Cover is a frame + attached_pic; source attribution lands in file metadata.'] },
    ],
  },
];
