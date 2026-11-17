// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Отчёт на данных базы клиента (только Go, base.Ext; список – conform/EXT.md): POST /api/flow/compose с want: "request"
// – запрос данных базы отчёта (data_request, target.kind report) за период аналитика и параметры отчёта для панели
// (params, О10); с base_data – лента «Сформировать» на записях из базы клиента (records): итог ядра и лента не берутся
// из кеша и не кладутся в него (ни на диск – он общий для всех тенантов конфигурации, ни в память процесса), подпись
// base_label; set.fo – опции профиля компании и прочитанные из базы, лента – на них (О7); settings – и параметры
// схемы без пользовательской настройки варианта, и отбор варианта по полю (О10); тексты ошибок – без данных базы.
package service

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/viz"
)

// reportExt – want и base_data тела /api/flow/compose: запрос данных или лист на данных базы; период (hasPeriod –
// задан), отбор аналитика (как в теле: проверяет viz.ReportRequest), когда прочитано (at); opts – all_options и
// base_data.keys (запрос: О6, О7).
type reportExt struct {
	request, baseData bool
	period            viz.ReportPeriod
	hasPeriod         bool
	filter            any
	at                string
	opts              meta.ReqOpts
}

// reportExtOf – want и base_data тела; без base.Ext или без них – nil (ответ прежний). Открытый экземпляр и «Заполнить
// примером» данных базы не берут. Тексты ошибок – без значений base_data.
func (s *Server) reportExtOf(body any, fill bool) *reportExt {
	if !base.Ext {
		return nil
	}
	want, bd := get(body, "want"), get(body, "base_data")
	if want == nil && bd == nil {
		return nil
	}
	if s.Only != "" {
		py.Throw("ValueError", "данные базы клиента – только в приложении 1Yes, на открытой странице их нет")
	}
	if fill {
		py.Throw("ValueError", "«Заполнить примером» – на данных примера, не базы клиента")
	}
	x := &reportExt{}
	if want != nil {
		if w, _ := want.(string); w != "request" {
			py.Throw("ValueError", "want – только request")
		}
		x.request = true
	}
	if bd != nil {
		o, ok := bd.(canon.Obj)
		if !ok {
			py.Throw("ValueError", "base_data – объект JSON")
		}
		p, has, err := viz.ReportPeriodOf(get(o, "period"))
		throw(err)
		x.period, x.hasPeriod, x.filter = p, has, get(o, "filter")
		x.at, _ = get(o, "at").(string)
		x.baseData = !x.request && truthy(o)
	}
	x.opts = meta.ReqOptsOf(get(body, "all_options"), get(orObj(bd), "keys"))
	if x.request && !x.hasPeriod {
		py.Throw("ValueError", "запрос данных отчёта – за период: base_data.period {from, to}")
	}
	if !x.request && !x.baseData {
		return nil
	}
	return x
}

// composeSetOf – set тела /api/flow/compose (сверх оракула, О7): {fo: {опция: да/нет}} – опции профиля компании и
// прочитанные из базы, лента – на них; без base.Ext, без set или с пустым fo – nil (ответ прежний). Тексты ошибок – без
// значений.
func composeSetOf(body any) canon.Obj {
	set := get(body, "set")
	if !base.Ext || set == nil {
		return nil
	}
	o, ok := set.(canon.Obj)
	if !ok {
		py.Throw("ValueError", "set – объект JSON {fo: {опция: да/нет}}")
	}
	var out canon.Obj
	for _, kv := range o {
		if kv.K != "fo" {
			py.Throw("ValueError", "set у отчёта – только fo: {опция: да/нет}")
		}
		fo, ok := kv.V.(canon.Obj)
		if !ok {
			py.Throw("ValueError", "set.fo – объект JSON {опция: да/нет}")
		}
		for _, f := range fo {
			b, ok := f.V.(bool)
			if !ok || py.Strip(f.K) == "" {
				py.Throw("ValueError", "set.fo – {опция: да/нет}: имя опции и true или false")
			}
			out = setObj(out, py.Strip(f.K), b)
		}
	}
	return out
}

// label – подпись листа: за период аналитика, иначе – на дату чтения.
func (x *reportExt) label() string {
	if x.hasPeriod {
		return viz.ReportLabel(x.period)
	}
	return forms.BaseLabel(x.at)
}

// composeExt – want: "request" – {data_request, params}; base_data – лента на records без кеша и с base_label: ошибка
// сборки – тем же видом, текст скрыт (в нём могут быть значения записей). fo – set.fo тела. Под work у вызывающего.
func (s *Server) composeExt(repo *source.Repo, ref string, records, date, settings, opened any, x *reportExt,
	fo canon.Obj) any {
	if x.request {
		return s.reportRequest(repo, ref, date, x)
	}
	defer s.withFlowExt(&flowExt{baseData: true})()
	var out viz.D
	if err := catch(func() { out, _ = s.composeLayerFo(repo, ref, records, date, settings, opened, fo) }); err != nil {
		t, _ := errText(err)
		py.Throw(t, "лист на данных базы не собран – текст ошибки скрыт: в нём могут быть данные базы")
	}
	out = out.Copy()
	out.Set("base_label", x.label())
	return out
}

