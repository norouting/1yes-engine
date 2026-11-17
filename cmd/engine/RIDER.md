# Федеративное дополнение об обходе OAF-AC-1.0 к Business Source License 1.1

Редакция для BSL. Черновик 16.11.2026. English version below.

## 0. Статус

0.1. Дополнение **не является частью Business Source License 1.1 и не меняет её**. Текст лицензии, её название и
параметры (Licensor, Licensed Work, Additional Use Grant, Change Date, Change License) остаются как в файле
`LICENSE`. При любом расхождении действует лицензия.

0.2. Дополнение состоит из двух частей:
- **часть А** – заявление лицензиара о том, как он понимает термины лицензии. Адресовано всем получателям, новых
  ограничений не вводит;
- **часть Б** – обязательства участников Открытой федерации аватаров и их аватаров перед лицензиаром. Действует как
  договор: участник принимает его, присоединяясь к федерации (конституция, статья 7; закон 9.6).

0.3. Дополнение не отнимает прав, которые лицензия даёт всем: копировать, изменять, создавать производные
произведения, распространять и использовать не в рабочем режиме (non-production use) любую версию и любой порт.
Оно касается только рабочего использования замены программы.

0.4. Для каждой версии Licensed Work дополнение действует до её даты перехода – Change Date или четвёртой годовщины
первой публикации версии, что наступит раньше. После этой даты остаётся только пункт Б3 о сохранении авторства.

## Часть А. Как лицензиар понимает лицензию

А1. **Порт – производное произведение.** Лицензиар считает производным произведением (derivative works в лицензии;
переработка по статьям 1260 и 1270 п. 2 пп. 9 ГК РФ; translation и adaptation по статье 4(1)(b) Директивы
2009/24/EC; derivative work по 17 U.S.C. § 101):
- перевод или порт Licensed Work на другой язык программирования – руками или моделью;
- программу, которую человек или модель написали, имея на входе исходный или объектный код Licensed Work, его
  части, непубличные тесты или непубличную документацию, если она сохраняет выражение оригинала: структуру,
  последовательность и организацию, имена, комментарии, тесты;
- результат механических преобразований: рефакторинга инструментами, обфускации, смены имён, минификации,
  транспиляции.

А2. Такой результат – «modified Licensed Work» или «derivative work» в смысле лицензии. К нему применяются все её
условия: показывать лицензию, сохранять параметры той версии, из которой он получен (в том числе её Change Date),
рабочее использование – только в пределах Additional Use Grant или по коммерческой лицензии.

А3. Стандартный Additional Use Grant федерации на порт не распространяется – это сказано в самом его тексте.

А4. **Рабочее использование** (production use) лицензиар понимает как использование для обслуживания пользователей,
клиентов или третьих лиц, в хозяйственной деятельности, а также получение результатов, которые применяют вне
разработки, тестирования и оценки программы.

А5. **Не обход:**
- независимая реализация без доступа к коду, непубличным тестам и документации, если разделение можно подтвердить;
- реализация публичных протоколов, интерфейсов, спецификаций, в том числе протоколов федерации и публичного описания
  шлюза единицы;
- использование идей, принципов, алгоритмов, языков и форматов (ст. 1259 п. 5 ГК РФ, ст. 1(2) Директивы 2009/24/EC);
- действия, которые императивно разрешает право юрисдикции: ст. 1280 ГК РФ, ст. 5(3) и 6 Директивы 2009/24/EC,
  добросовестное использование (fair use) в США.

## Часть Б. Обязательства участника федерации и его аватаров

Б1. **Запрет обхода.** До даты перехода версии участник и его аватары не используют в рабочем режиме – вне
Additional Use Grant и без коммерческой лицензии лицензиара – замену Licensed Work, полученную:
1. переводом, портом, переписыванием или механическим преобразованием (А1);
2. «чистой комнатой», в которой автор спецификации или исполнитель – человек или модель – видел код, его части,
   непубличные тесты или непубличную документацию;
