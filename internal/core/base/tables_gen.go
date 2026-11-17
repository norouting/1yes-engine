// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
// Код сгенерирован conform/py/gen_base_tables.py из engine/core/base.py – не править руками.

package base

// AlwaysFilled – ALWAYS_FILLED.
var AlwaysFilled = dictS("Справочник.ИдентификаторыОбъектовМетаданных", "ПолноеИмя")

// F – F.
const F = "{http://v8.1c.ru/8.3/xcf/logform}"

// GapKinds – GAP_KINDS.
var GapKinds = []string{"код не разобран", "запрос не разобран", "неизвестная функция", "запрос по строкам не исполнен", "база примера не полная", "вызов вне бюджета"}

// InitialFill – INITIAL_FILL.
var InitialFill = dictS("proc", "ПриНачальномЗаполненииЭлементов", "key", "ИмяПредопределенныхДанных", "settings", "ПриНастройкеНачальногоЗаполненияЭлементов", "item", "ПриНачальномЗаполненииЭлемента", "key_setting", "ИмяКлючевогоРеквизита", "item_setting", "ПриНачальномЗаполненииЭлемента", "extra_setting", "ДополнительныеПараметры", "overridable", "ОбновлениеИнформационнойБазыПереопределяемый")

// MoveMech – MOVE_MECH.
var MoveMech = []string{"platform", "maybe", "fields", "exec"}

// Absent – _ABSENT.
const Absent = "\x00absent"

// Aparam – _APARAM.
var Aparam = dictS("visible", "видимость", "enabled", "доступность", "readonly", "толькопросмотр", "text", "текст", "textcolor", "цветтекста", "backcolor", "цветфона", "font", "шрифт", "markincomplete", "отметканезаполненного", "format", "формат", "show", "отображать", "bordercolor", "цветрамки", "horizontalalign", "горизонтальноеположение")

// BaseKinds – _BASE_KINDS.
var BaseKinds = []string{"Catalog", "ChartOfCharacteristicTypes", "ChartOfAccounts", "ChartOfCalculationTypes"}

// Bdates – _BDATES.
var Bdates = dictS("Custom", "ПроизвольнаяДата", "BeginningOfThisDay", "НачалоЭтогоДня", "BeginningOfThisWeek", "НачалоЭтойНедели", "BeginningOfThisTenDays", "НачалоЭтойДекады", "BeginningOfThisMonth", "НачалоЭтогоМесяца", "BeginningOfThisQuarter", "НачалоЭтогоКвартала", "BeginningOfThisHalfYear", "НачалоЭтогоПолугодия", "BeginningOfThisYear", "НачалоЭтогоГода", "BeginningOfNextDay", "НачалоСледующегоДня", "BeginningOfNextWeek", "НачалоСледующейНедели", "BeginningOfNextTenDays", "НачалоСледующейДекады", "BeginningOfNextMonth", "НачалоСледующегоМесяца", "BeginningOfNextQuarter", "НачалоСледующегоКвартала", "BeginningOfNextHalfYear", "НачалоСледующегоПолугодия", "BeginningOfNextYear", "НачалоСледующегоГода", "BeginningOfLastDay", "НачалоПрошлогоДня", "BeginningOfLastWeek", "НачалоПрошлойНедели", "BeginningOfLastTenDays", "НачалоПрошлойДекады", "BeginningOfLastMonth", "НачалоПрошлогоМесяца", "BeginningOfLastQuarter", "НачалоПрошлогоКвартала", "BeginningOfLastHalfYear", "НачалоПрошлогоПолугодия", "BeginningOfLastYear", "НачалоПрошлогоГода")

// BoolParams – _BOOL_PARAMS.
var BoolParams = map[string]bool{"choicemode": true, "closeonchoice": true, "multiplechoice": true, "закрыватьпривыборе": true, "множественныйвыбор": true, "режимвыбора": true}

// ByRef – _BY_REF.
var ByRef = map[string]bool{"p:formattr": true, "p:list:vtcol": true, "p:list:vtrow": true, "p:vt": true, "p:vtcol": true, "p:vtrow": true, "p:xmlr": true, "p:xmlw": true}

// ByValue – _BY_VALUE.
var ByValue = map[string]bool{"p:composer": true, "p:dcsettings": true, "p:period": true, "p:usersettings": true}

// CanonDefaults – _CANON_DEFAULTS.
var CanonDefaults = map[string]bool{"режимотображения": true}

// CaFields – _CA_FIELDS.
var CaFields = map[string]bool{"CheckBoxField": true, "InputField": true, "LabelField": true, "RadioButtonField": true}

// CaParamNames – _CA_PARAM_NAMES.
var CaParamNames = dictS("толькопросмотр", "только просмотр", "отметканезаполненного", "отметка незаполненного", "цветтекста", "цвет текста", "цветфона", "цвет фона", "цветрамки", "цвет рамки", "горизонтальноеположение", "положение", "выделятьотрицательные", "выделять отрицательные", "стильрамки", "стиль рамки")

// CaShown – _CA_SHOWN.
var CaShown = []string{"видимость", "доступность", "толькопросмотр", "текст", "отметканезаполненного"}

// ClientApps – _CLIENT_APPS.
var ClientApps = []string{"1CV8C", "1CV8", "WebClient", "MobileClient"}

// Cmp – _CMP.
var Cmp = dictS("equal", "equal", "равно", "equal", "notequal", "notequal", "неравно", "notequal", "less", "less", "меньше", "less", "lessorequal", "lessorequal", "меньшеилиравно", "lessorequal", "greater", "greater", "больше", "greater", "greaterorequal", "greaterorequal", "большеилиравно", "greaterorequal", "inlist", "inlist", "всписке", "inlist", "notinlist", "notinlist", "невсписке", "notinlist", "inhierarchy", "inhierarchy", "виерархии", "inhierarchy", "inlistbyhierarchy", "inlistbyhierarchy", "вспискепоиерархии", "inlistbyhierarchy", "notinhierarchy", "notinhierarchy", "невиерархии", "notinhierarchy", "notinlistbyhierarchy", "notinlistbyhierarchy", "невспискепоиерархии", "notinlistbyhierarchy", "contains", "contains", "содержит", "contains", "notcontains", "notcontains", "несодержит", "notcontains", "beginswith", "beginswith", "начинаетсяс", "beginswith", "notbeginswith", "notbeginswith", "неначинаетсяс", "notbeginswith", "like", "like", "подобно", "like", "notlike", "notlike", "неподобно", "notlike", "filled", "filled", "заполнено", "filled", "notfilled", "notfilled", "незаполнено", "notfilled")

// CmpPres – _CMP_PRES.
var CmpPres = dictS("equal", "Равно", "notequal", "Не равно", "less", "Меньше", "lessorequal", "Меньше или равно", "greater", "Больше", "greaterorequal", "Больше или равно", "inlist", "В списке", "notinlist", "Не в списке", "inhierarchy", "В группе", "notinhierarchy", "Не в группе", "inlistbyhierarchy", "В группе из списка", "notinlistbyhierarchy", "Не в группе из списка", "contains", "Содержит", "notcontains", "Не содержит", "beginswith", "Начинается с", "notbeginswith", "Не начинается с", "like", "Подобно", "notlike", "Не подобно", "filled", "Заполнено", "notfilled", "Не заполнено")

// CmpText – _CMP_TEXT.
var CmpText = dictS("equal", "=", "notequal", "<>", "less", "<", "lessorequal", "<=", "greater", ">", "greaterorequal", ">=", "inlist", "в списке", "notinlist", "не в списке", "inhierarchy", "в иерархии", "inlistbyhierarchy", "в списке по иерархии", "notinhierarchy", "не в иерархии", "notinlistbyhierarchy", "не в списке по иерархии", "contains", "содержит", "notcontains", "не содержит", "beginswith", "начинается с", "notbeginswith", "не начинается с", "like", "подобно", "notlike", "не подобно", "filled", "заполнено", "notfilled", "не заполнено")

// CollectionTypes – _COLLECTION_TYPES.
var CollectionTypes = dictS("v8:ValueTable", "таблица значений", "v8:ValueTree", "дерево значений", "v8:ValueListType", "список значений", "mxl:SpreadsheetDocument", "табличный документ", "fd:FormattedDocument", "форматированный документ", "v8:TextDocument", "текстовый документ")

// CollTypes – _COLL_TYPES.
var CollTypes = dictS("struct", "структура", "fstruct", "фиксированнаяструктура", "array", "массив", "farray", "фиксированныймассив", "map", "соответствие", "fmap", "фиксированноесоответствие")

