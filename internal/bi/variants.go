// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/bi/variants.py
//
// Варианты отчёта так, как их видит пользователь 1С: какие включены и с каким описанием.
//
// Не механизм платформы, а соглашение библиотеки стандартных подсистем (Convention), на которой построены типовые
// конфигурации 1С: модуль менеджера отчёта в экспортной процедуре настраивает варианты схемы – отключает служебные
// (контекстные: открываются из карточки объекта с отбором по нему), прячет по умолчанию, задаёт описание. Библиотека
// строит таблицу настроек по всем отчётам базы, здесь – только для одного отчёта: те же колонки и значения по
// умолчанию, что у библиотеки. Процедуру менеджера и функции библиотеки, которые она зовёт, исполняет rt – настоящий
// код конфигурации.
//
// Нет процедуры (конфигурация без библиотеки, отчёт без настройки) или исполнение не дало ответа – варианты схемы как
// есть: неизвестно лучше неверного, а показать лишний вариант безопаснее, чем спрятать нужный.
package bi

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Convention – CONVENTION: процедура менеджера, модуль библиотеки, функция варианта, назначение для мобильного
// клиента (в форме отчёта веб-клиента его нет).
var Convention = struct{ Procedure, Library, Variant, Mobile string }{"НастроитьВариантыОтчета", "ВариантыОтчетов",
	"ОписаниеВарианта", "длясмартфонов"}

// varModule – _MODULE: служебный модуль таблицы настроек.
const varModule = "БИНастройкиВариантовОтчета"

// varColumns – _COLUMNS: колонки таблицы настроек библиотеки (ВариантыОтчетов.КоллекцияПредопределенныхВариантовОтчетов).
const varColumns = "Отчет,ОтчетПолноеИмя,Метаданные,ИспользуетСКД,КлючВарианта,ОписаниеПолучено,Включен," +
	"ВидимостьПоУмолчанию,ПоказыватьВПодменюВариантов,Наименование,Описание,Размещение,НастройкиДляПоиска," +
	"СистемнаяИнформация,Тип,ЭтоВариант,ФункциональныеОпции,ГруппироватьПоОтчету,КлючЗамеров," +
	"ОсновнойВариант,ФорматНастроекСКД,ОпределитьНастройкиФормы,Назначение,НайденВБазеДанных,ВариантИзБазы," +
	"ВариантРодитель"

// varText – _TEXT: служебный модуль – таблица настроек одного отчёта и доводка вариантов (ОписаниеВарианта копирует в
// вариант настройки отчета – Включен, ВидимостьПоУмолчанию; у основного варианта – описание отчёта).
var varText = `
Функция Настройки(ИмяОтчета, Ключи, Представления) Экспорт
	Настройки = Новый ТаблицаЗначений;
	Для Каждого Колонка Из СтрРазделить("` + varColumns + `", ",") Цикл
		Настройки.Колонки.Добавить(Колонка);
	КонецЦикла;
	МД = Метаданные.Отчеты[ИмяОтчета];
	Группировать = Ложь;
	Попытка
		Группировать = ` + Convention.Library + `.ГлобальныеНастройки().ВыводитьОтчетыВместоВариантов = Истина;
	Исключение
	КонецПопытки;
	Отчет = Настройки.Добавить();
	Отчет.Отчет = МД.ПолноеИмя();
	Отчет.ОтчетПолноеИмя = МД.ПолноеИмя();
	Отчет.Метаданные = МД;
	Отчет.Включен = Истина;
	Отчет.ВидимостьПоУмолчанию = Истина;
	Отчет.ПоказыватьВПодменюВариантов = Ложь;
	Отчет.Описание = МД.Пояснение;
	Отчет.Наименование = МД.Представление();
	Отчет.ОписаниеПолучено = Истина;
	Отчет.Тип = "Внутренний";
	Отчет.ГруппироватьПоОтчету = Группировать;
	Отчет.ИспользуетСКД = Истина;
	Отчет.ЭтоВариант = Ложь;
	Отчет.Размещение = Новый Соответствие;
	Отчет.ФункциональныеОпции = Новый Массив;
	Отчет.НастройкиДляПоиска = Новый Структура;
	Отчет.СистемнаяИнформация = Новый Структура;
	Отчет.ОсновнойВариант = "";
	СписокКлючей = СтрРазделить(Ключи, Символы.ПС);
	СписокПредставлений = СтрРазделить(Представления, Символы.ПС);
	Для Индекс = 0 По СписокКлючей.ВГраница() Цикл
		Вариант = Настройки.Добавить();
		Вариант.Отчет = Отчет.Отчет;
		Вариант.ОтчетПолноеИмя = Отчет.ОтчетПолноеИмя;
		Вариант.КлючВарианта = СписокКлючей[Индекс];
		Вариант.Наименование = СписокПредставлений[Индекс];
		Вариант.Тип = "Внутренний";
		Вариант.ЭтоВариант = Истина;
		Вариант.ОписаниеПолучено = Ложь;
		Вариант.Включен = Истина;
		Вариант.ВидимостьПоУмолчанию = Истина;
		Вариант.ПоказыватьВПодменюВариантов = Ложь;
		Вариант.Размещение = Новый Соответствие;
		Вариант.ФункциональныеОпции = Новый Массив;
		Вариант.НастройкиДляПоиска = Новый Структура;
		Вариант.СистемнаяИнформация = Новый Структура;
		Если Индекс = 0 Тогда
			Отчет.ОсновнойВариант = СписокКлючей[Индекс];
		КонецЕсли;
	КонецЦикла;
	Возврат Настройки;
КонецФункции

Процедура ДовестиВарианты(Настройки, Ключи) Экспорт
	Для Каждого Ключ Из СтрРазделить(Ключи, Символы.ПС) Цикл
		Попытка
			` + Convention.Library + `.` + Convention.Variant + `(Настройки, Настройки[0], Ключ);
		Исключение
		КонецПопытки;
	КонецЦикла;
КонецПроцедуры
`

