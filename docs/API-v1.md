# API-контракт v1 (WEB-TZ §20)

Стабильная граница фронт ↔ бэкенд. Префикс `/api/v1`.
Изменения — только обратно совместимо: новые поля опциональны,
старые не переименовываются и не меняют тип.

## Общие правила

- Формат времени везде — рациональный: `{"ticks": int64, "timescale": int32}`.
  `float` во времени запрещён (WEB-TZ §3).
- Ошибка: `{"error": {"message": "словами", "action": "что сделать",
  "details": "технические детали (опционально)", "code": "stable_code"}}`.
- Авторизация: заголовок `Authorization: Bearer <токен>`.
  Токен — из файла с правами 0600 (WEB-TZ §17). Без токена — `401`.
- Пагинация списков: `?limit=&offset=`, ответ `{"items": [...], "total": N}`.

## Проекты

```
GET    /api/v1/projects                 список проектов
POST   /api/v1/projects                 создать {name, width, height, fps}
GET    /api/v1/projects/{id}            метаданные проекта
DELETE /api/v1/projects/{id}            удалить (с подтверждением судьбы ассетов §5)
GET    /api/v1/projects/{id}/document   документ целиком
PUT    /api/v1/projects/{id}/document   правка-команда (одна undo-единица)
POST   /api/v1/projects/{id}/commands   команда {name, args} → undo-единица
POST   /api/v1/projects/{id}/undo       откатить одну единицу
POST   /api/v1/projects/{id}/redo       вернуть одну единицу
GET    /api/v1/projects/{id}/preview/frame    JPEG-кадр ?t={ticks}&w={px}&seqId=
POST   /api/v1/projects/{id}/preview/render  сегмент {seqId?,fromTicks?,toTicks?,width?} → задача
GET    /api/v1/projects/{id}/preview/file    готовый сегмент ?key=
POST   /api/v1/projects/{id}/subtitles/import  {filename, content, seqId?, trackId?, mode?}
GET    /api/v1/projects/{id}/subtitles/export  ?seqId=&format=srt|vtt|ass|csv (скачивание)
GET    /api/v1/projects/{id}/subtitles/glyphs  ?seqId= → {font, missing[]}
GET    /api/v1/fonts                        шрифты системы {name, path, usable, hy?, ru?, en?, bold?}
                                            path — ссылка на начертание: файл или «файл.ttc#N» (N-е начертание
                                            коллекции); hy/ru/en — какие языки шрифт покрывает сам (остальные знаки
                                            рисует запасной шрифт); bold — у семейства есть настоящее жирное
GET    /api/v1/dict                         глобальный словарь произношений
POST   /api/v1/dict                         {lang?, match, replace}
DELETE /api/v1/dict?lang=&match=            удалить замену

Задачи W3 (POST /api/v1/jobs {kind, params}):
speech.voiceover {mode: text|cues, text?, projectId?, seqId?, cueIds?, trackId?,
  voice?, model?, recordId?, lang?, rate?, format?, insert?} → {assetId|items, trail}
image.generate {prompt, negative?, width?, height?, seed?, model?, recordId?, insert?}
audio.transcribe {assetId, model?, recordId?, language?, projectId?, seqId?, trackId?, maxCPS?,
  clips?: [{startTicks, durTicks, sourceInTicks, speed}], offsetTicks?}
  → {text, cues, imported?, trail}
  language: hy|ru|en, пусто — авто (надёжно только для английского). Запись,
  не умеющая язык, отказывает («unsupported») — цепочка идёт к следующей.
  clips — клипы ассета на таймлайне: реплики встают в их окна с учётом обрезки
  и скорости, прежние реплики в окнах заменяются (subtitle.import mode=replace).
  Без clips — весь файл от offsetTicks, вставка раздвигает (mode=insert).
recordId — одна запись без фолбэка; пусто — вся цепочка модальности.

Команды документа (W1): project.rename, sequence.add/rename, track.add,
clip.add/remove/setName/setProps/split/splitAll/trim/roll/slip/slide/move.
W2: clip.setText/setFades/setTransition/setTransform/setEffects {effects: [{effect, params?}]},
track.setVolume/setRole/setMuted/setLocked/ducking,
seq.setAudio/setSubStyle, subtitle.import/splitCPS.
Субтитры: seq.setSubStyle {sequenceId, replace?, fontPath, sizePx, color, outline, outlineColor, marginV,
  maxCPS, uppercase, bold, posX|null, posY|null, wordsPerScreen,
  box: {color, opacity, radius, padX, padY}|null,
  active: {mode: color|box|"", color, boxColor, boxOpacity, boxRadius, effect: zoom|pop|lift|"", scale}|null,
  preset} — ключ есть → значение ставится (null — сброс), replace: true — стиль целиком.
  Размеры в px — при высоте кадра 1080; posX/posY — центр блока в долях кадра.
  outline: число — ширина (0 — без контура), null или нет ключа — умолчание 2.
  active.mode: color — слово красится (цвет не задан → FFE600), box — плашка под словом
  (color — цвет текста на ней), "" — только эффект.
subtitle.setWord {sequenceId, clipId, index, scale?, dx?, dy?, color?, reset?} — личная правка слова
  (dx/dy — доли кадра). Слова реплики — clip.words [{text, start, dur, scale?, dx?, dy?, color?}],
  время от начала реплики; нет words или clip.wordsAuto — время делится по длине слов
  (wordsAuto ставится, когда слова сохранены только ради личных правок).
  subtitle.import: сегмент может нести words [{text, start, dur}].
Тики в аргументах — базовый масштаб 60000. Неприменимая команда — 422 словами.
```

