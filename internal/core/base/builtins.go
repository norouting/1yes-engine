// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/base.py
package base

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

func arg0(v []Value) Value {
	if len(v) > 0 {
		return v[0]
	}
	return U
}

func arg0Nil(v []Value) Value {
	if len(v) > 0 {
		return v[0]
	}
	return nil
}

// dateFn – _date_fn: НачалоМесяца(Дата), КонецГода(Дата) ...: граница периода известной даты.
func dateFn(unit string, end bool) Builtin {
	return func(e Engine, v []Value, a []bsl.Expr, st *State) Value {
		if len(v) > 0 {
			if d, ok := v[0].(*Date); ok {
				return DateOf(Bound(unit, Pydt(d), end))
			}
		}
		return U
	}
}

// datePart – Год(Дата), Месяц(Дата) ...: int(s[a:b]).
func datePart(a, b int) Builtin {
	return func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 0 {
			if d, ok := v[0].(*Date); ok {
				n, err := py.ParseInt(py.Slice(d.S, a, b))
				if err != nil {
					panic(err)
				}
				return py.NormBig(n)
			}
		}
		return U
	}
}

// BlankString – _blank_string: ПустаяСтрока: Неопределено и NULL – Истина, Булево и число – Ложь, заполненная
// строка – Ложь; ссылка (пример мастера) – по её представлению; остальное – неизвестно.
func BlankString(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
	x := arg0(v)
	if x == nil || x == NULL {
		return true
	}
	switch y := x.(type) {
	case bool:
		return false
	case *Some:
		if y.Kind == "str" {
			return false
		}
	case string:
		return py.Strip(y) == ""
	case *Ref:
		if e.Track() {
			switch y.Kind {
			case "empty", "predef", "base", "enum", "sample":
				return y.Kind == "empty"
			}
		}
	}
	if IsNumber(x) {
		return false
	}
	return U
}

func strArgsFn(n int, f func(s []string) Value) Builtin {
	return func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		s := StrArgs(v, n)
		if s == nil {
			return U
		}
		return f(s)
	}
}

// Builtins – _BUILTINS: функции платформы по имени (рус. и англ., нижний регистр).
var Builtins = map[string]Builtin{}

