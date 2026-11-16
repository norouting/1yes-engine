# internal/service – сервис исполнителя

Порт `engine/service` (server.py, `__main__.py`, openrouter.py, flow_logic.py, flow_explain.py, flow_attr.py,
flow_lineage.py, cells_explain.py, warm.py) – все ручки Python. Запуск – `cmd/engine-service` (`--host`, `--port`,
`--only flow|flow-run`, `--root`); тесты – `go test -race ./internal/service/` (сети нет: конфигурация во временном
каталоге, подставной реестр и подставной OpenRouter).

## Ручки

| Ручка | Что | Как у Python |
|---|---|---|
| `GET /health` | `{"ok": true}` | то же |
| `GET /version` | commit, branch, dirty, code, started_at, pid, graph | code – sha1 бинарника `[:12]` (у Python – подпись исходников engine, `canvas._impl_sig`) |
| `GET /api/flow/find`, `object`, `expand` | схемы 1Yes.Flow (`internal/viz`) | то же |
| `GET /api/flow/describe` | описание объекта или формы из графа | то же |
| `GET /api/flow/configs` | реестр конфигураций приложения | `forms.wizard.configurations` (ответ шлюза держится 600 с) |
| `GET /api/flow/logic`, `need` | слой логики схемы: сценарий «Записать» / «Провести» (`flow_logic.go` → `forms.LogicRun`) | то же, кеш на коммит |
| `GET /api/flow/explain` | краткий режим проведения: модель поверх слоя логики (`flow_explain.go`) | то же |
| `POST /api/flow/compose`, `compose/fill` | лента «Сформировать» отчёта на базе примера (`flow_compose.go` → `forms.LogicRun`, `viz.ComposeBuild`) и «Заполнить примером» – записи от модели (`flow_fill.go`, `viz.FillCheck`) | то же, кеш на коммит; открытый экземпляр – не больше 30 вызовов модели в час |
| `GET /api/flow/attr`, `GET /api/config/attr` | лента реквизита (`flow_attr.go`, `flow_lineage.go`, `viz.FindAttr`, `viz.Ribbon`) | то же |
| `POST /api/flow/logic`, `need`, `explain`, `attr` | те же поля, что у GET, телом (`ext_flow.go`); `base_data` – в запросе данные базы клиента: кеш `_viz/*` на диске не читается и не пишется, модель – как обычно; `want: "request"` – запрос данных базы по документу (`viz.FlowRequest`, `data_request`) | у Python нет (`base.Ext`, `conform/EXT.md`); открытый экземпляр – 404 |
| `GET /api/config/canvas`, `find`, `forms` | мастер «Форма из конфигурации» (`internal/forms`) | то же |
| `POST /api/config/build`, `cell`, `cell/brief`, `cell/scope`, `sheet/reach`, `suggest` | сборка формы, ячейки листа, модель «кратко» и данных примера | то же; удачная сборка – строкой в `$ENGINE_HOME/builds.jsonl` (`warm.go`) |
| `POST /api/config/records/{open,act,parts,can,close}` | записи наборов в мастере | то же |
| `GET /api/config/reports`, `report` | отчёты 1Yes BI (`internal/bi`) | то же |
| `GET /api/config/picture` | общая картинка конфигурации (PNG) | то же |
| `GET /api/canvases`, `/api/canvases/<имя>`, `/inputs`, `/preview.png` | холсты лаборатории форм | список – по имени файла (у Python – порядок каталога, `glob`) |
| `PUT /api/canvases/<имя>`, `POST /api/canvases`, `/rebuild`, `/inputs/save`, `POST /api/validate` | правка, создание, пересборка холстов | то же |
| `OPTIONS *` | 204, заголовки CORS | то же |

Переход конфигурации процесса на новый коммит графа (`follow`, отметка прогрева `warm.active` / `warm.ready`) – как у
Python, перед ручками `/api/config/*`. Конфигурация по умолчанию (`default_repo`) и открытый экземпляр – тоже:
`--only flow` и `--only flow-run` – только `/health` и `GET /api/flow/*` (остальное – 404), только общие конфигурации
реестра (`public_repo`; реестр не ответил – закрыто всё). На `--only flow` логика, «что задать», краткий режим и лента
реквизита – 400 с текстами Python; на `--only flow-run` они считаются, краткий режим – только готовый ответ из кеша.

Коды ошибок – как у Python: `SourceError` и `ValueError` – 400 `{"error": текст}`, остальное – 500
`{"error": "Тип: текст"}`, нет ручки – 404 `{"error": "not found"}`. Тексты ошибок разбора JSON в параметрах и теле
(`json.loads` Python) могут отличаться.

## Проверка

- Стенд `service` – ответы ручек GET байт в байт на 13 корпусах (схемы, отчёты, картинки, реестр, ошибки; из мастера –
  `canvas`, `find`, `forms`).
- Стенд `flow-attr` – `GET /api/flow/attr`: случай «create» и остальные случаи ленты (обработка, копирование, ввод на
  основании ...) со сценариями `forms.LogicRun`; поиск по коду templatize – по файлам полного снимка корпуса.
- Функции под ручками POST мастера и холстов – стенды forms-wizard (`build`), forms-cells (`cell`, вход и проверка
  `cell/brief`, `cell/scope`, `sheet/reach`), forms-records (`records/open`, `parts`, `can`, `act`, `close` и пакет
  шагов подбора данных – сеанс формы владельца набора на отчёте «БюджетныйОтчет»), forms-canvas и forms-cli (холсты);
  сами ручки – `server_test.go` (маршруты, коды, холсты, конкурентность).
- Вызов модели (`/api/flow/explain`, `cell/brief`, `suggest`, «как читают» ленты) – только тесты на подставном
  OpenRouter с записанным ответом; на стендах ключа нет.

## Отличия от Python

- **Исполнение – по одному.** Кеши `internal/forms` и `internal/viz` общие на процесс и не рассчитаны на параллельный
  доступ, поэтому ручки схем, мастера, холстов и ленты держат замок сборки (`Server.work`) на весь запрос. У Python поиск
  по коду ленты реквизита (`/api/flow/attr`, `/api/config/attr`) и вызов модели краткого режима идут вне сборки, а
  переворот настройки (`_scope_off_lock`) – в дочернем процессе; у Go – под замком.
- **Подписи кешей** на диске (`_viz/attr_how_*`, `_viz/proc_*`, статика ленты) – от sha1 бинарника, а не от исходников
  Python: кеши Python и Go не смешиваются.
- Отладочный перезапуск по правке кода (`--reload`) не перенесён: бинарник Go собирают заново.
- Прогрев кеша (`service/warm.py`) – `engine-service warm` (таймер `engine-go-warm-prod`, env/README.md): исходники и
  производные индексы коммита – как у Python; сборок мастера из журнала (шаг 4, кеши `_memo` и `_editors` на диске)
  нет – производные кеши сборок Go держит в памяти процесса.

## OpenRouter

`openrouter.go` – порт `service/openrouter.py`: строгий JSON по схеме, `OPENROUTER_API_KEY`, `ENGINE_OPENROUTER_URL`,
SOCKS5 через `ENGINE_OPENROUTER_PROXY`; ошибки – `*LlmError` с текстами Python. Модель зовут краткий режим
(`/api/flow/explain`), «как читают» ленты реквизита, `cell/brief` и `suggest`; ответ кешируется на вход и промпт.
Тесты – только на подставном сервере (`httptest`) с записанным ответом.