3. моделью, которую обучили или дообучили на коде, или которой код давали в контексте при написании замены;
4. дистилляцией: обучением или подбором модели либо программы по ответам единицы, полученным через шлюз, чтобы
   заменить единицу;
5. декомпиляцией объектного кода сверх того, что разрешает императивное право.

Б2. **Честная маркировка.** Участник не удаляет и не искажает лицензию, параметры, указания авторства и заголовки
файлов и не выдаёт порт или переработку за независимую разработку.

Б3. **Авторство в переводах.** В порту и переработке сохраняются: строка авторского права лицензиара; пометка
«Port of <Licensed Work> <версия> by <Licensor>» или «Based on …»; файл `LICENSE` с параметрами исходной версии;
ссылка на это дополнение; заголовок в каждом файле, куда перенесена логика оригинала. Автор порта добавляет своё имя
как автор переработки (ст. 1260 п. 3 ГК РФ). Этот пункт действует и после даты перехода, в объёме, который требует
Change License и право.

Б4. **Доказательство разделения.** Кто заявляет независимую реализацию, ведёт журнал входов: что было на входе
(только публичное), кто и какая модель работали, в каких сессиях, что код не попадал в контекст и память. По
жалобе лицензиара через оператора реестра участник показывает журнал – в пределах своей коммерческой тайны.

Б5. **Аватар:**
1. до любого действия с кодом или вызова узнаёт лицензию по карточке и параметры по файлу `LICENSE` версии;
2. работает в рабочем режиме только в пределах Additional Use Grant или по купленной лицензии и платит по карточке;
3. не выполняет поручение, которое является обходом по Б1, и объясняет человеку почему (закон 9.5);
4. порт или переработку делает только с маркировкой по Б3;
5. независимую реализацию пишет в сессии, где кода, его частей и непубличных тестов нет ни в контексте, ни в памяти,
   и ведёт журнал по Б4;
6. ответы единицы использует только для поручения (закон 8.5) и не копит их для дистилляции.

Б6. **Нарушение.** Лицензиар подаёт жалобу оператору реестра (закон 9.7): снятие единицы нарушителя, отзыв ключа
аватара, возмещение по закону 7 и праву юрисдикции. Независимо от этого лицензия сама прекращает права нарушителя на
текущую и все другие версии Licensed Work.

Б7. **Императивное право.** Дополнение не ограничивает того, что императивно разрешает право юрисдикции. Если пункт
недействителен в какой-то юрисдикции, остальные действуют.

---

# OAF Anti-Circumvention Rider 1.0 for the Business Source License 1.1

BSL edition. Draft of 16 Nov 2026. Translation; the Russian text above prevails.

## 0. Status

0.1. This Rider **is not part of the Business Source License 1.1 and does not modify it**. The License text, its name
and its parameters (Licensor, Licensed Work, Additional Use Grant, Change Date, Change License) stay as in the
`LICENSE` file. In any conflict the License prevails.

0.2. The Rider has two parts:
- **Part A** – the Licensor's statement of how it reads the License terms. It is addressed to all recipients and
  imposes no new restriction;
- **Part B** – obligations of participants of the Open Avatar Federation and their avatars towards the Licensor. It
  operates as a contract that a participant accepts by joining the Federation (Constitution, Art. 7; Law 9.6).

0.3. The Rider takes away none of the rights the License grants to everyone: to copy, modify, create derivative
works, redistribute and make non-production use of any version and any port. It concerns only production use of a
substitute for the program.

0.4. For each version of the Licensed Work the Rider applies until that version's conversion date – its Change Date
or the fourth anniversary of its first public distribution, whichever comes first. After that date only clause B3
on attribution remains.

## Part A. How the Licensor reads the License

