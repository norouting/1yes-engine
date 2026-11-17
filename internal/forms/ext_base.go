// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Сборка мастера на данных базы клиента (только Go, base.Ext; список – conform/EXT.md): профиль тенанта с опциями
// и параметрами сеанса из базы (fo:, session:), отметка «из вашей базы» (origin base, base_label), прогон без записи
// кешей на диск и запрос данных базы (request – ext_data_request.go).
package forms

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// BaseData – данные базы клиента в теле сборки (base_data): когда и из какой базы прочитаны, ключи профиля, значения
// которых пришли из базы.
type BaseData struct {
	At, Infobase string
	Keys         []string
}

// BaseDataOf – base_data тела запроса ({"at", "infobase", "keys"}) | nil: нет или пусто.
func BaseDataOf(v any) *BaseData {
	d := asD(v)
	if d == nil || d.Len() == 0 {
		return nil
	}
	b := &BaseData{At: pyStr(or(get(d, "at"), "")), Infobase: pyStr(or(get(d, "infobase"), ""))}
	for _, k := range items(get(d, "keys")) {
		if s, ok := k.(string); ok {
			b.Keys = append(b.Keys, s)
		}
	}
	return b
}

// BuildOpts – сборка сверх оракула: данные базы клиента и запрос данных базы (request: true); AllOptions –
// all_options: true, в запросе – все функциональные опции конфигурации (О6; без request не смотрится).
type BuildOpts struct {
	Base       *BaseData
	Request    bool
	AllOptions bool
}

// ключи спецификации формы холста: опции из базы клиента (над templatize, под ответом) и параметры сеанса из профиля
// тенанта (наложение на прогон)
const (
	extBaseFoKey  = "ext_base_fo"
	extSessionKey = "ext_session"
)

// buildExt – состояние сборки сверх оракула: ключи профиля из базы, опции и параметры сеанса профиля, входы сборок
// для запроса данных.
type buildExt struct {
	opts    BuildOpts
	keys    map[string]bool
	baseFo  D       // имя опции → значение (из базы клиента)
	session D       // параметр сеанса → значение
	saved   D       // ключи профиля fo:, session:, которые сборка взяла не ответом
	infos   map[D]D // результат buildOnce → его входы (FormInputs) – из чего строится запрос данных
}

// extKey – ключ профиля сверх оракула: опция и параметр сеанса тенанта.
func extKey(k string) bool { return strings.HasPrefix(k, "fo:") || strings.HasPrefix(k, "session:") }

// BuildWith – Build с данными базы клиента: без них, без запроса и без ключей fo:/session: в профиле (и без base.Ext)
// – Build как есть, ответ прежний.
func BuildWith(repoName, baseRef, form string, answers D, cache *CanvasCache, profile D, sessionDate string,
	o BuildOpts) D {
	ext := base.Ext && (o.Base != nil || o.Request)
	if base.Ext && !ext {
		for k, v := range orD(profile).All() {
			if extKey(k) && v != nil {
				ext = true
				break
			}
		}
	}
	if !ext {
		return Build(repoName, baseRef, form, answers, cache, profile, sessionDate)
	}
	x := &buildExt{opts: o, keys: map[string]bool{}, baseFo: newD(), session: newD(), saved: newD(),
		infos: map[D]D{}}
	if o.Base != nil {
		for _, k := range o.Base.Keys {
			x.keys[k] = true
		}
	}
	res := buildCells(repoName, baseRef, form, answers, cache, profile, sessionDate, nil, x)
	if o.Request {
		res.Set("data_request", dataRequest(repoName, res, x))
	}
	if o.Base != nil {
		res.Set("base_label", BaseLabel(o.Base.At))
	}
	return res
}

// take – ключ профиля fo:/session: (только сборка сверх оракула): опция из базы – над templatize (источник «снимок
// инфобазы»), прочая опция профиля – как заданная на холсте (в ответы под ответом); параметр сеанса – наложением.
func (x *buildExt) take(k string, v any, prof D) {
	kind, name, _ := strings.Cut(k, ":")
	switch {
	case kind == "fo" && x.keys[k]:
		x.baseFo.Set(name, truthy(v))
		x.saved.Set(k, v)
	case kind == "fo":
		prof.Set(k, v)
	case kind == "session" && name != "":
		x.session.Set(name, v)
		x.saved.Set(k, v)
	}
}

// spec – входы сверх оракула в спецификацию формы холста.
func (x *buildExt) spec(f D) {
	if x.baseFo.Len() > 0 {
		f.Set(extBaseFoKey, dcopy(x.baseFo))
	}
	if x.session.Len() > 0 {
		f.Set(extSessionKey, dcopy(x.session))
	}
}

// origin – откуда значение вопроса сборки сверх оракула: ответ, база клиента, профиль, пример.
func (x *buildExt) origin(k string, own, prof D) string {
	inProfile := prof.Has(k) || x.saved.Has(k)
	switch {
	case own.Has(k):
		return "answer"
	case x.keys[k] && inProfile:
		return "base"
	case inProfile:
		return "profile"
	}
	return "example"
}

