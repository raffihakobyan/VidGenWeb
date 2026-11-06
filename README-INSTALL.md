# VidGen Web — установка

## Требования

- `ffmpeg` и `ffprobe` в PATH. Проверка: `ffmpeg -version`.
  - macOS: `brew install ffmpeg`
  - Windows: https://www.gyan.dev/ffmpeg/builds/ (распаковать, добавить bin в PATH)
  - Linux: пакетный менеджер (`apt install ffmpeg`)
- `yt-dlp` — по желанию (скачивание по ссылкам): https://github.com/yt-dlp/yt-dlp
- Современный десктопный браузер: Chrome/Edge 120+, Firefox 120+, Safari 17+.

## Запуск

1. Распакуйте архив.
2. Запустите:
   - macOS/Linux: `./vidgen-web -roots ~/Movies`
   - Windows: `vidgen-web.exe -roots "%USERPROFILE%\Videos"`
3. Откройте http://127.0.0.1:12797
4. Пройдите мастер первого запуска (проверка ffmpeg, ключи провайдеров).

Флаги: `-data` (где хранить данные), `-port`, `-roots` (папки проектов/медиа
через запятую), `-ffmpeg` (путь к ffmpeg), `-loglevel` (debug для диагностики).

## Замечания

- macOS Gatekeeper может заблокировать запуск: при первом старте
  `xattr -d com.apple.quarantine vidgen-web` (или «Открыть» через контекстное меню).
- Сервер слушает только localhost — снаружи недоступен.
- yt-dlp обновляется отдельно: кнопка в панели «Поиск» или `yt-dlp -U`.
- Данные: `~/.vidgen-web` (база, логи, производные, превью, экспорт).