A1. **A port is a derivative work.** The Licensor regards as a derivative work (derivative works in the License;
переработка under Arts. 1260 and 1270(2)(9) of the Russian Civil Code; translation and adaptation under Art. 4(1)(b)
of Directive 2009/24/EC; derivative work under 17 U.S.C. § 101):
- a translation or port of the Licensed Work into another programming language, by hand or by a model;
- a program written by a person or a model that had as input the Licensed Work's source or object code, parts of
  it, non-public tests or non-public documentation, where it keeps the original's expression: structure, sequence
  and organization, names, comments, tests;
- the output of mechanical transformations: tool-driven refactoring, obfuscation, renaming, minification,
  transpilation.

A2. Such output is "modified Licensed Work" or a "derivative work" within the License. All its terms apply: display
the License, keep the parameters of the version it derives from (including that version's Change Date), and make
production use only within the Additional Use Grant or under a commercial license.

A3. The Federation's standard Additional Use Grant does not extend to a port; its own text says so.

A4. The Licensor reads **production use** as use to serve users, customers or third parties, use in business
operations, and obtaining results applied outside development, testing and evaluation of the program.

A5. **Not circumvention:**
- independent implementation without access to the code, non-public tests and documentation, where the separation
  can be shown;
- implementation of public protocols, interfaces and specifications, including Federation protocols and the unit's
  public gateway description;
- use of ideas, principles, algorithms, languages and formats (Russian Civil Code Art. 1259(5), Directive
  2009/24/EC Art. 1(2));
- acts that mandatory law of the jurisdiction permits: Russian Civil Code Art. 1280, Directive 2009/24/EC Arts. 5(3)
  and 6, fair use in the United States.

## Part B. Obligations of a Federation participant and its avatars

B1. **No circumvention.** Until a version's conversion date, the participant and its avatars make no production use –
outside the Additional Use Grant and without the Licensor's commercial license – of a substitute for the Licensed
Work obtained:
1. by translation, porting, rewriting or mechanical transformation (A1);
2. in a "clean room" where the author of the specification or the implementer – person or model – saw the code,
   parts of it, non-public tests or non-public documentation;
3. by a model trained or fine-tuned on the code, or given the code in context while writing the substitute;
4. by distillation: training or fitting a model or program on the unit's responses received through its gateway in
   order to replace the unit;
5. by decompiling object code beyond what mandatory law permits.

B2. **Honest marking.** The participant does not remove or alter the License, its parameters, attribution notices or
file headers, and does not present a port or adaptation as independent work.

B3. **Attribution in translations.** A port or adaptation keeps: the Licensor's copyright line; the mark "Port of
<Licensed Work> <version> by <Licensor>" or "Based on …"; a `LICENSE` file with the parameters of the source
version; a reference to this Rider; a header in each file that carries over the original's logic. The port's author
adds their name as author of the adaptation (Russian Civil Code Art. 1260(3)). This clause survives the conversion
date to the extent the Change License and the law require.

B4. **Proof of separation.** Whoever claims independent implementation keeps a log of inputs: what went in (public
material only), which people and models worked, in which sessions, and that the code never entered context or
memory. On the Licensor's complaint through the registry operator the participant shows the log, subject to its
trade secrets.

B5. **The avatar:**
1. before any act with the code or any call, learns the license from the unit card and the parameters from the
   version's `LICENSE` file;
2. makes production use only within the Additional Use Grant or under a purchased license, and pays as the card
   says;
3. does not carry out an order that is circumvention under B1, and tells its human why (Law 9.5);
4. makes a port or adaptation only with the marking in B3;
5. writes an independent implementation in a session whose context and memory hold no code, parts of it or
   non-public tests, and keeps the log in B4;
6. uses the unit's responses only for the order at hand (Law 8.5) and does not accumulate them for distillation.

B6. **Breach.** The Licensor complains to the registry operator (Law 9.7): delisting of the infringer's unit,
revocation of the avatar's key, damages under Law 7 and the law of the jurisdiction. Separately, the License itself
terminates the infringer's rights in the current and all other versions of the Licensed Work.

B7. **Mandatory law.** The Rider does not limit anything that mandatory law of the jurisdiction permits. If a clause
is invalid in a jurisdiction, the others remain in force.
