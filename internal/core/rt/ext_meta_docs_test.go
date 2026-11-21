// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Метаданные.Документы и Движения любого документа в прогоне с данными базы (ext_meta_coll.go).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

// как ERP строит соответствие документов, которые пишут регистр
// (РасчетСебестоимостиПрикладныеАлгоритмы.ДокументыСРазнымиПериодамиИлиОрганизациямиВДвижениях), и решает по нему;
// второй цикл – не о движениях
const extMetaDocsModule = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Описание = Новый Соответствие;
    Для Каждого МетаДокумент Из Метаданные.Документы Цикл
        Если МетаДокумент.Движения.Содержит(Метаданные.РегистрыНакопления.Остатки) Тогда
            Описание.Вставить(МетаДокумент, МетаДокумент <> Метаданные.Документы.Приход);
        КонецЕсли;
    КонецЦикла;
    Всего = 0;
    Для Каждого МетаОбъект Из Метаданные.Документы Цикл
        Всего = Всего + 1;
    КонецЦикла;
    Движения.Остатки.Добавить().Ключ = "Всего " + Всего;
    Имена = Новый Массив;
    Для Каждого КЗ Из Описание Цикл
        Имена.Добавить(КЗ.Ключ.Имя);
    КонецЦикла;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Ключ = СтрСоединить(Имена, ",");
    Если Описание.Получить(Метаданные.НайтиПоПолномуИмени("Документ.Приход")) = Ложь Тогда
        З.Количество = 1;
    Иначе
        З.Количество = 2;
    КонецЕсли;
    Движения.Записать();
КонецПроцедуры
`

func TestExtMetaDocuments(t *testing.T) {
	args := extArgsModule(t, extMetaDocsModule)
	for i, kv := range args {
		if kv.K == "catalog" {
			args[i].V = canon.O("objects", canon.O("Document.тест", "Тест", "Document.приход", "Приход",
				"Document.заметка", "Заметка", "AccumulationRegister.остатки", "Остатки"))
		}
	}
	recs := py.NewDict[string, []string]()
	recs.Set("Приход", []string{"InformationRegister.Ключи", "AccumulationRegister.Остатки"})
	recs.Set("Тест", []string{"AccumulationRegister.Остатки"})
	run := func(enabled bool, recs *py.Dict[string, []string]) string {
		saved := base.Ext
		base.Ext = enabled
		defer func() { base.Ext = saved }()
		a := startRunArgs(rt.NewShared(), args)
		a.Movements.Own = true
		a.Movements.Assume = rt.NewDict()
		a.Movements.Base = rt.NewBaseData(extBaseData("Товар"))
		a.Movements.RegRecs = recs
		return string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}
	// документы – из каталога, движения – по индексу: Заметка регистр не пишет, у Прихода значение Ложь
	got := run(true, recs)
	if !strings.Contains(got, `"Ключ":"«Тест,Приход»","Количество":"1"`) {
		t.Errorf("Метаданные.Документы по каталогу: %s", got)
	}
	// цикл не о движениях – как раньше: каталог о прочих свойствах не знает
	if strings.Contains(got, "Всего 3") {
		t.Errorf("цикл без Движения – по каталогу: %s", got)
	}
	// индекса нет – как раньше: обход по допущению
	if got := run(true, nil); strings.Contains(got, "Тест,Приход") {
		t.Errorf("без индекса движений – документы известны: %s", got)
	}
	if got := run(false, recs); strings.Contains(got, "Тест,Приход") {
		t.Errorf("Ext=false – документы известны: %s", got)
	}
}