// BaseLabel – подпись данных базы: «по данным вашей базы на ДД.ММ.ГГГГ» (at – ISO или ДД.ММ.ГГГГ; без даты – без неё).
func BaseLabel(at string) string {
	s := py.Strip(at)
	d := ""
	switch {
	case len(s) >= 10 && s[4] == '-' && s[7] == '-' && py.IsDigitStr(s[:4]+s[5:7]+s[8:10]):
		d = s[8:10] + "." + s[5:7] + "." + s[:4]
	case len(s) >= 10 && s[2] == '.' && s[5] == '.' && py.IsDigitStr(s[:2]+s[3:5]+s[6:10]):
		d = s[:10]
	}
	if d == "" {
		return "по данным вашей базы"
	}
	return "по данным вашей базы на " + d
}

// extBaseFo – опции из базы клиента (f["ext_base_fo"]) поверх значений templatize: источник «снимок инфобазы» –
// подпись «как в вашей базе»; ответ мастера (опция холста) – над ними.
func extBaseFo(f, values, sources D) (D, D) {
	fo := asD(get(f, extBaseFoKey))
	if !base.Ext || fo == nil || fo.Len() == 0 {
		return values, sources
	}
	values, sources = merge(values, fo), dcopy(sources)
	for _, k := range fo.Keys() {
		sources.Set(k, "снимок инфобазы")
	}
	return values, sources
}

// sessionOf – допущения о сеансе прогона формы: профиль конфигурации (session_parameters distributor), поверх – параметры
// сеанса из профиля тенанта (f["ext_session"], base.Ext). Repo не меняется: он общий для тенантов конфигурации.
// Значение-ссылка из базы приходит представлением – параметр заполнен («заполнено» по типу), как в профиле
// конфигурации.
func sessionOf(repo *source.Repo, f D) *py.Dict[string, any] {
	s := must(repo.SessionAssumptions())
	over := asD(get(f, extSessionKey))
	if !base.Ext || over == nil || over.Len() == 0 {
		return s
	}
	out := s.Copy()
	for k, v := range over.All() {
		cv := toCanon(v)
		if str, ok := cv.(string); ok && py.Strip(str) != "" {
			types, err := repo.SessionParameterTypes(k)
			if err != nil {
				types = nil // тип не прочитан: значение как есть
			}
			low := py.Lower(py.Strip(str))
			if low == "заполнено" || low == "filled" || len(types) > 0 && meta.TypeKind(types) == "ref" {
				ts := make([]any, len(types))
				for i, t := range types {
					ts[i] = t
				}
				cv = canon.O("\x00filled", ts)
			}
		}
		out.Set(k, cv)
	}
	return out
}

// extRunSig – отпечаток входов прогона сверх оракула (опции из базы, параметры сеанса тенанта) для ключей кешей
// процесса: без него прогон с наложением взял бы снимок прогона без наложения. "" – входов нет (ключи прежние).
func extRunSig(f D) string {
	if !base.Ext {
		return ""
	}
	fo, sess := orD(get(f, extBaseFoKey)), orD(get(f, extSessionKey))
	if fo.Len() == 0 && sess.Len() == 0 {
		return ""
	}
	h := sha1.Sum([]byte(ckey(fo, sess)))
	return "|ext:" + hex.EncodeToString(h[:])[:12]
}

// extCacheKeys – ключи спецификации формы сверх оракула, которые меняют сборку (ключ кеша холста).
func extCacheKeys(f, sub D) {
	if !base.Ext {
		return
	}
	for _, k := range []string{extBaseFoKey, extSessionKey} {
		if f.Has(k) {
			sub.Set(k, get(f, k))
		}
	}
}

// SuggestCachedWith – SuggestCached; с данными базы клиента (base.Ext) кеш на диске не читается – промах.
func SuggestCachedWith(repoName, baseRef, form string, answers D, o BuildOpts) D {
	if base.Ext && o.Base != nil {
		return newD("answers", newD(), "miss", true)
	}
	return SuggestCached(repoName, baseRef, form, answers)
}

// SuggestRunWith – SuggestRun; с данными базы клиента (base.Ext) – сборки с профилем тенанта и base_data, модель – как
// обычно, без кеша подбора и плана модели на диске: кеш коммита общий для тенантов конфигурации.
func SuggestRunWith(repoName, baseRef, form string, answers D, cache *CanvasCache, llm SuggestLLM, profile D,
	o BuildOpts) D {
	if !base.Ext || o.Base == nil {
		return SuggestRun(repoName, baseRef, form, answers, cache, llm)
	}
	t0 := time.Now()
	answers = dcopy(answers)
	bo := BuildOpts{Base: o.Base}
	res, _ := sgRun(CanvasRepo(repoName, false), answers, llm, func(a D) D {
		return BuildWith(repoName, baseRef, form, a, cache, profile, "", bo)
	}, false)
	return with(res, "took", sgTook(t0), "cached", false)
}