func init() {
	add := func(names string, f Builtin) {
		for _, n := range strings.Fields(names) {
			Builtins[n] = f
		}
	}
	// ЗначениеЗаполнено: у Булево всегда Истина (синтакс-помощник 8.5.1) – в отличие от пустого значения типа
	add("значениезаполнено valueisfilled", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 0 {
			if sp, ok := v[0].(*Sp); ok && (sp.Kind == "tablex" || sp.Kind == "table" && e.Written()) {
				return U
			}
			if _, ok := v[0].(bool); ok {
				return true
			}
		}
		return e.Rt().Filled(arg0(v), st)
	})
	add("нстр nstr", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if s, ok := arg0(v).(string); ok {
			return Nstr(s)
		}
		return U
	})
	add("стрзаменить strreplace", strArgsFn(3, func(s []string) Value { return strings.ReplaceAll(s[0], s[1], s[2]) }))
	add("стршаблон strtemplate", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return StrTemplate(e, v) })
	add("строка string", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return e.ToStr(arg0Nil(v), st) })
	add("сокрлп trimall", S1(func(s string) Value { return py.Strip(s) }))
	add("сокрл triml", S1(func(s string) Value { return py.LStrip(s) }))
	add("сокрп trimr", S1(func(s string) Value { return py.RStrip(s) }))
	add("врег upper", S1(func(s string) Value { return py.Upper(s) }))
	add("нрег lower", S1(func(s string) Value { return py.Lower(s) }))
	add("трег title", S1(func(s string) Value { return py.Title(s) }))
	add("стрдлина strlen", S1(func(s string) Value { return int64(py.Len(s)) }))
	add("пустаястрока isblankstring", BlankString)
	add("лев left", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 1 {
			if s, ok := v[0].(string); ok && IsIntV(v[1]) {
				return py.Slice(s, 0, max(0, IntIdx(v[1])))
			}
		}
		return U
	})
	add("прав right", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 1 {
			if s, ok := v[0].(string); ok && IsIntV(v[1]) {
				if n := IntIdx(v[1]); n > 0 {
					return py.Slice(s, -n, py.Len(s))
				}
				return ""
			}
		}
		return U
	})
	add("сред mid", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) < 2 {
			return U
		}
		s, ok := v[0].(string)
		if !ok || !IsIntV(v[1]) || !Gt(v[1], int64(0)) {
			return U
		}
		noLen := len(v) < 3 || v[2] == nil
		if !noLen && !IsIntV(v[2]) {
			return U
		}
		a := IntIdx(v[1]) - 1
		if noLen {
			return py.Slice(s, a, py.Len(s))
		}
		return py.Slice(s, a, a+IntIdx(v[2]))
	})
	add("стрнайти strfind", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return StrFind(v) })
	// Найти(Строка, ПодстрокаПоиска) – устаревший предшественник СтрНайти
	add("найти find", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) == 2 {
			return StrFind(v)
		}
		return U
	})
	add("xmlстрока xmlstring", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if e.Rt().Mech.Platform || e.Track() {
			return XmlString(arg0(v))
		}
		return U
	})
	// регулярные выражения платформы (8.3.23): поиск, все вхождения, замена без подстановки групп; в примере мастера –
	// пока база примера «живая» (тексты запросов проведения ERP)
	add("стрнайтипорегулярномувыражению strfindbyregularexpression",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if rt := e.Rt(); rt.Mech.Platform || e.BaseLive() {
				return rt.RxFind(v)
			}
			return U
		})
	add("стрнайтивсепорегулярномувыражению strfindallbyregularexpression",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if rt := e.Rt(); rt.Mech.Platform || e.BaseLive() {
				return rt.RxFindAll(v)
			}
			return U
		})
	add("стрзаменитьпорегулярномувыражению strreplacebyregularexpression",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if e.Rt().Mech.Platform || e.BaseLive() {
				return RxReplace(v)
			}
			return U
		})
	add("стрначинаетсяс strstartswith", strArgsFn(2, func(s []string) Value { return strings.HasPrefix(s[0], s[1]) }))
	add("стрзаканчиваетсяна strendswith", strArgsFn(2, func(s []string) Value { return strings.HasSuffix(s[0], s[1]) }))
	// СтрСравнить: без учёта регистра, -1 / 0 / 1
	add("стрсравнить strcompare", strArgsFn(2, func(s []string) Value {
		a, b := py.Lower(s[0]), py.Lower(s[1])
		return int64(strings.Compare(a, b))
	}))
	add("стрразделить strsplit", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return e.Rt().Split(v) })
	add("стрчисловхождений stroccurrencecount", strArgsFn(2, func(s []string) Value {
		if s[1] == "" {
			return U
		}
		return int64(strings.Count(s[0], s[1]))
	}))
	add("стрсоединить strconcat", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.Rt().Concat(v, st)
	})
	// Число(Булево) – 1 / 0, как у платформы
	add("число number", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		x := arg0(v)
		if len(v) > 0 && Num(x) {
			return x
		}
		if b, ok := x.(bool); ok && len(v) > 0 {
			return IntOf(b)
		}
		if s, ok := x.(string); ok && Ext {
			if got, ok := extNumberStr(s); ok {
				return got // (base.Ext) строка в число: ext_number_str.go
			}
		}
		return U
	})
	add("булево boolean", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		x := arg0(v)
		if b, ok := x.(bool); ok && len(v) > 0 {
			return b
		}
		if len(v) > 0 && Num(x) {
			return !IsZero(x)
		}
		return U
	})
	add("макс max", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return MaxMin(true, v) })
	add("мин min", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return MaxMin(false, v) })
	add("цел int", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 0 && Num(v[0]) {
			return IntOf(v[0])
		}
		return U
	})
	add("окр round", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) == 0 || !Num(v[0]) {
			return U
		}
		var n Value = int64(0)
		if len(v) > 1 && IsIntV(v[1]) {
			n = v[1]
		}
		return Round(v[0], n)
	})
	add("числопрописью numberinwords", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return InWords(e, v) })
	add("строкасчислом stringwithnumber", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return WithNumber(e, v, st)
	})
	add("тип type", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if s, ok := arg0(v).(string); ok {
			return &TypeV{TypeName(s)}
		}
		return U
	})
	add("типзнч typeof", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return e.TypeOf(arg0(v), st) })
	// ПолучитьФункциональнуюОпциюФормы(Имя) – метод формы: значение опции – как у ПолучитьФункциональнуюОпцию
	add("получитьфункциональнуюопцию getfunctionaloption получитьфункциональнуюопциюинтерфейса "+
		"getinterfacefunctionaloption получитьфункциональнуюопциюформы getformfunctionaloption",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if fp, ok := e.(interface {
				FoParams(v []Value, st *State) Value
			}); Ext && ok && len(v) == 2 {
				return fp.FoParams(v, st) // (base.Ext) опция с параметрами по данным базы прогона: rt/ext_fo_params.go
			}
			return Fo(e, v)
		})
	add("праводоступа accessright", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return Access(e, v) })
	// сеанс сценария формы – интерактивный клиентский: имя приложения – одно из клиентских
	add("получитьтекущийсеансинформационнойбазы getcurrentinfobasesession",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			apps := make([]Value, len(ClientApps))
			for i, a := range ClientApps {
				apps[i] = a
			}
			return e.Rt().NewColl("p:ibsession", PropsOf("имяприложения", E("ИмяПриложения", &OneOf{apps})), 1, false)
		})
	add("рольдоступна isinrole", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return Role(e, v) })
	add("привилегированныйрежим privilegedmode", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.Right("привилегированныйрежим", "ПривилегированныйРежим()", U)
	})
	add("предопределенноезначение predefinedvalue", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if s, ok := arg0(v).(string); ok {
			return e.Predef(s)
		}
		return U
	})
	add("заполнитьзначениясвойств fillpropertyvalues", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.FillProps(v, st)
	})
	// основной реквизит формы как прикладной объект и обратно: те же данные объекта
	add("реквизитформывзначение formattributetovalue", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.FromFormAttr(arg0(v), st)
	})
	add("вычислить eval", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return e.Evaluate(arg0(v), st) })
	add("данныеформывзначение formdatatovalue", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 0 && Eq(v[0], &Sp{Kind: "obj"}) {
			return &Sp{Kind: "obj"}
		}
		return e.Rt().Empty("?")
	})
	add("значениевреквизитформы valuetoformattribute", func(e Engine, v []Value, a []bsl.Expr, st *State) Value {
		if len(v) > 1 {
			if s, ok := v[1].(string); ok {
				return e.ToFormAttr(v[0], s, st)
			}
		}
		return e.UnknownCall(a, st)
	})
	add("значениевданныеформы valuetoformdata", func(e Engine, v []Value, a []bsl.Expr, st *State) Value {
		if len(v) > 0 && Eq(v[0], &Sp{Kind: "obj"}) {
			return nil
		}
		return e.UnknownCall(a, st)
	})
	// дата сеанса – вход сценария (сверка – дата кадра, мастер – сегодня); не задана – неизвестна
	add("текущаядатасеанса currentsessiondate текущаядата currentdate",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if d, ok := e.SessionDate(); ok {
				return d
			}
			return U
		})
	// база примера с историей или проведением (base_live): один сеанс в часовом поясе UTC (часового пояса базы нет):
	// универсальное время – то же, миллисекунды – от даты сеанса (замеры длительности кода – постоянны); иначе
	// неизвестно
	add("текущаяуниверсальнаядата currentuniversaldate",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if d, ok := e.SessionDate(); ok && e.BaseLive() {
				return d
			}
			return U
		})
	add("универсальноевремя touniversaltime местноевремя tolocaltime",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if len(v) > 0 && e.BaseLive() {
				if _, ok := v[0].(*Date); ok {
					return v[0]
				}
			}
			return U
		})
	add("текущаяуниверсальнаядатавмиллисекундах currentuniversaldateinmilliseconds",
		func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
			if d, ok := e.SessionDate(); ok && e.BaseLive() {
				if dd, ok := d.(*Date); ok {
					return dateMs(dd)
				}
			}
			return U
		})
	// язык сеанса: в примере мастера – основной язык конфигурации; иначе неизвестен
	add("текущийязык currentlanguage", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if l := e.SampleLanguage(); e.Track() && l != "" {
			return &Sp{Kind: "meta", Name: "Language." + l}
		}
		return U
	})
	add("началодня begofday", dateFn("день", false))
	add("конецдня endofday", dateFn("день", true))
	add("началонедели begofweek", dateFn("неделя", false))
	add("конецнедели endofweek", dateFn("неделя", true))
	add("началомесяца begofmonth", dateFn("месяц", false))
	add("конецмесяца endofmonth", dateFn("месяц", true))
	add("началоквартала begofquarter", dateFn("квартал", false))
	add("конецквартала endofquarter", dateFn("квартал", true))
	add("началогода begofyear", dateFn("год", false))
	add("конецгода endofyear", dateFn("год", true))
	add("добавитьмесяц addmonth", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 1 {
			if d, ok := v[0].(*Date); ok && IsIntV(v[1]) {
				return DateOf(AddMonths(Pydt(d), IntIdx(v[1])))
			}
		}
		return U
	})
	add("представлениепериода periodpresentation", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return PeriodPres(v)
	})
	add("год year", datePart(0, 4))
	add("месяц month", datePart(4, 6))
	add("день day", datePart(6, 8))
	add("час hour", datePart(8, 10))
	add("минута minute", datePart(10, 12))
	add("секунда second", datePart(12, 14))
	// ДеньНедели: понедельник – 1, воскресенье – 7; ДеньГода: 1 января – 1
	add("деньнедели weekday", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 0 {
			if d, ok := v[0].(*Date); ok && d.S != EmptyDate.S {
				return int64(Pydt(d).Weekday() + 1)
			}
		}
		return U
	})
	add("деньгода dayofyear", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if len(v) > 0 {
			if d, ok := v[0].(*Date); ok && d.S != EmptyDate.S {
				return int64(Pydt(d).YearDay())
			}
		}
		return U
	})
	add("началочаса begofhour", dateFn("час", false))
	add("конецчаса endofhour", dateFn("час", true))
	add("началоминуты begofminute", dateFn("минута", false))
	add("конецминуты endofminute", dateFn("минута", true))
	add("дата date", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return DateCtor(e, v) })
	add("pow", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return PowFn(v) })
	// безопасный режим: сеанс тонкого клиента – без него; код включает его до выхода из своей процедуры
	add("безопасныйрежим safemode", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return e.SafeMode(st) })
	add("установитьбезопасныйрежим setsafemode", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.SetSafeMode(arg0(v), st)
	})
	// сообщения, которые код отправил и пользователь ещё не получил: не отправлял – их нет
	add("получитьсообщенияпользователю getusermessages", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		if !e.Messages() {
			return e.Rt().NewColl("farray", &List{[]Value{}}, 0, false)
		}
		return U
	})
	// монопольный режим: сеанс тонкого клиента – без него, пока код не поставил УстановитьМонопольныйРежим
	add("монопольныйрежим exclusivemode", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.ExclusiveMode(st)
	})
	add("установитьмонопольныйрежим setexclusivemode", func(e Engine, v []Value, _ []bsl.Expr, st *State) Value {
		return e.SetExclusiveMode(arg0(v), st)
	})
	for names, key := range SessionFnNames.All() {
		k := key
		add(py.Lower(names), func(e Engine, v []Value, _ []bsl.Expr, st *State) Value { return e.SessionFn(k) })
	}
}
