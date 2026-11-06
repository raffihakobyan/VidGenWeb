# VidGen Web

Веб-версия видеоредактора VidGen: короткие вертикальные ролики (Shorts, TikTok,
Reels) с закадровой озвучкой на армянском, русском и английском.

- Монтаж в браузере, тяжёлая работа — локальным бэкендом (один Go-бинарник).
- ИИ только через API-провайдеров (OpenAI-совместимые, Gemini, Anthropic,
  ElevenLabs, Fish Audio, Boson, Atlas, HuggingFace, Cloudflare, Inworld, kie.ai).
- Конвейер «тема → ролик»: сценарий, факты, сцены, озвучка, картинки, музыка, сборка.
- Субтитры, дакинг, LUFS, 8 пресетов экспорта, стоки и yt-dlp.

ТЗ: [WEB-TZ.md](WEB-TZ.md). API: [docs/API-v1.md](docs/API-v1.md).
Решения: [docs/DECISIONS.md](docs/DECISIONS.md). Изменения: [CHANGELOG.md](CHANGELOG.md).

## Быстрый старт

Нужны: `ffmpeg` + `ffprobe` в PATH (yt-dlp — по желанию).

```sh
# из исходников
go run ./cmd/vidgen-web -roots ~/Movies
# открыть http://127.0.0.1:12797
```

Готовые сборки — `dist/` после `./scripts/release.sh 1.0.0`
(Windows/macOS/Linux, фронт уже внутри). Детали — [README-INSTALL.md](README-INSTALL.md).

Флаги: `-data` (каталог данных), `-port` (по умолчанию 12797, только localhost),
`-roots` (разрешённые папки через запятую), `-ffmpeg`, `-loglevel`.

## Разработка

```sh
go build ./... && go test ./internal/...
cd web && npm install && npm run dev   # фронт на :5173 (прокси к :12797)
```

Контракт API стабилен (`/api/v1`), фронт и бэкенд меняются независимо.

## Безопасность

Ключи провайдеров — только в системной связке ключей ОС. Сервер слушает
только loopback, доступ — по токену. В логах и диагностике ключей нет.

---

# VidGen Web (EN)

Web video editor for short vertical clips with hy/ru/en voiceover.
Local Go backend + browser UI. AI via API providers only. See WEB-TZ.md (Russian).