## Задачи

```
POST       /api/v1/jobs                 поставить задачу {kind, params, priority?}
GET        /api/v1/jobs                 очередь + история ?status=&kind=&limit=&offset=
GET        /api/v1/jobs/{id}            статус + результат
GET        /api/v1/jobs/{id}/log        лог задачи
DELETE     /api/v1/jobs/{id}            отмена (cooperative)
POST       /api/v1/jobs/{id}/retry      вернуть в очередь
WS         /api/v1/jobs/stream          прогресс всех задач (?token= для браузера)
```

Виды задач (§12): `pipeline.auto`, `pipeline.<шаг>`, `export`,
`speech.voiceover`, `subtitle.generate`, `subtitle.translate`,
`image.generate`, `avatar.generate`, `link.insert`,
`media.import`, `media.proxy`.

Событие WS: `{"jobId": "...", "state": "queued|running|done|failed|cancelled",
"progress": 0..1, "message": "...", "cost": 0}`.

## Провайдеры

```
GET    /api/v1/providers                записи БЕЗ ключей (+hasKey, отдых, отказы)
POST   /api/v1/providers                создать запись (ключ — отдельно)
PUT    /api/v1/providers/{id}           обновить запись
DELETE /api/v1/providers/{id}           удалить запись (+ ключ из keyring)
PUT    /api/v1/providers/{id}/key       сохранить ключ в keyring (тело не логируется; пустой — 400)
DELETE /api/v1/providers/{id}/key       стереть ключ (явное действие)
POST   /api/v1/providers/{id}/check     проверка (дешёвый списочный вызов)
GET    /api/v1/providers/{id}/voices    голоса записи {items, offline?}; диалект без списка → {items:[], unsupported:true}
POST   /api/v1/providers/{id}/voices    клонировать голос (multipart: name, description?, file ≤10МБ, ≥5с)
POST   /api/v1/providers/{id}/voices/transcribe  распознать образец (multipart: file) → {text}
```

## Библиотека

