// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/config.py
//
// Package config – настройки исполнения из окружения: где данные и кеши, адреса инструментов продукта, сколько
// процессов. Значения читаются один раз при запуске (как импорт модуля Python); пустая переменная – как не заданная.
//
//	ENGINE_HOME           корень данных: кеш исходников (src/), лаборатория (lab/), кадры сверки (shots/);
//	                      по умолчанию ~/.cache/engine, на сервере – /var/lib/engine
//	ENGINE_TEMPLATIZE_URL, ENGINE_DISTRIBUTOR_URL, ENGINE_GATEWAY_URL – инструменты продукта, по умолчанию контур TEST
//	                      (старые имена FORMS_* тоже читаются)
//	ENGINE_FONT_DIR       каталог шрифтов мер текста и картинок; по умолчанию – шрифты macOS
//	ENGINE_WORKERS        сколько переворотов значений мастер проверяет за раз в каждой группе (нет – 7)
//	ENGINE_PROCS          дочерних процессов за раз; нет – ядра машины минус одно
//	OPENROUTER_API_KEY    ключ OpenRouter; нет – краткий режим 1Yes.Flow не считается
//	ENGINE_OPENROUTER_URL, ENGINE_OPENROUTER_PROXY – адрес OpenRouter и SOCKS-прокси до него
//	ENGINE_FLOW_MODEL, ENGINE_FLOW_EFFORT, ENGINE_CELL_MODEL, ENGINE_CELL_EFFORT, ENGINE_SUGGEST_EFFORT – модели и
//	                      уровни рассуждения
package config

import (
	"os"
	"os/user"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// Пути – str(Path(...).expanduser()) Python; "" у ключа и прокси – None.
var (
	Home, SrcCache, Lab, Shots, FontDir       string
	TemplatizeURL, DistributorURL, GatewayURL string
	Workers, Procs                            *int // nil – None
	OpenRouterKey, OpenRouterURL              string
	OpenRouterProxy                           string
	FlowModel, FlowEffort, CellModel          string
	CellEffort, SuggestEffort                 string
)

func init() {
	if err := Load(os.LookupEnv); err != nil {
		panic(err) // как исключение при импорте engine.config
	}
}

// Load – прочитать настройки из окружения lookup (os.LookupEnv; тесты – своё). Ошибка – то, чем упал бы импорт
// модуля Python (ValueError у числа, RuntimeError у «~имя» без такого пользователя).
func Load(lookup func(string) (string, bool)) (err error) {
	env := func(def string, names ...string) string {
		for _, n := range names {
			if v, ok := lookup(n); ok && v != "" {
				return v
			}
		}
		return def
	}
	path := func(s string) string {
		if err != nil {
			return ""
		}
		var p string
		p, err = expandUser(normPath(s), lookup)
		return p
	}
	num := func(name string) *int {
		v := env("", name)
		if v == "" || err != nil {
			return nil
		}
		n, e := py.ParseInt(v)
		if e != nil {
			err = e
			return nil
		}
		if !n.IsInt64() || int64(int(n.Int64())) != n.Int64() {
			err = py.Raise("OverflowError", "Python int too large to convert to C ssize_t")
			return nil
		}
		i := int(n.Int64())
		return &i
	}
	home, herr := homeDir(lookup)
	if herr != nil {
		return herr
	}
	Home = path(env(join(normPath(home), ".cache/engine"), "ENGINE_HOME"))
	SrcCache = path(env(join(Home, "src"), "ENGINE_SRC_CACHE"))
	Lab = path(env(join(Home, "lab"), "ENGINE_LAB"))
	Shots = path(env(join(Home, "shots"), "ENGINE_SHOTS"))
	FontDir = path(env("/System/Library/Fonts/Supplemental", "ENGINE_FONT_DIR"))
	TemplatizeURL = strings.TrimRight(env("http://localhost:8000/template", "ENGINE_TEMPLATIZE_URL",
		"FORMS_TEMPLATIZE_URL"), "/")
	DistributorURL = strings.TrimRight(env("http://localhost:8000/bsl-code-distributor", "ENGINE_DISTRIBUTOR_URL",
		"FORMS_DISTRIBUTOR_URL"), "/")
	GatewayURL = strings.TrimRight(env("http://localhost:8001", "ENGINE_GATEWAY_URL", "FORMS_GATEWAY_URL"), "/")
	Workers = num("ENGINE_WORKERS")
	Procs = num("ENGINE_PROCS")
	OpenRouterKey = env("", "OPENROUTER_API_KEY")
	OpenRouterURL = strings.TrimRight(env("https://openrouter.ai/api/v1", "ENGINE_OPENROUTER_URL"), "/")
	OpenRouterProxy = env("", "ENGINE_OPENROUTER_PROXY")
	FlowModel = env("openai/gpt-6-luna", "ENGINE_FLOW_MODEL")
	FlowEffort = env("low", "ENGINE_FLOW_EFFORT")
	CellModel = env(FlowModel, "ENGINE_CELL_MODEL")
	CellEffort = env("medium", "ENGINE_CELL_EFFORT") // low путал шаги и источник отбора (раунд 223)
	SuggestEffort = env("medium", "ENGINE_SUGGEST_EFFORT")
	return err
}

// homeDir – os.path.expanduser("~"): HOME (даже пустой), иначе домашний каталог пользователя процесса.
func homeDir(lookup func(string) (string, bool)) (string, error) {
	h, ok := lookup("HOME")
	if !ok {
		u, err := user.Current()
		if err != nil {
			return "~", nil
		}
		h = u.HomeDir
	}
	if h = strings.TrimRight(h, "/"); h == "" {
		return "/", nil
	}
	return h, nil
}

// normPath – str(PurePosixPath(s)): «//» в начале – свой корень (ровно два), лишние «/» и «.» убираются, «..» – нет.
func normPath(s string) string {
	root := ""
	switch {
	case strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "///"):
		root, s = "//", s[2:]
	case strings.HasPrefix(s, "/"):
		root, s = "/", s[1:]
	}
	var parts []string
	for _, p := range strings.Split(s, "/") {
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	out := root + strings.Join(parts, "/")
	if out == "" {
		return "."
	}
	return out
}

// join – Path(a) / b.
func join(a, b string) string {
	if strings.HasPrefix(b, "/") {
		return normPath(b)
	}
	a, b = normPath(a), normPath(b)
	switch {
	case a == ".":
		return b
	case b == ".":
		return a
	case a == "/" || a == "//":
		return a + b
	}
	return a + "/" + b
}

// expandUser – Path.expanduser() у нормализованного пути: «~» – домашний каталог, «~имя» – каталог пользователя;
// не определился – RuntimeError, как в Python.
func expandUser(p string, lookup func(string) (string, bool)) (string, error) {
	if !strings.HasPrefix(p, "~") {
		return p, nil
	}
	first, rest, _ := strings.Cut(p, "/")
	var home string
	if first == "~" {
		home, _ = homeDir(lookup)
	} else if u, err := user.Lookup(first[1:]); err == nil {
		if home = strings.TrimRight(u.HomeDir, "/"); home == "" {
			home = "/"
		}
	} else {
		home = first
	}
	if strings.HasPrefix(home, "~") {
		return "", py.Raise("RuntimeError", "Could not determine home directory.")
	}
	if rest == "" {
		return normPath(home), nil
	}
	return join(normPath(home), rest), nil
}
