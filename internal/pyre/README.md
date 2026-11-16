# pyre – re Python 3.13 на Go

Регулярки с синтаксисом и смыслом `re` Python 3.13 (str-шаблоны): те же совпадения, группы, `lastindex`, пустые
совпадения, тексты ошибок `re.error`. Позиции в API – байтовые смещения строки Go; `pos`/`endpos` – тоже байтовые
(отсекаются к `[0, len]`, смещение внутри символа – к следующему символу).

## Как устроено

1. `parse.go` – порт `Lib/re/_parser.py`: дерево (op, av), те же упрощения и ошибки с позициями в символах.
2. `compile.go` – порт `Lib/re/_compiler.py`: код sre слово в слово как у Python (тест сверяет хеш с `_compiler._code`).
3. `sre.go` – порт `Modules/_sre/sre_lib.h` и `sre.c`: исполнитель кода с возвратами на явном стеке (без рекурсии),
   тот же порядок попыток, MARK_PUSH/LASTMARK, `must_advance`. Идёт по байтам UTF-8 посимвольно: ASCII и двухбайтовые
   символы (кириллица) – без вызова декодера; состояние – из пула.
   Поиск отбирает кандидатов дешевле Python, не меняя результата: литерал после ведущих проверок нулевой ширины – через
   `strings.Index`, ведущий `(?m)^` – только начала строк.
4. `first.go` – подсказки движку, выведенные из кода sre (у Python из них есть только набор INFO): набор первого
   символа совпадения (поиск пропускает позиции, где попытка сразу откажет), набор первого символа каждой ветви
   BRANCH и хвоста REPEAT_ONE/MIN_REPEAT_ONE (ветвь и возврат повтора не пробуются, если следующий символ не подходит),
   точные наборы IN* битами (`runeSet`) и признак «элемент и хвост повтора не пересекаются» (хвост возможен только сразу
   за жадным повтором – возврат по одному символу не нужен). Пропускаются только попытки, которые sre отклонил бы,
   ничего не изменив в состоянии, так что результат тот же. Шаблон, который может совпасть пустым, набора не получает.
5. `fast.go` – быстрый путь RE2 (regexp stdlib) для поиска. Дерево переводится в синтаксис regexp, каждый класс – явным
   набором диапазонов по таблицам sre (регистр – как `sre_lower/upper`, не simple-отображение Go). Только точный
   перевод (тот же язык): с просмотром, обратными ссылками, атомарными группами, Unicode `\b` шаблон идёт через sre.
   RE2 даёт позицию начала, совпадение и группы считает sre от этой позиции, так что результат – как у Python.
   Где конец совпадения однозначен (нет групп и пустых тел повторов), конец берётся из RE2. RE2 не берётся там, где
   по замерам sre быстрее: литеральный префикс, ведущий якорь, редкий первый символ (`preferSRE`), лексеры – шаблоны,
   совпадающие почти с каждой позиции (`lexer`).
6. `template.go` – `parse_template` и `expand_template` (`sub`, `expand`), `unames.go` + `unames.bin` – порт
   `unicodedata.lookup` для `\N{...}`, `tables.go` – классы и регистр от самого Python 3.13 (Unicode 15.1).

Не поддерживается: bytes-шаблоны; `re.LOCALE`/`(?L)` – ошибка, как у Python для str; флага DEBUG в API нет.

## Проверка

- `testdata/pyre/engine.json` – эталон Python по всем шаблонам engine (вызовы `re.*` из AST, собранные из частей –
  вычислением в модуле, регулярки BSL из корпуса erp26, LIKE запросов) и шаблонам-краям семантики (`EDGE_PATTERNS`).
  На каждый шаблон – строки корпуса с совпадением и без, синтетика на края. Ответы компактны: `it` – спаны всех
  совпадений finditer, `sub`/`subf` – замены по совпадениям; полные sub, subn, split и findall тест восстанавливает
  из них (генератор проверяет это восстановление на самом Python).
- `TestEngineAsPython` и `TestEngineAsPythonSRE` (без RE2) – все случаи против Python; `TestFastAsSRE` – RE2-путь
  против sre ещё и на случайных строках из алфавита шаблона.
- `testdata/pyre/random.json.gz` – эталон Python на случайных строках (символы шаблона и края, склейки слов шаблона)
  по всем шаблонам engine: `TestRandomAsPython` – как есть, только sre и без подсказок `first.go`.
  `TestHintsAsPlain` – подсказки и RE2 против движка без них на своих случайных строках; `TestRuneSet`,
  `TestInfoSetAsCharset` – наборы `runeSet` против диапазонов и `SRE(charset)`.
- Бенчмарк слоёв: `go test ./internal/pyre -run X -bench 'Layer$'` – пары «шаблон × текст» из слоёв dcs-query, bsl,
  base на erp26-vendor с весами по профилю Python (`testdata/pyre/bench.json.gz`, тексты вендорские), нс на вызов;
  `-bench LayerSRE` – только sre. Python на тех же парах и таблица «Python / Go до / Go после» –
  `conform/py/gen_pyre_bench.py time` и `table`.
- Бенчмарки: `go test ./internal/pyre -run X -bench FindIter` (RE2-путь, только sre, regexp2 – прежний перевод).

## Как добавить случаи и обновить эталоны

- Новый шаблон-край – в `EDGE_PATTERNS` (`conform/py/gen_pyre_engine.py`); шаблоны engine подхватываются сами.
- Эталон (~50 с): `python3.13 conform/py/gen_pyre_engine.py <корень engine на ENGINE_COMMIT> <корпус erp26-vendor>
  testdata/pyre/engine.json`.
- Случайные строки (~1 с): `python3.13 conform/py/gen_pyre_random.py testdata/pyre/engine.json
  testdata/pyre/random.json.gz` (после обновления engine.json).
- Набор бенчмарка: `python3.13 conform/py/gen_pyre_bench.py record <корень engine> <корпус erp26-vendor>
  testdata/pyre/bench.json.gz dcs-query=<items.txt> bsl=<items.txt> base=<items.txt>` (входы – `items.txt` прогона
  стенда, `PYTHONHASHSEED=0`).
- Таблицы при смене Python (~25 с, качает `NameAliases.txt` с unicode.org): `python3.13 conform/py/gen_pyre_tables.py
  internal/pyre`.