// DcxColls – _DCX_COLLS.
var DcxColls = map[string]bool{"вычисляемыеполя": true, "источникиданных": true, "наборыданных": true, "параметры": true, "поляитога": true, "связинаборовданных": true}

// DcxFind – _DCX_FIND.
var DcxFind = dictS("dcxset", "имя", "dcxparam", "имя", "dcxsrc", "имя", "dctplparam", "имя", "dctplset", "имя", "dcxcalc", "путькданным", "dcxfield", "путькданным", "dcxtotal", "путькданным", "regrecs", "\x00name")

// DcxSetTypes – _DCX_SET_TYPES.
var DcxSetTypes = dictS("query", "наборданныхзапроссхемыкомпоновкиданных", "object", "наборданныхобъектсхемыкомпоновкиданных", "union", "наборданныхобъединениесхемыкомпоновкиданных")

// DcParts – _DC_PARTS.
var DcParts = map[string]bool{"выбор": true, "дополнительныесвойства": true, "отбор": true, "параметрывывода": true, "параметрыданных": true, "порядок": true, "структура": true, "условноеоформление": true}

// Eprops – _EPROPS.
var Eprops = dictS("type", "вид", "datapath", "путькданным", "group", "группировка", "showtitle", "отображениезаголовка", "titlelocation", "положениезаголовка", "width", "ширина", "height", "высота", "horizontalstretch", "растягиватьпогоризонтали", "verticalstretch", "растягиватьповертикали", "commandname", "имякоманды", "tooltip", "подсказка", "tooltiprepresentation", "отображениеподсказки", "hyperlink", "гиперссылка", "multiline", "многострочныйрежим", "inputhint", "подсказкаввода", "representation", "отображение", "maxwidth", "максимальнаяширина", "automaxwidth", "автомаксимальнаяширина", "horizontalalign", "горизонтальноеположение")

// Exclusive – _EXCLUSIVE.
const Exclusive = "\x00excl"

// FmtEn – _FMT_EN.
var FmtEn = dictS("nd", "чц", "nfd", "чдц", "ns", "чс", "nds", "чрд", "ngs", "чрг", "nz", "чн", "nlz", "чвн", "ng", "чг", "nn", "чо", "nf", "чф", "bf", "бл", "bt", "би", "l", "л")

// FormEnums – _FORM_ENUMS.
var FormEnums = []string{"видполяформы formfieldtype", "видгруппыформы formgrouptype", "виддекорацииформы formdecorationtype", "видкнопкиформы formbuttontype", "группировкаподчиненныхэлементовформы childformitemsgroup", "положениезаголовкаэлементаформы formitemtitlelocation", "отображениеобычнойгруппы usualgrouprepresentation", "отображениеподсказки tooltiprepresentation", "поведениеобычнойгруппы usualgroupbehavior", "горизонтальноеположениеэлемента itemhorizontallocation", "вертикальноеположениеэлемента itemverticalalign", "отображениекнопки buttonrepresentation", "отображениефигурыкнопки buttonshaperepresentation"}

// FormMethods – _FORM_METHODS.
var FormMethods = map[string]bool{"changeattributes": true, "createusersettingsformitems": true, "formattributetovalue": true, "getattributes": true, "valuetoformattribute": true, "значениевреквизитформы": true, "изменитьреквизиты": true, "получитьреквизиты": true, "реквизитформывзначение": true, "создатьэлементыформыпользовательскихнастроек": true}

// GroupTypes – _GROUP_TYPES.
var GroupTypes = dictS("Items", "элементы", "Hierarchy", "иерархия", "HierarchyOnly", "толькоиерархия")

// Grp – _GRP.
var Grp = dictS("группаи", "and", "andgroup", "and", "группаили", "or", "orgroup", "or", "группане", "not", "notgroup", "not")

// Hooks – _HOOKS.
var Hooks = dictS("перед", "before", "before", "before", "после", "after", "after", "after", "вместо", "instead", "around", "instead", "изменениеиконтроль", "change", "changeandvalidate", "change")

// Hundreds – _HUNDREDS.
var Hundreds = []string{"_", "сто", "двести", "триста", "четыреста", "пятьсот", "шестьсот", "семьсот", "восемьсот", "девятьсот"}

// Idle – _IDLE.
var Idle = map[string]bool{"attachidlehandler": true, "detachidlehandler": true, "отключитьобработчикожидания": true, "подключитьобработчикожидания": true}

// InfoTables – _INFO_TABLES.
var InfoTables = map[string]bool{"informationregister": true, "регистрсведений": true}

// IrUnits – _IR_UNITS.
var IrUnits = dictS("second", "секунда", "day", "день", "month", "месяц", "quarter", "квартал", "year", "год", "recorderposition", "секунда")

// ItemsKinds – _ITEMS_KINDS.
var ItemsKinds = map[string]bool{"p:dccitems": true, "p:dcitems": true, "p:dctitems": true}

// ItemsOf – _ITEMS_OF.
var ItemsOf = dictS("dcgroup", "dcitems", "dctgroup", "dctitems", "dccgroup", "dccitems")

// ItemTypes – _ITEM_TYPES.
var ItemTypes = dictS("UsualGroup", "группаформы", "Pages", "группаформы", "Page", "группаформы", "ColumnGroup", "группаформы", "CommandBar", "группаформы", "ButtonGroup", "группаформы", "Popup", "группаформы", "ContextMenu", "группаформы", "AutoCommandBar", "группаформы", "Table", "таблицаформы", "Button", "кнопкаформы", "LabelDecoration", "декорацияформы", "PictureDecoration", "декорацияформы", "ExtendedTooltip", "декорацияформы")

// KindByName – _KIND_BY_NAME.
var KindByName = dictS("документ", "Document", "справочник", "Catalog", "перечисление", "Enum", "планвидовхарактеристик", "ChartOfCharacteristicTypes", "плансчетов", "ChartOfAccounts", "планвидоврасчета", "ChartOfCalculationTypes", "бизнеспроцесс", "BusinessProcess", "задача", "Task", "планобмена", "ExchangePlan", "обработка", "DataProcessor", "отчет", "Report", "регистрсведений", "InformationRegister", "регистрнакопления", "AccumulationRegister", "регистрбухгалтерии", "AccountingRegister", "регистррасчета", "CalculationRegister", "журналдокументов", "DocumentJournal", "общиймодуль", "CommonModule", "функциональнаяопция", "FunctionalOption", "константа", "Constant", "роль", "Role", "подсистема", "Subsystem", "определяемыйтип", "DefinedType", "общаяформа", "CommonForm", "параметрсеанса", "SessionParameter", "document", "Document", "catalog", "Catalog", "enum", "Enum", "chartofcharacteristictypes", "ChartOfCharacteristicTypes", "chartofaccounts", "ChartOfAccounts", "chartofcalculationtypes", "ChartOfCalculationTypes", "businessprocess", "BusinessProcess", "task", "Task", "exchangeplan", "ExchangePlan", "dataprocessor", "DataProcessor", "report", "Report", "informationregister", "InformationRegister", "accumulationregister", "AccumulationRegister", "accountingregister", "AccountingRegister", "calculationregister", "CalculationRegister", "documentjournal", "DocumentJournal", "commonmodule", "CommonModule", "functionaloption", "FunctionalOption", "constant", "Constant", "role", "Role", "subsystem", "Subsystem", "definedtype", "DefinedType", "commonform", "CommonForm", "sessionparameter", "SessionParameter")

// KindRef – _KIND_REF.
var KindRef = dictS("Catalog", "справочникссылка", "Document", "документссылка", "Enum", "перечислениессылка", "ChartOfCharacteristicTypes", "планвидовхарактеристикссылка", "ChartOfAccounts", "плансчетовссылка", "ChartOfCalculationTypes", "планвидоврасчетассылка", "BusinessProcess", "бизнеспроцессссылка", "Task", "задачассылка", "ExchangePlan", "планобменассылка")

// KindTypes – _KIND_TYPES.
var KindTypes = dictS("field", "полеформы", "group", "группаформы", "button", "кнопкаформы", "decoration", "декорацияформы", "table", "таблицаформы")

// LineTypes – _LINE_TYPES.
var LineTypes = dictS("сплошная", "Solid", "solid", "Solid", "пунктир", "Dotted", "dotted", "Dotted", "редкийпунктир", "ThinDashed", "thindashed", "ThinDashed", "крупныйпунктир", "LargeDashed", "largedashed", "LargeDashed", "толстыйпунктир", "ThickDashed", "thickdashed", "ThickDashed", "двойная", "Double", "double", "Double", "нетлинии", "None", "none", "None")