const varEmptyForm = `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"/>`

// VariantRef – вариант схемы для Settings: ключ и заголовок схемы ("" – нет).
type VariantRef struct{ Name, Title string }

// VariantConf – настройки варианта: флаги – true, false или nil (не вычислен); строки – nil, если не строка.
type VariantConf struct {
	Enabled, Visible, Submenu any
	Title, Description        *string
	Purpose                   *string // назначение (имя значения) | nil – нет
}

type varKey struct{ repo, sha, name string }

// varCache – _CACHE: (репо, коммит, отчёт) → настройки | nil (успешные вычисления).
var varCache = struct {
	sync.Mutex
	m map[varKey]*py.Dict[string, *VariantConf]
}{m: map[varKey]*py.Dict[string, *VariantConf]{}}

// Settings – settings: Настройки вариантов отчёта по модулю менеджера: {ключ: настройки} для вариантов схемы
// (variants – в порядке схемы); nil – настроек нет (варианты схемы как есть).
func Settings(repo *source.Repo, name string, variants []VariantRef) (*py.Dict[string, *VariantConf], error) {
	key := varKey{repo.Name, repo.Sha, py.Lower(name)}
	varCache.Lock()
	got, ok := varCache.m[key]
	varCache.Unlock()
	if ok {
		return got, nil
	}
	if len(variants) > 0 {
		var err error
		if got, err = varCollect(repo, name, variants); err != nil {
			return nil, err
		}
	}
	varCache.Lock()
	varCache.m[key] = got
	varCache.Unlock()
	return got, nil
}

// varParamCount – _param_count: число параметров процедуры по заголовку: у библиотеки разных версий – (Настройки) или
// (Настройки, НастройкиОтчета).
func varParamCount(p *bsl.Proc) int {
	head, _, _ := strings.Cut(p.Text, ")")
	if i := strings.Index(head, "("); i >= 0 {
		head = head[i+1:]
	}
	n := 0
	for _, x := range strings.Split(head, ",") {
		if py.Strip(x) != "" {
			n++
		}
	}
	return max(1, n)
}

func varModuleTexts(ms []source.Module) []base.ModuleText {
	out := make([]base.ModuleText, len(ms))
	for i, x := range ms {
		out[i] = base.ModuleText{Origin: x.From, Text: x.Text}
	}
	return out
}

// varTruthy – bool(v) значения JSON.
func varTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int64:
		return x != 0
	case int:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}

// varCollect – _collect; исключение Python в исполнении – ошибка (как у card).
func varCollect(repo *source.Repo, name string, variants []VariantRef) (out *py.Dict[string, *VariantConf], err error) {
	proc := py.Lower(Convention.Procedure)
	texts, err := repo.ModuleTexts("manager", "Report", name)
	if err != nil {
		return nil, err
	}
	if len(texts) == 0 || !base.NewModuleCtx("manager", name, varModuleTexts(texts), "Report", false).Has(proc, true) {
		return nil, nil
	}
	loader := func(kind, t, mod string) []base.ModuleText {
		if kind == "common" && mod == varModule {
			return []base.ModuleText{{Origin: "конфигурация", Text: varText}}
		}
		ms, err := repo.ModuleTexts(kind, t, mod)
		if err != nil {
			formcode.Throw(err)
		}
		return varModuleTexts(ms)
	}
	xml, _, err := repo.ObjectXML("Report", name)
	if err != nil {
		return nil, err
	}
	m, err := meta.LoadMeta(xml)
	if err != nil {
		return nil, err
	}
	ext, err := repo.ObjectXMLExt("Report", name)
	if err != nil {
		return nil, err
	}
	if m, err = meta.MergeMeta(m, ext); err != nil {
		return nil, err
	}
	fov, err := repo.FOValues()
	if err != nil {
		return nil, err
	}
	// служебный модуль – в составе для исполнителя (копия каталога: каталог исходников общий)
	cat0, err := repo.Catalog()
	if err != nil {
		return nil, err
	}
	common := py.NewDict[string, string]()
	for k, v := range cat0.Common.All() {
		common.Set(k, v)
	}
	common.Set(py.Lower(varModule), varModule)
	cat := *cat0
	cat.Common = common
	session, err := repo.SessionAssumptions()
	if err != nil {
		return nil, err
	}
	if perr := base.CatchAny(func() {
		out = varRun(name, variants, m, fov, &cat, session, loader, proc,
			formcode.Fixer(meta.DefinedTypeFixer(repo.DefinedType)))
	}); perr != nil {
		return nil, perr
	}
	return out, nil
}

