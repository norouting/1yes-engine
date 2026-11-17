// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Снимок форм холста в настоящем редакторе лаборатории в масштабе 1:1 – для сверки с кадрами 1С (forms.py compare).
//
//   node compare-shot.js <адрес страницы лаборатории> <ширина окна> <высота окна> <id формы>=<png> ...
//
// Окно берётся больше холста: страница вписывает холст (fitView с maxZoom: 1), и масштаб остаётся 1. Масштаб
// проверяется по transform вьюпорта; не 1 – код выхода 3. Снимается каждый узел формы целиком (элемент страницы).
// Playwright и Chromium – из рабочей копии фронта (lab.sh setup) и кеша ms-playwright; пути можно переопределить
// FORMS_PLAYWRIGHT и FORMS_CHROME.
const fs = require("fs");
const path = require("path");

const PW =
  process.env.FORMS_PLAYWRIGHT ||
  path.join(__dirname, "../../.cache/repos/2s-frontend-dev/forms-lab/node_modules/playwright");
const CACHE = path.join(process.env.HOME, "Library/Caches/ms-playwright");

function chrome() {
  if (process.env.FORMS_CHROME) return process.env.FORMS_CHROME;
  const dirs = fs.existsSync(CACHE) ? fs.readdirSync(CACHE).filter(d => /^chromium-\d+$/.test(d)).sort() : [];
  for (const d of dirs.reverse()) {
    const p = path.join(
      CACHE,
      d,
      "chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
    );
    if (fs.existsSync(p)) return p;
  }
  return undefined;
}

async function main() {
  const [url, w, h, ...pairs] = process.argv.slice(2);
  if (!url || !pairs.length) {
    console.error("node compare-shot.js <url> <ширина> <высота> <id>=<png> ...");
    process.exit(2);
  }
  const { chromium } = require(PW);
  const browser = await chromium.launch({ executablePath: chrome(), headless: true });
  try {
    const page = await browser.newPage({ viewport: { width: +w, height: +h }, deviceScaleFactor: 1 });
    await page.goto(url, { waitUntil: "domcontentloaded", timeout: 120000 });
    const ids = pairs.map(p => p.split("=")[0]);
    for (const id of ids) {
      await page.waitForSelector(`.react-flow__node[data-id="${id}"]`, { timeout: 120000 });
    }
    // сводка холста справа сверху – не нужна на снимке
    const hide = page.getByRole("button", { name: "Скрыть сводку" });
    if (await hide.count()) await hide.first().click();
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(1200); // fitView после загрузки холста (80 мс) и отрисовка узлов
    const zoom = await page.evaluate(() => {
      const vp = document.querySelector(".react-flow__viewport");
      const m = vp && getComputedStyle(vp).transform.match(/matrix\(([^,]+),/);
      return m ? parseFloat(m[1]) : 1;
    });
    if (Math.abs(zoom - 1) > 0.001) {
      console.error(`масштаб холста ${zoom.toFixed(3)}, а не 1: окно ${w}×${h} мало для холста`);
      process.exit(3);
    }
    for (const pair of pairs) {
      const [id, file] = pair.split("=");
      await page.locator(`.react-flow__node[data-id="${id}"]`).screenshot({ path: file });
      console.log(file);
    }
  } finally {
    await browser.close();
  }
}

main().catch(e => {
  console.error(e && e.message ? e.message : String(e));
  process.exit(2);
});