```
GET    /api/v1/library                  поиск ?q=&tag=&kind=&limit=&offset=
POST   /api/v1/library                  импорт {path} или {url} → задача media.import
GET    /api/v1/library/{id}             карточка ассета
GET    /api/v1/library/{id}/file        файл ?kind=original|proxy|thumb|wave
GET    /api/v1/library/tags             все теги
PATCH  /api/v1/library/{id}             теги, имя
DELETE /api/v1/library/{id}             удалить (оригинал не трогаем)
POST   /api/v1/library/{id}/relink      перепривязка {path, force?}
```

## Конвейер и экспорт

```
POST   /api/v1/pipeline/runs            запуск {mode: auto|step, topic?, params?}
POST   /api/v1/pipeline/batch           пакет {topics[]|csv, params}
GET    /api/v1/pipeline/runs            список прогонов
GET    /api/v1/pipeline/runs/{id}       прогон + шаги (полный порядок)
DELETE /api/v1/pipeline/runs/{id}       отмена (сохраняет сделанное)
PATCH  /api/v1/pipeline/runs/{id}/params  скипы/модели шагов
POST   /api/v1/pipeline/runs/{id}/continue  продолжить после падения
POST   /api/v1/pipeline/runs/{id}/steps/{step}/run      выполнить шаг {force?}
POST   /api/v1/pipeline/runs/{id}/steps/{step}/approve  принять шаг
PUT    /api/v1/pipeline/runs/{id}/steps/{step}/output   править вывод (следующие сбрасываются)
POST   /api/v1/pipeline/runs/{id}/steps/{step}/pick-variant  {sceneId, variant}
POST   /api/v1/pipeline/runs/{id}/steps/{step}/invalidate    сбросить кэш шага
GET    /api/v1/recipes?project=&asset=   рецепты
GET    /api/v1/projects/{id}/report      «чем и за сколько»
GET    /api/v1/fx                       каталог {effects: [{id, params: [{name, default, min, max}]}], transitions}
GET    /api/v1/exports/presets          пресеты (Shorts/TikTok/Reels, YouTube, 4K, мастер×2, звук)
POST   /api/v1/exports/preflight        предполётка {projectId, seqId?, preset, from?, to?, outPath?}
POST   /api/v1/exports                  экспорт {…} → задача
GET    /api/v1/exports/file?path=       скачать готовый файл
GET    /api/v1/sources/plugins          источники (searxng/openverse/wikimedia)
POST   /api/v1/sources/search           поиск {plugin, query, license?, limit?} → задача
POST   /api/v1/sources/fetch            скачать {url, title?, author?, license?} → задача
POST   /api/v1/sources/ytdlp            yt-dlp {url, mode?, quality?, fromSec?, toSec?} → задача
POST   /api/v1/tools/ytdlp/update       обновить yt-dlp (отдельно от приложения)
GET    /api/v1/settings                 настройки (searxng_url, ytdlp_path)
PUT    /api/v1/settings                 {items}
GET    /api/v1/recipes?asset=           рецепты ассета
```

## Служебные и сервисы

```
GET    /api/v1/health                   {ok: true, ffmpeg: "8.x", ytdlp: "...", version: "..."}
GET    /api/v1/settings                 настройки (searxng_url, ytdlp_path, services.autostart)
PUT    /api/v1/settings                 обновить настройки
GET    /api/v1/services                 статусы локальных сервисов (searxng и др.)
POST   /api/v1/services/{id}/start      запуск сервиса (1 клик, автоподбор свободного порта)
POST   /api/v1/services/{id}/stop       остановка сервиса
GET    /api/v1/diagnostics/preview      содержимое архива диагностики
POST   /api/v1/diagnostics/export       скачать zip архива
```

## Статусы

- `200` ок, `201` создано, `400` неверные параметры (словами),
  `401` нет/плохой токен, `404` нет объекта, `409` конфликт
  (например, выход за разрешённые корни путей), `422` команда
  неприменима («сосед мешает»), `503` провайдер отдыхает/нет сети.