// varRun – исполнение таблицы настроек, процедуры менеджера и доводки вариантов → настройки | nil.
func varRun(name string, variants []VariantRef, m *meta.Meta, fov *source.FOValues, cat *source.Catalog,
	session *py.Dict[string, any], loader rt.Loader, proc string, fix func(*base.AttrType)) *py.Dict[string, *VariantConf] {
	sh := rt.NewShared()
	values := fov.Values
	e := rt.NewEngine(rt.Opts{Shared: sh, Form: sh.Rt.NewFormModel(varEmptyForm, "", fix), Meta: &rt.Meta{Meta: m},
		FoOn: func(o string) bool {
			v, ok := values.Get(o)
			return !ok || varTruthy(v)
		},
		EnumValues: func(string) [][2]string { return nil }, Loader: loader, Catalog: cat, Session: session})
	st := e.Initial()
	own, mgr := e.Module("common", "", varModule), e.Module("manager", "Report", name)
	if own == nil || mgr == nil {
		return nil
	}
	keys, titles := make([]string, len(variants)), make([]string, len(variants))
	for i, v := range variants {
		keys[i] = v.Name
		titles[i] = v.Title
		if titles[i] == "" {
			titles[i] = v.Name
		}
	}
	keyText := strings.Join(keys, "\n")
	table := e.Foreign(own, "настройки", make([]bsl.Expr, 3), st, []base.Value{name, keyText, strings.Join(titles, "\n")}, 0)
	vt, ok := table.(*base.Coll)
	if !ok || vt.Kind != "p:vt" {
		return nil
	}
	var report base.Value
	if rows := st.R(base.VtRows(vt, st)).L().V; len(rows) > 0 {
		report = rows[0]
	}
	params := 1
	if p, ok := mgr.Procs.Get(proc); ok {
		params = varParamCount(p)
	}
	vals := []base.Value{table, report}
	e.Foreign(mgr, proc, make([]bsl.Expr, params), st, vals[:min(params, len(vals))], 0)
	e.Foreign(own, "довестиварианты", make([]bsl.Expr, 2), st, []base.Value{table, keyText}, 0)
	out := py.NewDict[string, *VariantConf]()
	for _, row := range st.R(base.VtRows(vt, st)).L().V {
		d := st.R(row.(*base.Coll)).P()
		get := func(k string) base.Value {
			if x, ok := d.Get(k); ok {
				return x.V
			}
			return nil
		}
		key, isStr := get("ключварианта").(string)
		if get("этовариант") != true || !isStr {
			continue
		}
		flag := func(k string) any {
			if b, ok := get(k).(bool); ok {
				return b
			}
			return nil
		}
		c := &VariantConf{Enabled: flag("включен"), Visible: flag("видимостьпоумолчанию"),
			Submenu: flag("показыватьвподменювариантов")}
		if t, ok := get("наименование").(string); ok {
			c.Title = &t
		}
		if t, ok := get("описание").(string); ok {
			t = py.Strip(t)
			c.Description = &t
		}
		if p := get("назначение"); p != nil {
			s := varName(p)
			c.Purpose = &s
		}
		out.Set(key, c)
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}

// varName – str(getattr(purpose, "name", purpose)): имя значения (ссылка, системное перечисление) или строкой.
func varName(v base.Value) string {
	switch x := v.(type) {
	case *base.Ref:
		return x.Name
	case *base.SysVal:
		return x.Name
	case *base.Sp:
		return x.Name
	case *base.TypeV:
		return x.Name
	case string:
		return x
	}
	return "?" // другое – не имя назначения: с «длясмартфонов» не совпадёт
}

// Chosen – chosen: Вариант, который пользователь 1С может выбрать в форме отчёта: включён (или показан в подменю
// вариантов) и не для мобильного клиента. Настроек нет или флаг не вычислен – показываем.
func Chosen(c *VariantConf) bool {
	if c == nil {
		return true
	}
	if c.Purpose != nil && py.Lower(*c.Purpose) == Convention.Mobile {
		return false
	}
	return c.Enabled != false || c.Submenu == true
}