// reportRequest – запрос данных базы отчёта ref и параметры для панели: по ленте на пустой базе (не по данным страницы
// – records, settings, opened и set тела не смотрятся), за период и с отбором base_data; опции, которые меняют лист, –
// прочитанные кодом отчёта при «Сформировать» и развилки ленты. Лента пустой базы данных тенанта не несёт – кеш как
// обычно.
func (s *Server) reportRequest(repo *source.Repo, ref string, date any, x *reportExt) any {
	layer, read := s.composeLayerFo(repo, ref, nil, date, nil, nil, nil)
	sdate := pyDate(date)
	if sdate == "" || reSDate.FullMatch(sdate) == nil {
		sdate = s.sessionDate()
	}
	_, name, _ := strings.Cut(ref, ".")
	dr, params, err := viz.ReportRequest(repo, name, viz.Get(layer, "diagram"), sdate, x.period, x.filter, read, x.opts)
	throw(err)
	return vd("data_request", dr, "params", params)
}

// extReportSettings – ввод панели 1Yes (settings) сверх оракула (О10): по имени – и параметр данных схемы без
// пользовательской настройки варианта (как «Отображать ПР и ВР» ERP), и элемент отбора варианта по полю (верхнего
// уровня, с пользовательской настройкой); у параметра с доступными значениями – и представление значения (как в params
// запроса); ссылка «Вид.Объект №N» – запись базы примера (у пользовательской настройки – тоже: её значение по
// идентификатору ссылку примера не находит). → settings для userSettings (порт) и данные сверх оракула
// {«Параметр:<Имя>» | «Отбор:<Поле>»: значение} (rt/ext_report_params.go). Ничего такого нет – settings как есть.
func extReportSettings(schema *dcs.Schema, settings any) (any, canon.Obj) {
	in, ok := settings.(canon.Obj)
	if schema == nil || !ok || len(in) == 0 {
		return settings, nil
	}
	var params []*base.Setting
	var filter *base.Setting
	if v := schema.Variant(nil); v != nil {
		st := dcs.ParseSettings(v.Settings, schema)
		params, filter = st.Params, st.Filter
	}
	user := func(k string) *base.Setting { // параметр варианта с пользовательской настройкой – по идентификатору или имени
		for _, p := range params {
			if p.ID != "" && (py.Lower(p.ID) == py.Lower(k) || py.Lower(p.Name) == py.Lower(k)) {
				return p
			}
		}
		return nil
	}
	fitem := func(k string) *base.Setting {
		if filter == nil {
			return nil
		}
		for _, it := range filter.Items {
			if it.Kind == "fitem" && it.ID != "" && py.Lower(it.Left) == py.Lower(k) {
				return it
			}
		}
		return nil
	}
	typedRef := func(v any) bool {
		s, ok := v.(string)
		return ok && reTypedRef.FullMatch(py.Strip(s)) != nil
	}
	port, ext := canon.Obj{}, canon.Obj{}
	changed := false
	for _, kv := range in {
		up := user(kv.K)
		name := kv.K
		if up != nil {
			name = up.Name
		}
		sp, _ := schema.Params.Get(py.Lower(name))
		v := kv.V
		if sp != nil {
			if a, ok := availOf(sp, v); ok {
				v, changed = a, true
			}
		}
		switch {
		case up != nil && !typedRef(v):
			port = setObj(port, kv.K, v)
		case sp != nil && !(len(sp.Types) == 1 && sp.Types[0] == "v8:StandardPeriod"):
			ext = setObj(ext, "Параметр:"+sp.Name, v)
			changed = true
		case fitem(kv.K) != nil:
			ext = setObj(ext, "Отбор:"+fitem(kv.K).Left, v)
			changed = true
		default:
			port = setObj(port, kv.K, v) // как у порта: чего нет в варианте – не настройка
		}
	}
	if !changed {
		return settings, nil
	}
	return port, ext
}

// reTypedRef – ссылка на запись базы примера «Вид.Объект №N» (как ответ мастера: rt smpAnsTypedRe).
var reTypedRef = pyre.MustCompile(`\w+\.\w+\s*№\s*\d+`, 0)

// availOf – значение доступного значения параметра p по его представлению v (строка, без учёта регистра) – текстом
// значения, как в XML схемы; не представление – ok=false.
func availOf(p *dcs.Param, v any) (string, bool) {
	s, isS := v.(string)
	if !isS {
		return "", false
	}
	for _, a := range p.Avail {
		if pres, ok := a.Pres.(string); ok && a.V != nil && py.Lower(py.Strip(pres)) == py.Lower(py.Strip(s)) {
			return py.Strip(a.V.Text), true
		}
	}
	return "", false
}
