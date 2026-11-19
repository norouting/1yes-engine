// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт – нет (только Go): ручки /cfg/form и /cfg/explain – форма объекта и «откуда значение поля» по репо конфигурации
// (forms.BuildFormView, forms.ExplainFields). Без ветки – на свежей main, с веткой – на правке ветки поверх точки ответвления, и
// форма тогда подсвечивает, что правка на ней поменяла. Их же зовёт engine local form|explain (local.go).
package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/forms"
)

// cfgFormMu – сборка форм одна за раз: конфигурации запроса стоят в общих кешах forms под своими именами.
var cfgFormMu sync.Mutex

// cfgFormSide – конфигурация формы: repo – на чём строить, before – она же до правки ветки (nil – без ветки), rev –
// коммит, label – подпись.
type cfgFormSide struct {
	repo, before *source.Repo
	rev, label   string
}

// formSides – main или правка ветки; профиль базы – поверх обеих сторон.
func (s *checkServer) formSides(q *cfgRequest) (*cfgFormSide, error) {
	id := q.RepositoryID
	if q.Branch == "" {
		rev, err := s.cfg.head(q)
		if err != nil {
			return nil, err
		}
		rp, err := s.cfg.open(id, rev)
		if err != nil {
			return nil, err
		}
		side := &cfgFormSide{repo: rp, rev: rev, label: fmt.Sprintf("main %.12s", rev)}
		return side, side.profile(q.Profile)
	}
	b, err := s.cfg.branch(q)
	if err != nil {
		return nil, err
	}
	rp, err := s.cfg.open(id, b.base)
	if err != nil {
		return nil, err
	}
	files, _, err := draftOverlay(rp, b.files)
	if err != nil {
		return nil, err
	}
	before, after, _, _, err := flows.Sides(rp, "", files, "ветка "+q.Branch)
	if err != nil {
		return nil, err
	}
	if err := formOverlayCatalogs(before, after); err != nil {
		return nil, err
	}
	side := &cfgFormSide{repo: after, before: before, rev: b.rev, label: b.label}
	return side, side.profile(q.Profile)
}

// formOverlayCatalogs – каталоги сторон с объектами, которые правка добавила в состав (новая форма, реквизит).
func formOverlayCatalogs(sides ...*source.Repo) error {
	for _, r := range sides {
		if r == nil {
			continue
		}
		if err := r.ExtOverlayCatalog(); err != nil {
			return err
		}
	}
	return nil
}

// profile – профиль базы клиента поверх сторон формы.
func (f *cfgFormSide) profile(p *checkProfile) error {
	if p == nil {
		return nil
	}
	if msg := p.parse(); msg != "" {
		return cfgRefuse("%s", msg)
	}
	note := "функциональные опции " + profileFrom(p)
	var err error
	if f.repo, err = f.repo.WithBase(p.fo, p.consts, p.session, note); err != nil {
		return err
	}
	if f.before != nil {
		f.before, err = f.before.WithBase(p.fo, p.consts, p.session, note)
	}
	return err
}

// formRun – fn с конфигурациями формы в кешах forms под своими именами; после – кеши пустые.
func formRun(side *cfgFormSide, fn func(name, before string) error) error {
	cfgFormMu.Lock()
	defer cfgFormMu.Unlock()
	name, before := side.repo.Name+"@"+side.rev, ""
	forms.SetCanvasRepo(name, false, side.repo)
	defer forms.SetCanvasRepo(name, false, nil)
	if side.before != nil {
		before = side.repo.Name + "@" + side.rev + "~до"
		forms.SetCanvasRepo(before, false, side.before)
		defer forms.SetCanvasRepo(before, false, nil)
	}
	defer forms.ResetCanvas()
	return fn(name, before)
}

// formRequest – тело ручки формы: репо, объект, сценарий.
func (s *checkServer) formRequest(w http.ResponseWriter, r *http.Request) (*cfgRequest, bool) {
	q, code, msg := s.cfg.request(w, r)
	if msg != "" {
		s.cfgFail(w, code, msg)
		return nil, false
	}
	if q.Object == "" {
		s.cfgFail(w, http.StatusBadRequest, "нужен object – объект формы («Документ.Имя» или «Документ.Имя.Форма»)")
		return nil, false
	}
	if _, _, _, err := source.ParseObject(q.Object); err != nil {
		s.cfgFail(w, http.StatusBadRequest, checkErr(err))
		return nil, false
	}
	return q, true
}

// cfgForm – POST /cfg/form: форма объекта – текст агенту, холст редактора «Формы» и картинка PNG (base64).
func (s *checkServer) cfgForm(w http.ResponseWriter, r *http.Request) {
	q, ok := s.formRequest(w, r)
	if !ok {
		return
	}
	f, fo, err := forms.ViewArgs(q.Object, q.Form, q.Existing, false, false, q.Data, q.FO)
	if err != nil {
		s.cfgFail(w, http.StatusBadRequest, err.Error())
		return
	}
	side, err := s.formSides(q)
	if err != nil {
		s.cfgFailErr(w, q.RepositoryID, err)
		return
	}
	t0 := time.Now()
	var v *forms.FormView
	err = formRun(side, func(name, before string) (err error) {
		v, err = forms.BuildFormView(f, name, before, q.Branch, fo)
		return err
	})
	if err != nil {
		s.cfgFail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	nodes, err := canon.Parse([]byte(v.Nodes))
	if err != nil {
		s.cfgFail(w, http.StatusInternalServerError, err.Error())
		return
	}
	text := "# Форма " + q.Object + ": «" + v.Title + "» – " + side.label + "\n\n" + v.Text
	checkReply(w, http.StatusOK, canon.O("commit", side.rev, "title", v.Title, "text", text, "canvas", nodes,
		"png", base64.StdEncoding.EncodeToString(v.PNG), "took_sec", time.Since(t0).Round(time.Second).Seconds()))
}

// cfgExplain – POST /cfg/explain: почему у полей формы такие значения – шаги кода и источники.
func (s *checkServer) cfgExplain(w http.ResponseWriter, r *http.Request) {
	q, ok := s.formRequest(w, r)
	if !ok {
		return
	}
	f, fo, err := forms.ViewArgs(q.Object, q.Form, q.Existing, q.Write, q.Post, q.Data, q.FO)
	if err != nil {
		s.cfgFail(w, http.StatusBadRequest, err.Error())
		return
	}
	side, err := s.formSides(q)
	if err != nil {
		s.cfgFailErr(w, q.RepositoryID, err)
		return
	}
	var text string
	err = formRun(side, func(name, _ string) (err error) {
		text, err = forms.ExplainFields(f, name, fo, q.Field)
		return err
	})
	if err != nil {
		s.cfgFail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	checkReply(w, http.StatusOK, canon.O("commit", side.rev, "text", "# Откуда значения: "+q.Object+" – "+side.label+
		"\n\n"+text))
}