// ListCmp – _LIST_CMP.
var ListCmp = map[string]bool{"inlist": true, "inlistbyhierarchy": true, "notinlist": true, "notinlistbyhierarchy": true}

// Managers – _MANAGERS.
var Managers = dictS("справочники catalogs", "справочникссылка", "документы documents", "документссылка", "перечисления enums", "перечислениессылка", "планывидовхарактеристик chartsofcharacteristictypes", "планвидовхарактеристикссылка", "планысчетов chartsofaccounts", "плансчетовссылка", "планывидоврасчета chartsofcalculationtypes", "планвидоврасчетассылка", "бизнеспроцессы businessprocesses", "бизнеспроцессссылка", "задачи tasks", "задачассылка", "планыобмена exchangeplans", "планобменассылка", "обработки dataprocessors", "обработка", "отчеты reports", "отчет", "регистрысведений informationregisters", "регистрсведений", "регистрынакопления accumulationregisters", "регистрнакопления", "регистрыбухгалтерии accountingregisters", "регистрбухгалтерии", "регистрырасчета calculationregisters", "регистррасчета", "журналыдокументов documentjournals", "журналдокументов")

// MetaColl – _META_COLL.
var MetaColl = dictS("документы", "Document", "documents", "Document", "справочники", "Catalog", "catalogs", "Catalog", "перечисления", "Enum", "enums", "Enum", "обработки", "DataProcessor", "dataprocessors", "DataProcessor", "отчеты", "Report", "reports", "Report", "регистрысведений", "InformationRegister", "informationregisters", "InformationRegister", "регистрынакопления", "AccumulationRegister", "accumulationregisters", "AccumulationRegister", "регистрыбухгалтерии", "AccountingRegister", "accountingregisters", "AccountingRegister", "регистрырасчета", "CalculationRegister", "calculationregisters", "CalculationRegister", "планывидовхарактеристик", "ChartOfCharacteristicTypes", "chartsofcharacteristictypes", "ChartOfCharacteristicTypes", "планысчетов", "ChartOfAccounts", "chartsofaccounts", "ChartOfAccounts", "планывидоврасчета", "ChartOfCalculationTypes", "chartsofcalculationtypes", "ChartOfCalculationTypes", "бизнеспроцессы", "BusinessProcess", "businessprocesses", "BusinessProcess", "задачи", "Task", "tasks", "Task", "планыобмена", "ExchangePlan", "exchangeplans", "ExchangePlan", "журналыдокументов", "DocumentJournal", "documentjournals", "DocumentJournal", "общиемодули", "CommonModule", "commonmodules", "CommonModule", "функциональныеопции", "FunctionalOption", "functionaloptions", "FunctionalOption", "константы", "Constant", "constants", "Constant", "роли", "Role", "roles", "Role", "подсистемы", "Subsystem", "subsystems", "Subsystem", "определяемыетипы", "DefinedType", "definedtypes", "DefinedType", "общиеформы", "CommonForm", "commonforms", "CommonForm", "параметрысеанса", "SessionParameter", "sessionparameters", "SessionParameter", "регламентныезадания", "ScheduledJob", "scheduledjobs", "ScheduledJob")

// MetaSub – _META_SUB.
var MetaSub = dictS("реквизиты", "Реквизит", "attributes", "Реквизит", "табличныечасти", "ТабличнаяЧасть", "tabularsections", "ТабличнаяЧасть", "стандартныереквизиты", "СтандартныйРеквизит", "standardattributes", "СтандартныйРеквизит", "формы", "Форма", "forms", "Форма", "команды", "Команда", "commands", "Команда", "макеты", "Макет", "templates", "Макет", "измерения", "Измерение", "dimensions", "Измерение", "ресурсы", "Ресурс", "resources", "Ресурс", "значенияперечисления", "ЗначениеПеречисления", "enumvalues", "ЗначениеПеречисления")

// MgrTypes – _MGR_TYPES.
var MgrTypes = dictS("ChartOfCharacteristicTypes", "планвидовхарактеристикменеджер", "BusinessProcess", "бизнеспроцессменеджер", "InformationRegister", "регистрсведенийменеджер", "Enum", "перечислениеменеджер", "AccumulationRegister", "регистрнакопленияменеджер", "ChartOfAccounts", "плансчетовменеджер", "Task", "задачаменеджер", "DocumentJournal", "журналдокументовменеджер", "Catalog", "справочникменеджер", "ExchangePlan", "планобменаменеджер", "AccountingRegister", "регистрбухгалтериименеджер", "Report", "отчетменеджер", "ChartOfCalculationTypes", "планвидоврасчетаменеджер", "DataProcessor", "обработкаменеджер", "CalculationRegister", "регистррасчетаменеджер", "Document", "документменеджер")

// MonthsNom – _MONTHS_NOM.
var MonthsNom = []string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}

// NewKinds – _NEW_KINDS.
var NewKinds = dictS("полеформы", "field", "группаформы", "group", "кнопкаформы", "button", "декорацияформы", "decoration", "таблицаформы", "table")

// NewNumber – _NEW_NUMBER.
var NewNumber = map[string]bool{"setnewcode": true, "setnewnumber": true, "установитьновыйкод": true, "установитьновыйномер": true}

// NewStruct – _NEW_STRUCT.
var NewStruct = dictS("группировкакомпоновкиданных", "dcgroup", "таблицакомпоновкиданных", "dctable", "диаграммакомпоновкиданных", "dcchart", "настройкивложенногообъектакомпоновкиданных", "dcnested")

// Noop – _NOOP.
var Noop = map[string]bool{"activatewindow": true, "attachidlehandler": true, "beep": true, "begintransaction": true, "committransaction": true, "detachidlehandler": true, "execute": true, "message": true, "notify": true, "notifychanged": true, "notifychoice": true, "openform": true, "openvalue": true, "refreshinterface": true, "rollbacktransaction": true, "setprivilegedmode": true, "showmessagebox": true, "showquerybox": true, "showusernotification": true, "showvalue": true, "writelogevent": true, "активизироватьокно": true, "выполнить": true, "записьжурналарегистрации": true, "зафиксироватьтранзакцию": true, "звуковойсигнал": true, "начатьтранзакцию": true, "обновитьинтерфейс": true, "оповестить": true, "оповеститьобизменении": true, "оповеститьовыборе": true, "отключитьобработчикожидания": true, "открытьзначение": true, "открытьформу": true, "отменитьтранзакцию": true, "подключитьобработчикожидания": true, "показатьвопрос": true, "показатьзначение": true, "показатьоповещениепользователя": true, "показатьпредупреждение": true, "сообщить": true, "установитьпривилегированныйрежим": true}

// NoUs – _NO_US.
var NoUs = dictS("id", "", "view", "quick", "pres", "")

// ObjectKinds – _OBJECT_KINDS.
var ObjectKinds = map[string]bool{"BusinessProcess": true, "Catalog": true, "ChartOfAccounts": true, "ChartOfCalculationTypes": true, "ChartOfCharacteristicTypes": true, "DataProcessor": true, "Document": true, "ExchangePlan": true, "Report": true, "Task": true}

// ObjKinds – _OBJ_KINDS.
var ObjKinds = map[string]bool{"BusinessProcess": true, "Catalog": true, "ChartOfAccounts": true, "ChartOfCalculationTypes": true, "ChartOfCharacteristicTypes": true, "Document": true, "ExchangePlan": true, "Task": true}

// ObjMethods – _OBJ_METHODS.
var ObjMethods = dictSet("Report", map[string]bool{"checkfilling": true, "composeresult": true, "getform": true, "getsettingsform": true, "gettemplate": true, "metadata": true, "метаданные": true, "получитьмакет": true, "получитьформу": true, "получитьформунастроек": true, "проверитьзаполнение": true, "скомпоноватьрезультат": true}, "DataProcessor", map[string]bool{"checkfilling": true, "getform": true, "gettemplate": true, "metadata": true, "метаданные": true, "получитьмакет": true, "получитьформу": true, "проверитьзаполнение": true})

// ObjPropEnums – _OBJ_PROP_ENUMS.
var ObjPropEnums = dictS("проведение", "проведение", "posting", "проведение")

// ObjStd – _OBJ_STD.
var ObjStd = []string{"Ссылка", "ПометкаУдаления", "Предопределенный", "ИмяПредопределенныхДанных", "Код", "Наименование", "Родитель", "Владелец", "ЭтоГруппа", "Номер", "Дата", "Проведен"}

