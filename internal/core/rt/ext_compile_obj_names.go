// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

// extObjSpecs – имена платформы у модуля объекта, набора записей и менеджера по виду модуля и типу метаданных: свойства
// и методы его объекта (набора, менеджера) у платформы (русское и английское имя, нижний регистр) – синтакс-помощник
// 8.5.1.1343 (shcntx_ru.hbk), страницы «СправочникОбъект.<Имя справочника>» и т. п.; common – у объекта есть общие
// реквизиты конфигурации, predef – у менеджера предопределённые элементы. Объект плана счетов сверен с CheckConfig
// 8.3.27 (cprobe68, 68b, 68c – 01.11): без ПолучитьМакет, УстановитьНовыйКод, ПолныйКод, ПолноеНаименование и
// комментария версии истории данных – и при макете и истории данных; признаки учёта – свои имена (meta Flags).
// Константа – модуль менеджера значения (вид object) и менеджера, имена сверены с CheckConfig 8.3.27 (cprobe63 –
// 01.11); УстановитьКомментарийВерсииИсторииДанных 1С знает только при истории данных константы – берём (не судим), у
// справочника, документа, ПВХ, плана обмена, плана видов расчёта, задачи, бизнес-процесса и набора записей регистра
// сведений – не знает и при истории данных. Таблицы объектов, наборов записей и менеджеров плана обмена, плана видов
// расчёта, справочника, документа, ПВХ, регистров сведений и накопления, перечисления, обработки и отчёта сверены с
// CheckConfig 8.3.27 на объединении имён всех таблиц вида (cprobe69–70, 01.11), журнала документов и регистра
// бухгалтерии – cprobe71, задачи и регистра расчёта – cprobe72, бизнес-процесса – cprobe73.
var extObjSpecs = map[[2]string]extObjSpec{
	{"object", "Catalog"}: {common: true, predef: false,
		props: procWords(`версияданных dataversion владелец owner дополнительныесвойства additionalproperties записьисторииданных
		writedatahistory имяпредопределенныхданных predefineddataname код code наименование description
		обменданными dataexchange пометкаудаления deletionmark предопределенный predefined родитель parent ссылка
		ref этогруппа isfolder этотобъект thisobject`),
		calls: procWords(`заблокирован islocked заблокировать lock записать write заполнить fill метаданные metadata
		модифицированность modified полноенаименование fulldescr полныйкод fullcode получитьмакет gettemplate
		получитьссылкунового getnewobjectref получитьформу getform принадлежитэлементу belongstoitem
		проверитьзаполнение checkfilling прочитать read разблокировать unlock скопировать copy удалить delete
		уровень level установитьновыйкод
		setnewcode установитьпометкуудаления setdeletionmark установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "Document"}: {common: true, predef: false,
		props: procWords(`версияданных dataversion дата date движения registerrecords дополнительныесвойства additionalproperties
		записьисторииданных writedatahistory номер number обменданными dataexchange пометкаудаления deletionmark
		принадлежностьпоследовательностям belongingtosequences проведен posted ссылка ref этотобъект thisobject`),
		calls: procWords(`заблокирован islocked заблокировать lock записать write заполнить fill метаданные metadata
		модифицированность modified моментвремени pointintime получитьмакет gettemplate получитьссылкунового
		getnewobjectref получитьформу getform проверитьзаполнение checkfilling прочитать read разблокировать
		unlock скопировать copy удалить delete установитьвремя settime
		установитьновыйномер setnewnumber установитьпометкуудаления setdeletionmark
		установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "ChartOfCharacteristicTypes"}: {common: true, predef: false,
		props: procWords(`версияданных dataversion дополнительныесвойства additionalproperties записьисторииданных writedatahistory
		имяпредопределенныхданных predefineddataname код code наименование description обменданными dataexchange
		пометкаудаления deletionmark предопределенный predefined родитель parent ссылка ref типзначения valuetype
		этогруппа isfolder этотобъект thisobject`),
		calls: procWords(`заблокирован islocked заблокировать lock записать write заполнить fill метаданные metadata
		модифицированность modified полноенаименование fulldescr получитьссылкунового getnewobjectref
		получитьформу getform принадлежитэлементу belongstoitem проверитьзаполнение checkfilling прочитать read
		разблокировать unlock скопировать copy удалить delete уровень level
		установитьновыйкод setnewcode
		установитьпометкуудаления setdeletionmark установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "ChartOfAccounts"}: {common: true, predef: false,
		props: procWords(`версияданных dataversion вид type видысубконто extdimensiontypes дополнительныесвойства
		additionalproperties забалансовый offbalance записьисторииданных writedatahistory имяпредопределенныхданных
		predefineddataname код code наименование description обменданными dataexchange пометкаудаления deletionmark
		порядок order предопределенный predefined родитель parent ссылка ref этотобъект thisobject`),
		calls: procWords(`заблокирован islocked заблокировать lock записать write заполнить fill метаданные metadata
		модифицированность modified получитьпорядоккода getcodeorder получитьссылкунового getnewobjectref получитьформу
		getform принадлежитэлементу belongstoitem проверитьзаполнение checkfilling прочитать read разблокировать unlock
		скопировать copy удалить delete уровень level установитьпометкуудаления setdeletionmark установитьссылкунового
		setnewobjectref этоновый isnew`)},
	{"object", "ChartOfCalculationTypes"}: {common: true, predef: false,
		props: procWords(`базовыевидырасчета basecalculationtypes ведущиевидырасчета leadingcalculationtypes версияданных
		dataversion вытесняющиевидырасчета displacingcalculationtypes дополнительныесвойства additionalproperties
		записьисторииданных writedatahistory имяпредопределенныхданных predefineddataname код code наименование
		description обменданными dataexchange периоддействиябазовый actionperiodisbasic пометкаудаления
		deletionmark предопределенный predefined ссылка ref этотобъект thisobject`),
		calls: procWords(`заблокирован islocked заблокировать lock записать write заполнить fill метаданные metadata
		модифицированность modified получитьмакет gettemplate получитьссылкунового getnewobjectref получитьформу
		getform проверитьзаполнение checkfilling прочитать read разблокировать unlock скопировать copy удалить
		delete установитьпометкуудаления
		setdeletionmark установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "ExchangePlan"}: {common: true, predef: false,
		props: procWords(`версияданных dataversion датаобмена exchangedate дополнительныесвойства additionalproperties
		записьисторииданных writedatahistory код code наименование description номеротправленного sentno
		номерпринятого receivedno обменданными dataexchange пометкаудаления deletionmark ссылка ref этотобъект
		thisobject этотузел thisnode`),
		calls: procWords(`заблокирован islocked заблокировать lock записать write заполнить fill метаданные metadata
		модифицированность modified получитьмакет gettemplate получитьссылкунового getnewobjectref получитьформу
		getform проверитьзаполнение checkfilling прочитать read разблокировать unlock скопировать copy удалить
		delete установитьновыйкод setnewcode
		установитьпометкуудаления setdeletionmark установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "BusinessProcess"}: {common: true, predef: false,
		props: procWords(`ведущаязадача headtask версияданных dataversion дата date дополнительныесвойства additionalproperties
		завершен completed записьисторииданных writedatahistory номер number обменданными dataexchange
		пометкаудаления deletionmark ссылка ref стартован started этотобъект thisobject`),
		calls: procWords(`активироватьинтерактивно activateinteractively заблокирован islocked заблокировать lock записать write
		заполнить fill метаданные metadata модифицированность modified получитькартумаршрута getflowchart
		получитьмакет gettemplate получитьссылкунового getnewobjectref получитьформу getform проверитьзаполнение
		checkfilling прочитать read разблокировать unlock скопировать copy старт start удалить delete
		установитьвремя settime установитьновыйномер setnewnumber установитьпометкуудаления setdeletionmark
		установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "Task"}: {common: true, predef: false,
		props: procWords(`бизнеспроцесс businessprocess версияданных dataversion выполнена executed дата date дополнительныесвойства
		additionalproperties записьисторииданных writedatahistory наименование description номер number
		обменданными dataexchange пометкаудаления deletionmark ссылка ref точкамаршрута routepoint этотобъект
		thisobject`),
		calls: procWords(`активироватьинтерактивно activateinteractively выполнитьзадачу executetask выполнитьзадачуинтерактивно
		executetaskinteractively заблокирован islocked заблокировать lock записать write заполнить fill метаданные
		metadata модифицированность modified получитьмакет gettemplate получитьссылкунового getnewobjectref
		получитьформу getform проверитьвыполнение checkexecution проверитьзаполнение checkfilling прочитать read
		разблокировать unlock скопировать copy удалить delete установитьвремя settime установитьновыйномер setnewnumber
		установитьпометкуудаления setdeletionmark установитьссылкунового setnewobjectref этоновый isnew`)},
	{"object", "DataProcessor"}: {common: false, predef: false,
		props: procWords(`этотобъект thisobject`),
		calls: procWords(`метаданные metadata получитьмакет gettemplate получитьформу getform проверитьзаполнение checkfilling`)},
	{"object", "Report"}: {common: false, predef: false,
		props: procWords(`компоновщикнастроек settingscomposer схемакомпоновкиданных datacompositionschema этотобъект thisobject`),
		calls: procWords(`метаданные metadata получитьмакет gettemplate получитьформу getform получитьформунастроек getsettingsform
		проверитьзаполнение checkfilling скомпоноватьрезультат composeresult`)},
	{"recordset", "InformationRegister"}: {common: false, predef: false,
		props: procWords(`дополнительныесвойства additionalproperties записывать write записьисторииданных writedatahistory
		обменданными dataexchange отбор filter расширенныережимызамещения extendedreplacemode этотобъект
		thisobject`),
		calls: procWords(`вставить insert выбран selected выгрузить unload выгрузитьколонки unloadcolumns выгрузитьколонку
		unloadcolumn добавить add загрузить load загрузитьколонку loadcolumn записать write заполнить fill индекс
		indexof итог total количество count метаданные metadata модифицированность modified очистить clear
		получить get получитьформу getform проверитьзаполнение checkfilling прочитать read сдвинуть move удалить
		delete установитьактивность setactive`)},
	{"recordset", "AccumulationRegister"}: {common: false, predef: false,
		props: procWords(`блокироватьдляизменения lockforupdate дополнительныесвойства additionalproperties записывать write
		обменданными dataexchange отбор filter расширенныережимызамещения extendedreplacemode этотобъект
		thisobject`),
		calls: procWords(`вставить insert выбран selected выгрузить unload выгрузитьколонки unloadcolumns выгрузитьколонку
		unloadcolumn добавить add добавитьприход addreceipt добавитьрасход addexpense загрузить load
		загрузитьколонку loadcolumn записать write индекс indexof итог total количество count метаданные metadata
		модифицированность modified очистить clear получить get получитьформу getform проверитьзаполнение
		checkfilling прочитать read сдвинуть move удалить delete установитьактивность setactive`)},
	{"recordset", "AccountingRegister"}: {common: false, predef: false,
		props: procWords(`блокироватьдляизменения lockforupdate дополнительныесвойства additionalproperties записывать write
		обменданными dataexchange отбор filter этотобъект thisobject`),
		calls: procWords(`вставить insert выбран selected выгрузить unload выгрузитьколонки unloadcolumns выгрузитьколонку
		unloadcolumn добавить add добавитьдебет adddebit добавитькредит addcredit загрузить load загрузитьколонку
		loadcolumn записать write индекс indexof итог total количество count метаданные metadata
		модифицированность modified очистить clear получить get получитьформу getform проверитьзаполнение
		checkfilling прочитать read сдвинуть move удалить delete установитьактивность setactive`)},
	{"recordset", "CalculationRegister"}: {common: false, predef: false,
		props: procWords(`дополнительныесвойства additionalproperties записывать write обменданными dataexchange отбор filter
		этотобъект thisobject`),
		calls: procWords(`вставить insert выбран selected выгрузить unload выгрузитьколонки unloadcolumns выгрузитьколонку
		unloadcolumn добавить add загрузить load загрузитьколонку loadcolumn записать write индекс indexof итог
		total количество count метаданные metadata модифицированность modified очистить clear получить get
		получитьдополнение getaddition получитьфактическийпериоддействия getadjustedeffectiveperiod получитьформу
		getform проверитьзаполнение checkfilling прочитать read сдвинуть move удалить delete установитьактивность
		setactive`)},
	{"manager", "Catalog"}: {common: false, predef: true,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьиерархически selecthierarchically выбратьпоссылкам selectbyrefs найтипокоду
		findbycode найтипонаименованию findbydescription найтипореквизиту findbyattribute получитьданныевыбора
		getchoicedata получитьинициализациюпредопределенныхданных getpredefineddatainitialization получитьмакет
		gettemplate получитьобновлениепредопределенныхданных getpredefineddataupdate получитьссылку getref
		получитьформу getform получитьформувыбора getchoiceform получитьформувыборагруппы getfolderchoiceform
		получитьформуновогоэлемента getnewitemform получитьформуновойгруппы getnewfolderform получитьформусписка
		getlistform пустаяссылка emptyref создатьгруппу createfolder создатьэлемент createitem
		установитьинициализациюпредопределенныхданных setpredefineddatainitialization
		установитьобновлениепредопределенныхданных setpredefineddataupdate
		получитьимяпредопределенного getpredefineditemname`)},
	{"manager", "Document"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьпоссылкам selectbyrefs найтипономеру findbynumber найтипореквизиту findbyattribute
		получитьданныевыбора getchoicedata получитьмакет gettemplate получитьссылку getref получитьформу getform
		получитьформувыбора getchoiceform получитьформуновогодокумента getnewdocumentform получитьформусписка
		getlistform пустаяссылка emptyref создатьдокумент createdocument`)},
	{"manager", "Enum"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`индекс indexof количество count получить get получитьданныевыбора getchoicedata получитьмакет gettemplate
		получитьформу getform получитьформувыбора getchoiceform получитьформусписка getlistform пустаяссылка
		emptyref`)},
	{"manager", "InformationRegister"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьпорегистратору selectbyrecorder пересчитатьитоги recalctotals получить get
		получитьиспользованиеитогов gettotalsusing получитьмакет gettemplate получитьпервое getfirst
		получитьпоследнее getlast получитьформу getform получитьформуредактированиязаписи getrecordeditingform
		получитьформусписка getlistform пустойключ emptykey создатьключзаписи createrecordkey
		создатьменеджерзаписи createrecordmanager создатьнаборзаписей createrecordset срезпервых slicefirst
		срезпоследних slicelast установитьиспользованиеитогов settotalsusing`)},
	{"manager", "AccumulationRegister"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`агрегатызаполнены aggregatesisfilled выбрать select выбратьпорегистратору selectbyrecorder
		обновитьагрегаты updateaggregates обороты turnovers определитьоптимальныеагрегаты
		determineoptimalaggregates остатки balance очиститьагрегаты clearaggregates
		перестроитьиспользованиеагрегатов rebuildaggregatesusing пересчитатьитоги recalctotals
		пересчитатьитогизапериод recalctotalsforperiod пересчитатьтекущиеитоги recalcpresenttotals
		получитьагрегаты getaggregates получитьиспользованиеагрегатов getaggregatesusing
		получитьиспользованиеитогов gettotalsusing получитьиспользованиетекущихитогов getpresenttotalsusing
		получитьмакет gettemplate получитьмаксимальныйпериодрассчитанныхитогов getmaxtotalsperiod gettotalsperiod
		получитьминимальныйпериодрассчитанныхитогов getmintotalsperiod получитьрежимагрегатов getaggregatesmode
		получитьрежимразделенияитогов gettotalssplittingmode получитьформу getform получитьформусписка getlistform
		создатьключзаписи createrecordkey создатьнаборзаписей createrecordset установитьиспользованиеагрегатов
		setaggregatesusing установитьиспользованиеитогов settotalsusing установитьиспользованиетекущихитогов
		setpresenttotalsusing установитьмаксимальныйпериодрассчитанныхитогов setmaxtotalsperiod
		установитьминимальныйимаксимальныйпериодырассчитанныхитогов setminandmaxtotalsperiods
		установитьминимальныйпериодрассчитанныхитогов setmintotalsperiod установитьрежимагрегатов
		setaggregatesmode установитьрежимразделенияитогов settotalssplittingmode`)},
	{"manager", "AccountingRegister"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьпорегистратору selectbyrecorder обороты turnovers оборотыдткт drcrturnovers остатки
		balance пересчитатьитоги recalctotals пересчитатьитогизапериод recalctotalsforperiod
		пересчитатьтекущиеитоги recalcpresenttotals получитьиспользованиеитогов gettotalsusing
		получитьиспользованиетекущихитогов getpresenttotalsusing получитьмакет gettemplate
		получитьмаксимальныйпериодрассчитанныхитогов gettotalsperiod getmaxtotalsperiod
		получитьминимальныйпериодрассчитанныхитогов
		getmintotalsperiod получитьрежимразделенияитогов gettotalssplittingmode получитьформу getform
		получитьформусписка getlistform создатьключзаписи createrecordkey создатьнаборзаписей createrecordset
		установитьиспользованиеитогов settotalsusing установитьиспользованиетекущихитогов setpresenttotalsusing
		установитьмаксимальныйпериодрассчитанныхитогов setmaxtotalsperiod
		установитьминимальныйимаксимальныйпериодырассчитанныхитогов setminandmaxtotalsperiods
		установитьминимальныйпериодрассчитанныхитогов setmintotalsperiod установитьрежимразделенияитогов
		settotalssplittingmode`)},
	{"manager", "CalculationRegister"}: {common: false, predef: false,
		props: procWords(`перерасчеты recalculations`),
		calls: procWords(`выбрать select выбратьпорегистратору selectbyrecorder получитьбазу getbase получитьданныеграфика
		getscheduledata получитьмакет gettemplate получитьформу getform получитьформусписка getlistform
		создатьключзаписи createrecordkey создатьнаборзаписей createrecordset`)},
	{"manager", "ChartOfCharacteristicTypes"}: {common: false, predef: true,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьиерархически selecthierarchically выбратьпоссылкам selectbyrefs найтипокоду
		findbycode найтипонаименованию findbydescription найтипореквизиту findbyattribute получитьданныевыбора
		getchoicedata получитьинициализациюпредопределенныхданных getpredefineddatainitialization получитьмакет
		gettemplate получитьобновлениепредопределенныхданных getpredefineddataupdate получитьссылку getref
		получитьформу getform получитьформувыбора getchoiceform получитьформувыборагруппы getfolderchoiceform
		получитьформуновогоэлемента getnewitemform получитьформуновойгруппы getnewfolderform получитьформусписка
		getlistform пустаяссылка emptyref создатьгруппу createfolder создатьэлемент createitem
		установитьинициализациюпредопределенныхданных setpredefineddatainitialization
		установитьобновлениепредопределенныхданных setpredefineddataupdate
		получитьимяпредопределенного getpredefineditemname`)},
	{"manager", "ChartOfAccounts"}: {common: false, predef: true,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьиерархически selecthierarchically выбратьпоссылкам selectbyrefs найтипокоду
		findbycode найтипонаименованию findbydescription найтипореквизиту findbyattribute получитьданныевыбора
		getchoicedata получитьинициализациюпредопределенныхданных getpredefineddatainitialization получитьмакет
		gettemplate получитьобновлениепредопределенныхданных getpredefineddataupdate получитьссылку getref
		получитьформу getform получитьформувыбора getchoiceform получитьформуновогосчета getnewaccountform
		получитьформусписка getlistform пустаяссылка emptyref создатьсчет createaccount
		установитьинициализациюпредопределенныхданных setpredefineddatainitialization
		установитьобновлениепредопределенныхданных setpredefineddataupdate
		получитьимяпредопределенного getpredefineditemname`)},
	{"manager", "ChartOfCalculationTypes"}: {common: false, predef: true,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьпоссылкам selectbyrefs найтипокоду findbycode найтипонаименованию findbydescription
		найтипореквизиту findbyattribute получитьданныевыбора getchoicedata
		получитьинициализациюпредопределенныхданных getpredefineddatainitialization получитьмакет gettemplate
		получитьобновлениепредопределенныхданных getpredefineddataupdate получитьссылку getref получитьформу
		getform получитьформувыбора getchoiceform получитьформуновоговидарасчета
		получитьформусписка getlistform пустаяссылка emptyref создатьвидрасчета createcalculationtype
		установитьинициализациюпредопределенныхданных setpredefineddatainitialization
		установитьобновлениепредопределенныхданных setpredefineddataupdate
		получитьимяпредопределенного getpredefineditemname`)},
	{"manager", "ExchangePlan"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьпоссылкам selectbyrefs найтипокоду findbycode найтипонаименованию findbydescription
		найтипореквизиту findbyattribute получитьданныевыбора getchoicedata получитьмакет gettemplate
		получитьссылку getref получитьформу getform получитьформувыбора getchoiceform получитьформуновогоузла
		getnewnodeform получитьформусписка getlistform пустаяссылка emptyref создатьузел createnode этотузел
		thisnode`)},
	{"manager", "BusinessProcess"}: {common: false, predef: false,
		props: procWords(`точкимаршрута routepoints`),
		calls: procWords(`выбрать select выбратьпоссылкам selectbyrefs найтипономеру findbynumber найтипореквизиту findbyattribute
		получитьданныевыбора getchoicedata получитькартумаршрута getflowchart получитьмакет gettemplate
		получитьссылку getref получитьформу getform получитьформувыбора getchoiceform
		получитьформуновогобизнеспроцесса getnewbusinessprocessform получитьформусписка getlistform пустаяссылка
		emptyref пустаяссылканаточкумаршрута emptyroutepointref создатьбизнеспроцесс createbusinessprocess`)},
	{"manager", "Task"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`выбрать select выбратьпоссылкам selectbyrefs найтипонаименованию findbydescription найтипономеру
		findbynumber найтипореквизиту findbyattribute получитьданныевыбора getchoicedata получитьмакет gettemplate
		получитьссылку getref получитьформу getform получитьформувыбора getchoiceform получитьформуновойзадачи
		getnewtaskform получитьформусписка getlistform пустаяссылка emptyref создатьзадачу createtask`)},
	{"manager", "DataProcessor"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`получитьмакет gettemplate получитьформу getform создать create`)},
	{"manager", "Report"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`получитьмакет gettemplate получитьформу getform создать create`)},
	{"manager", "DocumentJournal"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`выбрать select получитьмакет gettemplate получитьформу getform`)},
	{"object", "Constant"}: {common: true, predef: false,
		props: procWords(`дополнительныесвойства additionalproperties записьисторииданных writedatahistory значение value
		обменданными dataexchange этотобъект thisobject`),
		calls: procWords(`записать write метаданные metadata проверитьзаполнение checkfilling прочитать read
		установитькомментарийверсииисторииданных setdatahistoryversioncomment`)},
	{"manager", "Constant"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`получить get создатьключзначения createvaluekey создатьменеджерзначения createvaluemanager
		установить set`)},
	// менеджеры критерия отбора и хранилища настроек (source.CheckDirs) – cprobe74: Найти критерия и Удалить,
	// ПолучитьСписок хранилища без объекта 1С не знает (Найти – встроенная функция)
	{"manager", "FilterCriterion"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`получитьформу getform`)},
	{"manager", "SettingsStorage"}: {common: false, predef: false,
		props: procWords(``),
		calls: procWords(`загрузить load получитьмакет gettemplate получитьописание getdescription получитьформу getform
		сохранить save установитьописание setdescription`)},
	// набор записей последовательности (source.CheckDirs) – cprobe76: без Записывать, Вставить, ВыгрузитьКолонку;
	// Регистратор – свой, у наборов регистров его нет (cprobe78)
	{"recordset", "Sequence"}: {common: false, predef: false,
		props: procWords(`дополнительныесвойства additionalproperties обменданными dataexchange отбор filter регистратор
		recorder этотобъект thisobject`),
		calls: procWords(`выгрузить unload выгрузитьколонки unloadcolumns добавить add загрузить load загрузитьколонку
		loadcolumn записать write индекс indexof количество count метаданные metadata модифицированность modified
		очистить clear получить get проверитьзаполнение checkfilling прочитать read удалить delete`)},
}