// ObjTables – _OBJ_TABLES.
var ObjTables = map[string]bool{"businessprocess": true, "catalog": true, "chartofaccounts": true, "chartofcalculationtypes": true, "chartofcharacteristictypes": true, "document": true, "enum": true, "exchangeplan": true, "task": true, "бизнеспроцесс": true, "документ": true, "задача": true, "перечисление": true, "планвидоврасчета": true, "планвидовхарактеристик": true, "планобмена": true, "плансчетов": true, "справочник": true}

// Ones – _ONES.
var Ones = dictL("м", []string{"ноль", "один", "два", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}, "ж", []string{"ноль", "одна", "две", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}, "с", []string{"ноль", "одно", "два", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"})

// OutParams – _OUT_PARAMS.
var OutParams = dictS("заголовок", "title", "выводитьзаголовок", "titleoutput", "выводитьотбор", "filteroutput", "выводитьпараметрыданных", "dataparametersoutput", "макетоформления", "appearancetemplate", "расположениеитогов", "totalsplacement", "расположениересурсов", "resourceplacement", "типдиаграммы", "charttype", "расположениеобщихитогов", "overallsplacement")

// OwnMethods – _OWN_METHODS.
var OwnMethods = map[string]bool{"isnew": true, "этоновый": true}

// Palias – _PALIAS.
var Palias = dictS("items", "элементы", "fields", "поля", "filter", "отбор", "appearance", "оформление", "use", "использование", "presentation", "представление", "leftvalue", "левоезначение", "comparisontype", "видсравнения", "rightvalue", "правоезначение", "grouptype", "типгруппы", "field", "поле", "value", "значение", "parameter", "параметр", "viewmode", "режимотображения", "check", "пометка", "usersettingid", "идентификаторпользовательскойнастройки", "application", "применение", "usersettingpresentation", "представлениепользовательскойнастройки", "settings", "настройки", "usersettings", "пользовательскиенастройки", "fixedsettings", "фиксированныенастройки", "dataparameters", "параметрыданных", "outputparameters", "параметрывывода", "order", "порядок", "selection", "выбор", "structure", "структура", "conditionalappearance", "условноеоформление", "additionalproperties", "дополнительныесвойства", "settingsvariants", "вариантынастроек", "defaultsettings", "настройкипоумолчанию", "name", "имя", "variant", "вариант", "startdate", "датаначала", "enddate", "датаокончания", "filteravailablefields", "доступныеполяотбора", "availableparameters", "доступныепараметры", "nestedparametervalues", "значениявложенныхпараметров", "rows", "строки", "columns", "колонки", "series", "серии", "points", "точки", "valuetype", "типзначения", "availablevalues", "доступныезначения", "choiceform", "формавыбора", "valuelistallowed", "доступенсписокзначений", "title", "заголовок", "folder", "папка", "resource", "ресурс", "visible", "видимость")

// ParamPrefix – _PARAM.
const ParamPrefix = "\x00param:"

// Periods – _PERIODS.
var Periods = dictS("Yesterday", "Вчера", "TillEndOfThisYear", "ДоКонцаЭтогоГода", "TillEndOfThisQuarter", "ДоКонцаЭтогоКвартала", "TillEndOfThisMonth", "ДоКонцаЭтогоМесяца", "TillEndOfThisHalfYear", "ДоКонцаЭтогоПолугодия", "TillEndOfThisTenDays", "ДоКонцаЭтойДекады", "TillEndOfThisWeek", "ДоКонцаЭтойНедели", "Tomorrow", "Завтра", "Month", "Месяц", "Last7Days", "Последние7Дней", "Custom", "ПроизвольныйПериод", "LastTenDays", "ПрошлаяДекада", "LastTenDaysTillSameDayNumber", "ПрошлаяДекадаДоТакогоЖеНомераДня", "LastWeek", "ПрошлаяНеделя", "LastWeekTillSameWeekDay", "ПрошлаяНеделяДоТакогоЖеДняНедели", "LastHalfYear", "ПрошлоеПолугодие", "LastHalfYearTillSameDate", "ПрошлоеПолугодиеДоТакойЖеДаты", "LastYear", "ПрошлыйГод", "LastYearTillSameDate", "ПрошлыйГодДоТакойЖеДаты", "LastQuarter", "ПрошлыйКвартал", "LastQuarterTillSameDate", "ПрошлыйКварталДоТакойЖеДаты", "LastMonth", "ПрошлыйМесяц", "LastMonthTillSameDate", "ПрошлыйМесяцДоТакойЖеДаты", "Today", "Сегодня", "NextTenDays", "СледующаяДекада", "NextTenDaysTillSameDayNumber", "СледующаяДекадаДоТакогоЖеНомераДня", "NextWeek", "СледующаяНеделя", "NextWeekTillSameWeekDay", "СледующаяНеделяДоТакогоЖеДняНедели", "NextHalfYear", "СледующееПолугодие", "NextHalfYearTillSameDate", "СледующееПолугодиеДоТакойЖеДаты", "Next7Days", "Следующие7Дней", "NextYear", "СледующийГод", "NextYearTillSameDate", "СледующийГодДоТакойЖеДаты", "NextQuarter", "СледующийКвартал", "NextQuarterTillSameDate", "СледующийКварталДоТакойЖеДаты", "NextMonth", "СледующийМесяц", "NextMonthTillSameDate", "СледующийМесяцДоТакойЖеДаты", "FromBeginningOfThisYear", "СНачалаЭтогоГода", "FromBeginningOfThisQuarter", "СНачалаЭтогоКвартала", "FromBeginningOfThisMonth", "СНачалаЭтогоМесяца", "FromBeginningOfThisHalfYear", "СНачалаЭтогоПолугодия", "FromBeginningOfThisTenDays", "СНачалаЭтойДекады", "FromBeginningOfThisWeek", "СНачалаЭтойНедели", "ThisTenDays", "ЭтаДекада", "ThisWeek", "ЭтаНеделя", "ThisHalfYear", "ЭтоПолугодие", "ThisYear", "ЭтотГод", "ThisQuarter", "ЭтотКвартал", "ThisMonth", "ЭтотМесяц")

// PeriodProps – _PERIOD_PROPS.
var PeriodProps = dictS("датаначала", "датаначала", "startdate", "датаначала", "датаокончания", "датаокончания", "enddate", "датаокончания")

// PeriodUnits – _PERIOD_UNITS.
var PeriodUnits = dictS("неделя", "неделя", "недели", "неделя", "декада", "декада", "декады", "декада", "месяц", "месяц", "месяца", "месяц", "квартал", "квартал", "квартала", "квартал", "полугодие", "полугодие", "полугодия", "полугодие", "год", "год", "года", "год")

// PerFields – _PER_FIELDS.
var PerFields = [][2]string{{"ПериодСекунда", "секунда"}, {"ПериодМинута", "минута"}, {"ПериодЧас", "час"}, {"ПериодДень", "день"}, {"ПериодНеделя", "неделя"}, {"ПериодДекада", "декада"}, {"ПериодМесяц", "месяц"}, {"ПериодКвартал", "квартал"}, {"ПериодПолугодие", "полугодие"}, {"ПериодГод", "год"}}

// PerUnits – _PER_UNITS.
var PerUnits = dictS("секунда", "секунда", "second", "секунда", "минута", "минута", "minute", "минута", "час", "час", "hour", "час", "день", "день", "day", "день", "неделя", "неделя", "week", "неделя", "декада", "декада", "tenday", "декада", "месяц", "месяц", "month", "месяц", "квартал", "квартал", "quarter", "квартал", "полугодие", "полугодие", "halfyear", "полугодие", "год", "год", "year", "год")

// PluralCats – _PLURAL_CATS.
var PluralCats = []string{"zero", "one", "two", "few", "many", "other"}

// Preadonly – _PREADONLY.
var Preadonly = dictSet("p:ca", map[string]bool{"элементы": true}, "p:caitem", map[string]bool{"отбор": true, "оформление": true, "поля": true}, "p:cafields", map[string]bool{"элементы": true}, "p:filter", map[string]bool{"доступныеполяотбора": true, "элементы": true}, "p:filtergroup", map[string]bool{"элементы": true}, "p:vt", map[string]bool{"колонки": true}, "p:composer", map[string]bool{"настройки": true, "пользовательскиенастройки": true, "фиксированныенастройки": true}, "p:dynlist", map[string]bool{"компоновщикнастроек": true, "отбор": true, "параметры": true, "порядок": true, "условноеоформление": true}, "p:bgjob", map[string]bool{"имяметода": true, "информацияобошибке": true, "ключ": true, "конец": true, "наименование": true, "начало": true, "расположение": true, "регламентноезадание": true, "состояние": true, "уникальныйидентификатор": true}, "p:dcsettings", map[string]bool{"выбор": true, "дополнительныесвойства": true, "отбор": true, "параметрывывода": true, "параметрыданных": true, "порядок": true, "структура": true, "условноеоформление": true}, "p:usersettings", map[string]bool{"дополнительныесвойства": true, "элементы": true}, "p:dataparams", map[string]bool{"доступныепараметры": true, "элементы": true}, "p:outparams", map[string]bool{"доступныепараметры": true, "элементы": true}, "p:dcorder", map[string]bool{"элементы": true}, "p:param", map[string]bool{"значениявложенныхпараметров": true}, "p:dcselection", map[string]bool{"элементы": true}, "p:dcschema", map[string]bool{"вариантынастроек": true, "настройкипоумолчанию": true}, "p:dcvariant", map[string]bool{"настройки": true}, "p:dcgroup", map[string]bool{"выбор": true, "дополнительныесвойства": true, "отбор": true, "параметрывывода": true, "параметрыданных": true, "порядок": true, "структура": true, "условноеоформление": true}, "p:dctgroup", map[string]bool{"выбор": true, "дополнительныесвойства": true, "отбор": true, "параметрывывода": true, "параметрыданных": true, "порядок": true, "структура": true, "условноеоформление": true}, "p:dccgroup", map[string]bool{"выбор": true, "дополнительныесвойства": true, "отбор": true, "параметрывывода": true, "параметрыданных": true, "порядок": true, "структура": true, "условноеоформление": true}, "p:dcnested", map[string]bool{"выбор": true, "дополнительныесвойства": true, "отбор": true, "параметрывывода": true, "параметрыданных": true, "порядок": true, "структура": true, "условноеоформление": true}, "p:dctable", map[string]bool{"выбор": true, "колонки": true, "параметрывывода": true, "строки": true, "условноеоформление": true}, "p:dcchart", map[string]bool{"выбор": true, "параметрывывода": true, "серии": true, "точки": true, "условноеоформление": true}, "p:mxl", map[string]bool{"области": true, "параметры": true}, "p:qres", map[string]bool{"колонки": true})

// FormProps – _PROPS.
var FormProps = dictS("видимость", "видимость", "visible", "видимость", "доступность", "доступность", "enabled", "доступность", "толькопросмотр", "толькопросмотр", "readonly", "толькопросмотр", "заголовок", "заголовок", "title", "заголовок", "текущаястраница", "текущаястраница", "currentpage", "текущаястраница", "отображениестраниц", "отображениестраниц", "pagesrepresentation", "отображениестраниц")

// PtypeNames – _PTYPE_NAMES.
var PtypeNames = dictS("p:ca", "условноеоформлениекомпоновкиданных", "p:caitem", "элементусловногооформлениякомпоновкиданных", "p:cafields", "оформляемыеполякомпоновкиданных", "p:cafield", "оформляемоеполекомпоновкиданных", "p:filter", "отборкомпоновкиданных", "p:filteritem", "элементотборакомпоновкиданных", "p:filtergroup", "группаэлементовотборакомпоновкиданных", "p:appearance", "оформлениекомпоновкиданных", "p:param", "значениепараметранастроеккомпоновкиданных", "p:list:vl", "списокзначений", "p:vlitem", "элементсписказначений", "p:vt", "таблицазначений", "p:vtrow", "строкатаблицызначений", "p:vtcol", "колонкатаблицызначений", "p:formattr", "реквизитформы", "p:composer", "компоновщикнастроеккомпоновкиданных", "p:dcsettings", "настройкикомпоновкиданных", "p:dynlist", "динамическийсписок", "p:bgjob", "фоновоезадание", "p:usersettings", "пользовательскиенастройкикомпоновкиданных", "p:dataparams", "значенияпараметровнастроеккомпоновкиданных", "p:outparams", "значенияпараметроввыводакомпоновкиданных", "p:dcorder", "порядоккомпоновкиданных", "p:dcselection", "выбранныеполякомпоновкиданных", "p:dcgroup", "группировкакомпоновкиданных", "p:dctable", "таблицакомпоновкиданных", "p:dcchart", "диаграммакомпоновкиданных", "p:dcnested", "настройкивложенногообъектакомпоновкиданных", "p:dcschema", "схемакомпоновкиданных", "p:dcvariant", "вариантнастроеккомпоновкиданных", "p:period", "стандартныйпериод", "p:dctgroup", "группировкатаблицыкомпоновкиданных", "p:dccgroup", "группировкадиаграммыкомпоновкиданных", "p:dcitems", "коллекцияэлементовструктурынастроеккомпоновкиданных", "p:dctitems", "коллекцияэлементовструктурытаблицыкомпоновкиданных", "p:dccitems", "коллекцияэлементовструктурыдиаграммыкомпоновкиданных", "p:dcavailfields", "доступныеполякомпоновкиданных", "p:dcavailfield", "доступноеполеотборакомпоновкиданных", "p:dcavailparams", "доступныепараметрыкомпоновкиданных", "p:dcavailparam", "доступныйпараметркомпоновкиданных", "p:mxl", "табличныйдокумент", "p:mxlarea", "областьячеектабличногодокумента", "p:mxlareas", "областитабличногодокумента", "p:mxlparams", "параметрытабличногодокумента", "p:qres", "результатзапроса", "p:qsel", "выборкаизрезультатазапроса", "p:vstore", "хранилищезначения", "p:hash", "хешированиеданных", "p:recmgr", "менеджерзаписирегистрасведений", "p:dcsource", "источникдоступныхнастроеккомпоновкиданных", "p:dctplcomposer", "компоновщикмакетакомпоновкиданных", "p:dctpl", "макеткомпоновкиданных", "p:list:dctplparam", "значенияпараметровмакетакомпоновкиданных", "p:dctplparam", "значениепараметрамакетакомпоновкиданных", "p:list:dctplset", "наборыданныхмакетакомпоновкиданных", "p:dctplset", "макетнабораданныхзапросмакетакомпоновкиданных", "p:dcproc", "процессоркомпоновкиданных", "p:dcoutvc", "процессорвыводарезультатакомпоновкиданныхвколлекциюзначений", "p:dcouttd", "процессорвыводарезультатакомпоновкиданныхвтабличныйдокумент", "p:list:dcxset", "наборыданныхсхемыкомпоновкиданных", "p:dcxsrc", "источникданныхсхемыкомпоновкиданных", "p:dcxfield", "поленабораданныхсхемыкомпоновкиданных", "p:dcxcalc", "вычисляемоеполесхемыкомпоновкиданных", "p:dcxtotal", "полеитогасхемыкомпоновкиданных", "p:dcxparam", "параметрсхемыкомпоновкиданных", "p:dcxlink", "связьнаборовданныхсхемыкомпоновкиданных", "p:dcgroupfields", "полягруппировкикомпоновкиданных", "p:dcgroupfield", "полегруппировкикомпоновкиданных", "p:dcgroupauto", "автополегруппировкикомпоновкиданных", "p:dcselfield", "выбранноеполекомпоновкиданных", "p:dcselauto", "автовыбранноеполекомпоновкиданных", "p:dcselfolder", "группавыбранныхполейкомпоновкиданных", "p:dcorderfield", "элементпорядкакомпоновкиданных", "p:dcorderauto", "автоэлементпорядкакомпоновкиданных", "p:qschema", "схемазапроса", "p:list:qsq", "пакетзапросовсхемызапроса", "p:qsq", "запросвыборасхемызапроса", "p:qsdrop", "запросуничтожениятаблицысхемызапроса", "p:list:qsop", "операторысхемызапроса", "p:qsop", "операторвыборасхемызапроса", "p:list:qsdcf", "полявыборакомпоновкиданныхсхемызапроса", "p:qsdcf", "полевыборакомпоновкиданныхсхемызапроса", "p:list:qsdcw", "выраженияотборакомпоновкиданныхсхемызапроса", "p:qsdcw", "выражениеотборакомпоновкиданныхсхемызапроса", "p:list:qscol", "колонкисхемызапроса", "p:qscol", "колонкасхемызапроса", "p:list:qsexpr", "выражениясхемызапроса", "p:qsexpr", "выражениесхемызапроса", "p:list:qssrc", "источникисхемызапроса", "p:qssrc", "источниксхемызапроса", "p:qstable", "таблицасхемызапроса", "p:qstemp", "описаниевременнойтаблицысхемызапроса", "p:list:qsparam", "параметрытаблицысхемызапроса", "p:numq", "квалификаторычисла", "p:strq", "квалификаторыстроки", "p:dateq", "квалификаторыдаты")

// Pure – _PURE.
var Pure = map[string]bool{"addmonth": true, "begofday": true, "begofmonth": true, "begofquarter": true, "begofweek": true, "begofyear": true, "char": true, "charcode": true, "currentdate": true, "currentsessiondate": true, "currentuniversaldate": true, "day": true, "endofday": true, "endofmonth": true, "endofquarter": true, "endofweek": true, "endofyear": true, "errordescription": true, "errorinfo": true, "format": true, "getfromtempstorage": true, "getnavigationlink": true, "hour": true, "istempstorageurl": true, "minute": true, "month": true, "puttotempstorage": true, "second": true, "strcompare": true, "strgetline": true, "strlinecount": true, "weekday": true, "xmlstring": true, "xmlvalue": true, "xmlзначение": true, "xmlстрока": true, "year": true, "год": true, "день": true, "деньнедели": true, "добавитьмесяц": true, "значениеизстрокивнутр": true, "информацияобошибке": true, "кодсимвола": true, "конецгода": true, "конецдня": true, "конецквартала": true, "конецмесяца": true, "конецнедели": true, "кратноепредставлениеошибки": true, "месяц": true, "минута": true, "началогода": true, "началодня": true, "началоквартала": true, "началомесяца": true, "началонедели": true, "новыйуникальныйидентификатор": true, "описаниеошибки": true, "подробноепредставлениеошибки": true, "получитьизвременногохранилища": true, "получитьнавигационнуюссылку": true, "поместитьвовременноехранилище": true, "секунда": true, "символ": true, "строкавнутр": true, "стрполучитьстроку": true, "стрсравнить": true, "стрчислострок": true, "текущаядата": true, "текущаядатасеанса": true, "текущаяуниверсальнаядата": true, "формат": true, "час": true, "этоадресвременногохранилища": true}

// QfnAgg – _QFN_AGG.
var QfnAgg = dictS("сумма", "сумма", "sum", "сумма", "количество", "количество", "count", "количество", "максимум", "максимум", "max", "максимум", "минимум", "минимум", "min", "минимум", "среднее", "среднее", "avg", "среднее")

// QsKinds – _QS_KINDS.
var QsKinds = map[string]bool{"p:list:qscol": true, "p:list:qsdcf": true, "p:list:qsdcw": true, "p:list:qsexpr": true, "p:list:qsfield": true, "p:list:qsop": true, "p:list:qsparam": true, "p:list:qsq": true, "p:list:qssrc": true, "p:qschema": true, "p:qscol": true, "p:qsdrop": true, "p:qsexpr": true, "p:qsop": true, "p:qsq": true, "p:qssrc": true, "p:qstable": true, "p:qstemp": true}

// QueryRun – _QUERY_RUN.
var QueryRun = map[string]bool{"execute": true, "executebatch": true, "executebatchwithintermediatedata": true, "выполнить": true, "выполнитьпакет": true, "выполнитьпакетспромежуточнымиданными": true}

// QFlip – _Q_FLIP.
var QFlip = dictS("<=", ">=", "<", ">", ">=", "<=", ">", "<")

// QMonths – _Q_MONTHS.
var QMonths = dictI("месяц", 1, "квартал", 3, "полугодие", 6, "год", 12)

// QSeconds – _Q_SECONDS.
var QSeconds = dictI("секунда", 1, "минута", 60, "час", 3600, "день", 86400, "неделя", 604800)

// ReadRights – _READ_RIGHTS.
var ReadRights = map[string]bool{"read": true, "view": true, "просмотр": true, "чтение": true}

// Refinable – _REFINABLE.
var Refinable = map[string]bool{"and": true, "f": true, "n": true, "not": true, "op": true, "or": true}

// RefKind – _REF_KIND.
var RefKind = dictS("справочникссылка", "Catalog", "документссылка", "Document", "перечислениессылка", "Enum", "планвидовхарактеристикссылка", "ChartOfCharacteristicTypes", "плансчетовссылка", "ChartOfAccounts", "планвидоврасчетассылка", "ChartOfCalculationTypes", "бизнеспроцессссылка", "BusinessProcess", "задачассылка", "Task", "планобменассылка", "ExchangePlan", "обработка", "DataProcessor", "отчет", "Report", "регистрсведений", "InformationRegister", "регистрнакопления", "AccumulationRegister", "регистрбухгалтерии", "AccountingRegister", "регистррасчета", "CalculationRegister", "журналдокументов", "DocumentJournal")

// RefParams – _REF_PARAMS.
var RefParams = map[string]bool{"basis": true, "copyingvalue": true, "currentrow": true, "значениекопирования": true, "основание": true, "текущаястрока": true}

// RegRes – _REG_RES.
var RegRes = dictL2("table", [][2]string{{"", "v"}}, "turn", [][2]string{{"Оборот", "v"}, {"Приход", "v"}, {"Расход", "0"}}, "bal", [][2]string{{"Остаток", "v"}}, "balturn", [][2]string{{"НачальныйОстаток", "0"}, {"Приход", "v"}, {"Расход", "0"}, {"Оборот", "v"}, {"КонечныйОстаток", "v"}})

// RegSlots – _REG_SLOTS.
var RegSlots = dictL("table", []string{}, "turn", []string{"start", "end", "per", "cond"}, "bal", []string{"at", "cond"}, "balturn", []string{"start", "end", "per", "method", "cond"})

// RegVt – _REG_VT.
var RegVt = dictS("", "table", "обороты", "turn", "turnovers", "turn", "остатки", "bal", "balance", "bal", "остаткииобороты", "balturn", "balanceandturnovers", "balturn")

// RowsChange – _ROWS_CHANGE.
var RowsChange = map[string]bool{"add": true, "fillvalues": true, "groupby": true, "insert": true, "load": true, "loadcolumn": true, "move": true, "вставить": true, "добавить": true, "загрузить": true, "загрузитьколонку": true, "заполнитьзначения": true, "свернуть": true, "сдвинуть": true}

// RuKinds – _RU_KINDS.
var RuKinds = dictS("Document", "Документ", "Catalog", "Справочник", "Enum", "Перечисление", "ChartOfCharacteristicTypes", "ПланВидовХарактеристик", "ChartOfAccounts", "ПланСчетов", "ChartOfCalculationTypes", "ПланВидовРасчета", "BusinessProcess", "БизнесПроцесс", "Task", "Задача", "ExchangePlan", "ПланОбмена", "DataProcessor", "Обработка", "Report", "Отчет", "InformationRegister", "РегистрСведений", "AccumulationRegister", "РегистрНакопления", "AccountingRegister", "РегистрБухгалтерии", "CalculationRegister", "РегистрРасчета", "DocumentJournal", "ЖурналДокументов", "CommonModule", "ОбщийМодуль", "FunctionalOption", "ФункциональнаяОпция", "Constant", "Константа", "Role", "Роль", "Subsystem", "Подсистема", "DefinedType", "ОпределяемыйТип", "CommonForm", "ОбщаяФорма", "SessionParameter", "ПараметрСеанса")

// SafeMode – _SAFE_MODE.
const SafeMode = "\x00safe"

// SampleKinds – _SAMPLE_KINDS.
var SampleKinds = map[string]bool{"p:dcouttd": true, "p:dcoutvc": true, "p:dcproc": true, "p:dcsource": true, "p:dctpl": true, "p:dctplcomposer": true, "p:mxl": true, "p:mxlarea": true, "p:mxlareas": true, "p:mxlparams": true, "p:qres": true, "p:qsel": true, "p:recmgr": true, "p:recobj": true, "p:vstore": true}

// SampleSubject – _SAMPLE_SUBJECT.
const SampleSubject = "рубль, рубля, рублей, м, копейка, копейки, копеек, ж, 2"

// Sess – _SESS.
const Sess = "\x00sess:"

// SessionFnNames – _SESSION_FN_NAMES.
var SessionFnNames = dictS("получитьскоростьклиентскогосоединения getclientconnectionspeed", "получитьскоростьклиентскогосоединения", "текущийрежимзапуска currentrunmode", "текущийрежимзапуска", "конфигурациябазыданныхизмененадинамически databaseconfigurationchangeddynamically", "конфигурациябазыданныхизмененадинамически", "конфигурацияизменена configurationchanged", "конфигурацияизменена")

// SrcProps – _SRC_PROPS.
var SrcProps = dictS("видимость", "visible", "заголовок", "title", "текущаястраница", "page", "отображениестраниц", "switch", "свернута", "collapsed")

// StdAlias – _STD_ALIAS.
var StdAlias = dictS("ref", "ссылка", "deletionmark", "пометкаудаления", "code", "код", "description", "наименование", "parent", "родитель", "owner", "владелец", "isfolder", "этогруппа", "predefined", "предопределенный", "number", "номер", "date", "дата", "posted", "проведен")

// StdForms – _STD_FORMS.
var StdForms = dictS("формаобъекта", "ФормаОбъекта", "формасписка", "ФормаСписка", "формавыбора", "ФормаВыбора", "формагруппы", "ФормаГруппы", "формавыборагруппы", "ФормаВыбораГруппы", "формазаписи", "ФормаЗаписи", "objectform", "ФормаОбъекта", "listform", "ФормаСписка", "choiceform", "ФормаВыбора", "folderform", "ФормаГруппы", "folderchoiceform", "ФормаВыбораГруппы", "recordform", "ФормаЗаписи")

// StdNames – _STD_NAMES.
var StdNames = dictS("проведен", "Проведен", "пометкаудаления", "ПометкаУдаления", "номер", "Номер", "дата", "Дата", "код", "Код", "наименование", "Наименование", "родитель", "Родитель", "владелец", "Владелец", "этогруппа", "ЭтоГруппа", "предопределенный", "Предопределенный", "ссылка", "Ссылка")

// StdTypes – _STD_TYPES.
var StdTypes = dictL("проведен", []string{"xs:boolean"}, "пометкаудаления", []string{"xs:boolean"}, "этогруппа", []string{"xs:boolean"}, "номер", []string{"xs:string"}, "код", []string{"xs:string"}, "наименование", []string{"xs:string"}, "дата", []string{"xs:dateTime"})

// Stores – _STORES.
var Stores = dictS("хранилищеобщихнастроек", "ХранилищеОбщихНастроек", "commonsettingsstorage", "ХранилищеОбщихНастроек", "хранилищесистемныхнастроек", "ХранилищеСистемныхНастроек", "systemsettingsstorage", "ХранилищеСистемныхНастроек", "хранилищенастроекданныхформ", "ХранилищеНастроекДанныхФорм", "formdatasettingsstorage", "ХранилищеНастроекДанныхФорм", "хранилищевариантовотчетов", "ХранилищеВариантовОтчетов", "reportsvariantsstorage", "ХранилищеВариантовОтчетов", "хранилищепользовательскихнастроекотчетов", "ХранилищеПользовательскихНастроекОтчетов", "reportsusersettingsstorage", "ХранилищеПользовательскихНастроекОтчетов")

// StructKinds – _STRUCT_KINDS.
var StructKinds = dictS("StructureItemGroup", "dcgroup", "StructureItemTable", "dctable", "StructureItemChart", "dcchart", "StructureItemNestedObject", "dcnested", "TableGroup", "dctgroup", "ChartGroup", "dccgroup")

// StructObjKinds – _STRUCT_OBJ_KINDS.
var StructObjKinds = map[string]bool{"p:dccgroup": true, "p:dcchart": true, "p:dcgroup": true, "p:dcnested": true, "p:dctable": true, "p:dctgroup": true}

// SysenumCanon – _SYSENUM_CANON.
var SysenumCanon = dictD("видсравнения", dictS("equal", "equal", "равно", "equal", "notequal", "notequal", "неравно", "notequal", "less", "less", "меньше", "less", "lessorequal", "lessorequal", "меньшеилиравно", "lessorequal", "greater", "greater", "больше", "greater", "greaterorequal", "greaterorequal", "большеилиравно", "greaterorequal", "inlist", "inlist", "всписке", "inlist", "notinlist", "notinlist", "невсписке", "notinlist", "inhierarchy", "inhierarchy", "виерархии", "inhierarchy", "inlistbyhierarchy", "inlistbyhierarchy", "вспискепоиерархии", "inlistbyhierarchy", "notinhierarchy", "notinhierarchy", "невиерархии", "notinhierarchy", "notinlistbyhierarchy", "notinlistbyhierarchy", "невспискепоиерархии", "notinlistbyhierarchy", "contains", "contains", "содержит", "contains", "notcontains", "notcontains", "несодержит", "notcontains", "beginswith", "beginswith", "начинаетсяс", "beginswith", "notbeginswith", "notbeginswith", "неначинаетсяс", "notbeginswith", "like", "like", "подобно", "like", "notlike", "notlike", "неподобно", "notlike", "filled", "filled", "заполнено", "filled", "notfilled", "notfilled", "незаполнено", "notfilled"), "типгруппы", dictS("группаи", "and", "andgroup", "and", "группаили", "or", "orgroup", "or", "группане", "not", "notgroup", "not"), "режимзаписидокумента", dictS("write", "запись", "posting", "проведение", "undoposting", "отменапроведения"), "режимпроведениядокумента", dictS("regular", "неоперативный", "realtime", "оперативный"), "состояниефоновогозадания", dictS("active", "активно", "completed", "завершено", "failed", "завершеноаварийно", "canceled", "отменено"), "проведение", dictS("allow", "разрешить", "deny", "запретить"), "режимотображения", dictS("auto", "авто", "quickaccess", "быстрыйдоступ", "normal", "обычный", "inaccessible", "недоступный"), "режимотображениянастроек", dictS("quickaccess", "быстрыйдоступ", "all", "все"), "типпримененияотбора", dictS("items", "элементы", "hierarchy", "иерархия", "hierarchyonly", "толькоиерархия"), "типформыотчета", dictS("main", "основная", "settings", "настройка", "variant", "вариант"), "направлениепоиска", dictS("fromend", "сконца", "frombegin", "сначала"), "видчисловогозначения", dictS("cardinal", "количественное", "ordinal", "порядковое"), "виддвижениянакопления", dictS("receipt", "приход", "expense", "расход"), "виддвиженийбухгалтерии", dictS("debit", "дебет", "credit", "кредит"), "вариантстандартногопериода", dictS("yesterday", "вчера", "tillendofthisyear", "доконцаэтогогода", "tillendofthisquarter", "доконцаэтогоквартала", "tillendofthismonth", "доконцаэтогомесяца", "tillendofthishalfyear", "доконцаэтогополугодия", "tillendofthistendays", "доконцаэтойдекады", "tillendofthisweek", "доконцаэтойнедели", "tomorrow", "завтра", "month", "месяц", "last7days", "последние7дней", "custom", "произвольныйпериод", "lasttendays", "прошлаядекада", "lasttendaystillsamedaynumber", "прошлаядекададотакогоженомерадня", "lastweek", "прошлаянеделя", "lastweektillsameweekday", "прошлаянеделядотакогожеднянедели", "lasthalfyear", "прошлоеполугодие", "lasthalfyeartillsamedate", "прошлоеполугодиедотакойжедаты", "lastyear", "прошлыйгод", "lastyeartillsamedate", "прошлыйгоддотакойжедаты", "lastquarter", "прошлыйквартал", "lastquartertillsamedate", "прошлыйкварталдотакойжедаты", "lastmonth", "прошлыймесяц", "lastmonthtillsamedate", "прошлыймесяцдотакойжедаты", "today", "сегодня", "nexttendays", "следующаядекада", "nexttendaystillsamedaynumber", "следующаядекададотакогоженомерадня", "nextweek", "следующаянеделя", "nextweektillsameweekday", "следующаянеделядотакогожеднянедели", "nexthalfyear", "следующееполугодие", "nexthalfyeartillsamedate", "следующееполугодиедотакойжедаты", "next7days", "следующие7дней", "nextyear", "следующийгод", "nextyeartillsamedate", "следующийгоддотакойжедаты", "nextquarter", "следующийквартал", "nextquartertillsamedate", "следующийкварталдотакойжедаты", "nextmonth", "следующиймесяц", "nextmonthtillsamedate", "следующиймесяцдотакойжедаты", "frombeginningofthisyear", "сначалаэтогогода", "frombeginningofthisquarter", "сначалаэтогоквартала", "frombeginningofthismonth", "сначалаэтогомесяца", "frombeginningofthishalfyear", "сначалаэтогополугодия", "frombeginningofthistendays", "сначалаэтойдекады", "frombeginningofthisweek", "сначалаэтойнедели", "thistendays", "этадекада", "thisweek", "этанеделя", "thishalfyear", "этополугодие", "thisyear", "этотгод", "thisquarter", "этотквартал", "thismonth", "этотмесяц"), "вариантстандартнойдатыначала", dictS("custom", "произвольнаядата", "beginningofthisday", "началоэтогодня", "beginningofthisweek", "началоэтойнедели", "beginningofthistendays", "началоэтойдекады", "beginningofthismonth", "началоэтогомесяца", "beginningofthisquarter", "началоэтогоквартала", "beginningofthishalfyear", "началоэтогополугодия", "beginningofthisyear", "началоэтогогода", "beginningofnextday", "началоследующегодня", "beginningofnextweek", "началоследующейнедели", "beginningofnexttendays", "началоследующейдекады", "beginningofnextmonth", "началоследующегомесяца", "beginningofnextquarter", "началоследующегоквартала", "beginningofnexthalfyear", "началоследующегополугодия", "beginningofnextyear", "началоследующегогода", "beginningoflastday", "началопрошлогодня", "beginningoflastweek", "началопрошлойнедели", "beginningoflasttendays", "началопрошлойдекады", "beginningoflastmonth", "началопрошлогомесяца", "beginningoflastquarter", "началопрошлогоквартала", "beginningoflasthalfyear", "началопрошлогополугодия", "beginningoflastyear", "началопрошлогогода"), "скоростьклиентскогосоединения", dictS("normal", "обычная", "low", "низкая"), "кодвозвратадиалога", dictS("yes", "да", "no", "нет", "ok", "ок", "cancel", "отмена", "abort", "прервать", "retry", "повторить", "ignore", "пропустить", "timeout", "таймаут"), "режимдиалогавопрос", dictS("yesno", "данет", "yesnocancel", "данетотмена", "okcancel", "окотмена", "abortretryignore", "прерватьповторитьпропустить", "retrycancel", "повторитьотмена"), "режимзапускаклиентскогоприложения", dictS("auto", "авто", "managedapplication", "управляемоеприложение", "ordinaryapplication", "обычноеприложение"))

// SysenumFull – _SYSENUM_FULL.
var SysenumFull = dictS("видсравнения", "видсравнениякомпоновкиданных", "типгруппы", "типгруппыэлементовотборакомпоновкиданных", "режимотображения", "режимотображенияэлементанастройкикомпоновкиданных", "режимотображениянастроек", "режимотображениянастроеккомпоновкиданных", "типпримененияотбора", "типпримененияотборакомпоновкиданных", "обходрезультата", "обходрезультатазапроса")

// SysenumTypes – _SYSENUM_TYPES.
var SysenumTypes = map[string]bool{"режимзаписидокумента": true, "режимпроведениядокумента": true}

// TableTypes – _TABLE_TYPES.
var TableTypes = map[string]bool{"cfg:DynamicList": true, "v8:ValueTable": true, "v8:ValueTree": true}

// TdQuals – _TD_QUALS.
var TdQuals = dictS("квалификаторычисла", "numq", "numberqualifiers", "numq", "квалификаторыстроки", "strq", "stringqualifiers", "strq", "квалификаторыдаты", "dateq", "datequalifiers", "dateq")

// Teens – _TEENS.
var Teens = []string{"десять", "одиннадцать", "двенадцать", "тринадцать", "четырнадцать", "пятнадцать", "шестнадцать", "семнадцать", "восемнадцать", "девятнадцать"}

// TempStorage – _TEMP_STORAGE.
var TempStorage = dictS("поместитьвовременноехранилище", "put", "puttotempstorage", "put", "получитьизвременногохранилища", "get", "getfromtempstorage", "get", "этоадресвременногохранилища", "is", "istempstorageurl", "is", "удалитьизвременногохранилища", "del", "deletefromtempstorage", "del")

// Tens – _TENS.
var Tens = []string{"_", "_", "двадцать", "тридцать", "сорок", "пятьдесят", "шестьдесят", "семьдесят", "восемьдесят", "девяносто"}

// TmpPrefix – _TMP_PREFIX.
const TmpPrefix = "e1cib/tempstorage/"

// TypeAliases – _TYPE_ALIASES.
var TypeAliases = dictS("boolean", "булево", "string", "строка", "number", "число", "date", "дата", "documentwritemode", "режимзаписидокумента", "documentpostingmode", "режимпроведениядокумента", "undefined", "неопределено", "structure", "структура", "fixedstructure", "фиксированнаяструктура", "array", "массив", "fixedarray", "фиксированныймассив", "map", "соответствие", "fixedmap", "фиксированноесоответствие", "formgroup", "группаформы", "formfield", "полеформы", "formtable", "таблицаформы", "formbutton", "кнопкаформы", "formdecoration", "декорацияформы", "datacompositionfilteritem", "элементотборакомпоновкиданных", "datacompositionfilteritemgroup", "группаэлементовотборакомпоновкиданных", "datacompositionfield", "полекомпоновкиданных", "valuelist", "списокзначений", "valuetable", "таблицазначений", "datacompositionfilter", "отборкомпоновкиданных", "typedescription", "описаниетипов", "uuid", "уникальныйидентификатор", "commonmodule", "общиймодуль", "valuetree", "деревозначений", "valuetreerow", "строкадеревазначений", "valuetreerowcollection", "коллекциястрокдеревазначений", "formdatatree", "данныеформыдерево", "formdatatreeitem", "данныеформыэлементдерева", "formdatatreeitemcollection", "данныеформыколлекцияэлементовдерева", "clientapplicationform", "формаклиентскогоприложения", "управляемаяформа", "формаклиентскогоприложения", "managedform", "формаклиентскогоприложения", "catalogref", "справочникссылка", "documentref", "документссылка", "enumref", "перечислениессылка", "chartofcharacteristictypesref", "планвидовхарактеристикссылка", "chartofaccountsref", "плансчетовссылка", "chartofcalculationtypesref", "планвидоврасчетассылка", "businessprocessref", "бизнеспроцессссылка", "taskref", "задачассылка", "exchangeplanref", "планобменассылка", "chartofcharacteristictypesmanager", "планвидовхарактеристикменеджер", "businessprocessmanager", "бизнеспроцессменеджер", "informationregistermanager", "регистрсведенийменеджер", "enummanager", "перечислениеменеджер", "accumulationregistermanager", "регистрнакопленияменеджер", "chartofaccountsmanager", "плансчетовменеджер", "taskmanager", "задачаменеджер", "documentjournalmanager", "журналдокументовменеджер", "catalogmanager", "справочникменеджер", "exchangeplanmanager", "планобменаменеджер", "accountingregistermanager", "регистрбухгалтериименеджер", "reportmanager", "отчетменеджер", "chartofcalculationtypesmanager", "планвидоврасчетаменеджер", "dataprocessormanager", "обработкаменеджер", "calculationregistermanager", "регистррасчетаменеджер", "documentmanager", "документменеджер")

// UsName – _US_NAME.
const UsName = "КомпоновщикНастроекПользовательскиеНастройки"

// Views – _VIEWS.
var Views = dictS("auto", "авто", "quick", "быстрыйдоступ", "normal", "обычный", "inaccessible", "недоступный")

// XmlEnum – _XML_ENUM.
var XmlEnum = dictS("Usual", "обычное", "Collapsible", "свертываемое", "PopUp", "всплывающее", "Vertical", "вертикальная", "Horizontal", "горизонтальная", "HorizontalIfPossible", "горизонтальнаяесливозможно", "AlwaysHorizontal", "горизонтальнаявсегда", "None", "нет", "WeakSeparation", "слабоевыделение", "NormalSeparation", "обычноевыделение", "StrongSeparation", "сильноевыделение", "Line", "линия", "Margin", "отступ", "Left", "лево", "Right", "право", "Top", "верх", "Bottom", "низ", "Auto", "авто")

// XmlRef – _XML_REF.
var XmlRef = dictS("CatalogRef", "справочникссылка", "DocumentRef", "документссылка", "EnumRef", "перечислениессылка", "ChartOfCharacteristicTypesRef", "планвидовхарактеристикссылка", "ChartOfAccountsRef", "плансчетовссылка", "ChartOfCalculationTypesRef", "планвидоврасчетассылка", "BusinessProcessRef", "бизнеспроцессссылка", "TaskRef", "задачассылка", "ExchangePlanRef", "планобменассылка")

// XmlTd – _XML_TD.
var XmlTd = dictS("xs:decimal", "число", "xs:string", "строка", "xs:boolean", "булево", "xs:dateTime", "дата", "v8:StandardPeriod", "стандартныйпериод", "v8:StandardBeginningDate", "стандартнаядатаначала", "v8:ValueListType", "списокзначений", "v8:UUID", "уникальныйидентификатор")

// Xsi – _XSI.
const Xsi = "{http://www.w3.org/2001/XMLSchema-instance}type"
