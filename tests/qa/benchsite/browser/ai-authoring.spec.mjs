// qa's browser checks of SPEC 2026-12-08-fahis-site-readable, Part B (AC26, AC28): the AI-authoring round on the page.
// What only a browser decides: the ten-metric switch of the authoring panel, the sample viewer's tabs (mouse, keyboard,
// right-to-left), JavaScript off, widths, colour schemes, reduced motion. What the files say (the numbers against
// data/ai/arms.tsv, the code against data/ai/sample/, links, agent and model) is checked in ../ai_authoring_test.go.
// The hover/focus readout, the tool highlight and the metric switch's generic behaviour are covered for every round,
// this one included, by site-readable AC13–AC16.
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const PAGES = [
  { lang: 'en', url: './' },
  { lang: 'ar', url: './ar/' },
];
const EVIDENCE = process.env.QA_EVIDENCE;
const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];
const TOOLS = ['fahis', 'maestro', 'appium', 'espresso'];
// The charts in order (T15 step 3): series = the arms.tsv column, label = its copy key.
const SERIES = [
  ['tokens_total', 'ai.m.tokens_total'],
  ['tokens_uncached', 'ai.m.tokens_uncached'],
  ['tokens_cache', 'ai.m.tokens_cache'],
  ['wall_min', 'ai.m.wall'],
  ['attempts', 'ai.m.attempts'],
  ['fix_iterations', 'ai.m.fix'],
  ['first_pass', 'ai.m.first_pass'],
  ['en_pass', 'ai.m.en_pass'],
  ['ar_pass', 'ai.m.ar_pass'],
  ['code_lines', 'ai.m.code_lines'],
];

const docs = new URL('../../../../docs/', import.meta.url);
const json = (rel) => JSON.parse(fs.readFileSync(new URL(rel, docs), 'utf8'));
const COPY = { en: json('benchmark/copy.en.json'), ar: json('benchmark/copy.ar.json') };
// The newest measured AI-authoring round (Part B T14 publishes it).
const ROUND = fs
  .readdirSync(new URL('benchmark/rounds/', docs))
  .sort()
  .map((d) => { try { return json(`benchmark/rounds/${d}/round.json`); } catch { return null; } })
  .filter((r) => r && r.kind === 'authoring' && r.status === 'measured')
  .pop();

const collapse = (s) => (s || '').replace(/\s+/g, ' ').trim();
const plain = (v) => collapse((v || '').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/\*\*/g, '').split('{{')[0]);

async function shotOf(locator, name) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await locator.screenshot({ path: path.join(EVIDENCE, `ai-authoring-${name}.png`) });
}

// The round's article; fails plainly until the round is published.
async function roundOf(page) {
  expect(ROUND, 'a measured round with "kind": "authoring" in docs/benchmark/rounds (Part B T14 publishes it)').toBeTruthy();
  const art = page.locator(`article#round-${ROUND.id}`);
  await expect(art).toHaveCount(1);
  return art;
}

async function openAuthoring(art) {
  const tab = art.locator(':scope > div[role="tablist"] > button[role="tab"]');
  await expect(tab, 'the AI-authoring round has one results tab').toHaveCount(1);
  await tab.click();
  return art.locator(':scope > section[role="tabpanel"][data-panel="authoring"]');
}

async function contrastOf(locator) {
  return locator.evaluate((el) => {
    const parse = (c) => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) return null;
      const [r, g, b, a = 1] = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
      return { r, g, b, a };
    };
    const lum = ({ r, g, b }) => {
      const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    let bg = null;
    for (let n = el; n; n = n.parentElement) {
      const c = parse(getComputedStyle(n).backgroundColor);
      if (c && c.a > 0.99) { bg = c; break; }
    }
    if (!bg) bg = parse(getComputedStyle(document.body).backgroundColor) || { r: 255, g: 255, b: 255 };
    const [a, b] = [lum(parse(getComputedStyle(el).color)), lum(bg)].sort((x, y) => y - x);
    return (a + 0.05) / (b + 0.05);
  });
}

for (const p of PAGES) {
  test(`ai-authoring AC26 — ${p.lang}: the authoring panel switches across its ten metrics, all four tools in each`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const art = await roundOf(page);
    const panel = await openAuthoring(art);
    const btns = panel.locator('.metric-switch button');
    expect(await btns.evaluateAll((bs) => bs.map((b) => b.dataset.series))).toEqual(SERIES.map((s) => s[0]));
    expect((await btns.allTextContents()).map(collapse)).toEqual(SERIES.map((s) => plain(COPY[p.lang][s[1]])));
    // Tokens: uncached and cache are different charts with different names.
    expect(new Set(SERIES.slice(0, 3).map((s) => plain(COPY[p.lang][s[1]]))).size).toBe(3);
    for (let i = 0; i < SERIES.length; i++) {
      await btns.nth(i).click();
      await expect(btns.nth(i)).toHaveAttribute('aria-pressed', 'true');
      for (const ch of await panel.locator('.chart').all()) {
        if ((await ch.getAttribute('data-series')) === SERIES[i][0]) await expect(ch).toBeVisible();
        else await expect(ch).toBeHidden();
      }
      const bars = panel.locator(`.chart[data-series="${SERIES[i][0]}"] button.bar`);
      expect((await bars.evaluateAll((bs) => bs.map((b) => b.dataset.tool))).sort()).toEqual([...TOOLS].sort());
      for (const b of await bars.all()) await expect(b).toBeVisible();
      if (i === 0) await expect(panel.locator('.chart[data-series="tokens_total"] .chart-note')).toHaveText(COPY[p.lang]['chart.note.ai_tokens'].replace(/\*\*/g, ''));
      await bars.first().hover();
      await expect(panel.locator('p.readout')).toContainText(collapse(await bars.first().locator('.bar-label').textContent()));
    }
    // The static table stays in view with every tool, whatever the chart.
    await expect(panel.locator('table')).toBeVisible();
    expect(await panel.locator('table tr[data-tool]').evaluateAll((rs) => rs.map((r) => r.dataset.tool))).toEqual(TOOLS);
  });

  test(`ai-authoring AC26 — ${p.lang}: the sample viewer shows one tool at a time; mouse, Enter/Space, arrows in the reading direction, Home/End`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const art = await roundOf(page);
    await openAuthoring(art);
    const sample = art.locator('section.sample');
    const tabs = sample.locator('[role="tab"]');
    expect(await tabs.evaluateAll((ts) => ts.map((t) => t.dataset.sample))).toEqual(TOOLS);
    const expectSelected = async (i) => {
      for (let j = 0; j < TOOLS.length; j++) {
        await expect(tabs.nth(j)).toHaveAttribute('aria-selected', String(i === j));
        await expect(tabs.nth(j)).toHaveAttribute('tabindex', i === j ? '0' : '-1');
        const pnl = sample.locator(`[role="tabpanel"][data-sample="${TOOLS[j]}"]`);
        if (i === j) {
          await expect(pnl).toBeVisible();
          await expect(pnl.locator('pre').first()).toBeVisible();
          await expect(pnl.locator(`a[href*="/data/ai/tests/${TOOLS[j]}"]`)).toBeVisible();
        } else await expect(pnl).toBeHidden();
      }
    };
    await expectSelected(0);
    for (let i = TOOLS.length - 1; i >= 0; i--) {
      await tabs.nth(i).click();
      await expectSelected(i);
    }
    // Keyboard: the next tab is to the right in English and to the left in Arabic; Home/End (T17 step 1).
    const next = p.lang === 'ar' ? 'ArrowLeft' : 'ArrowRight';
    const prev = p.lang === 'ar' ? 'ArrowRight' : 'ArrowLeft';
    await tabs.nth(0).focus();
    await page.keyboard.press(next);
    await expectSelected(1);
    await expect(tabs.nth(1)).toBeFocused();
    await page.keyboard.press('End');
    await expectSelected(3);
    await page.keyboard.press(prev);
    await expectSelected(2);
    await page.keyboard.press('Home');
    await expectSelected(0);
    const box = [await tabs.nth(0).boundingBox(), await tabs.nth(1).boundingBox()];
    if (p.lang === 'ar') expect(box[0].x, 'first sample tab on the right in Arabic').toBeGreaterThan(box[1].x);
    else expect(box[0].x).toBeLessThan(box[1].x);
    for (const key of ['Enter', ' ']) {
      await tabs.nth(2).evaluate((t) => t.focus());
      await page.keyboard.press(key);
      await expectSelected(2);
      await tabs.nth(0).click();
    }
    // Choosing a sample does not highlight a tool in the charts.
    await expect(art.locator('.tool-pick button[aria-pressed="true"]')).toHaveCount(0);
    await expect(art.locator('button.bar[aria-pressed="true"]')).toHaveCount(0);
    // Code reads left to right in both languages, in a monospace font.
    for (const pre of await sample.locator('pre').all()) {
      const st = await pre.evaluate((e) => ({ dir: getComputedStyle(e).direction, align: getComputedStyle(e).textAlign, font: getComputedStyle(e).fontFamily }));
      expect(st.dir).toBe('ltr');
      expect(['left', 'start']).toContain(st.align);
      expect(st.font).toMatch(/mono|courier|consolas|menlo/i);
    }
  });

  test(`ai-authoring AC26 — ${p.lang}: without JavaScript the ten charts, the table and all four samples read stacked; the sample tabs are hidden`, async ({ browser }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.goto(p.url);
    const art = await roundOf(page);
    const panel = art.locator(':scope > section[role="tabpanel"][data-panel="authoring"]');
    await expect(panel.locator('.chart')).toHaveCount(SERIES.length);
    for (const ch of await panel.locator('.chart').all()) await expect(ch).toBeVisible();
    await expect(panel.locator('table')).toBeVisible();
    const sample = art.locator('section.sample');
    await expect(sample.locator('[role="tablist"], .sample-tabs').first()).toBeHidden();
    let y = -1;
    for (const tool of TOOLS) {
      const pnl = sample.locator(`[data-sample="${tool}"]:not([role="tab"])`);
      await expect(pnl).toBeVisible();
      for (const pre of await pnl.locator('pre').all()) await expect(pre).toBeVisible();
      await expect(pnl.locator(`a[href*="/data/ai/tests/${tool}"]`)).toBeVisible();
      const b = await pnl.boundingBox();
      expect(b.y, `${tool}'s sample below the previous one`).toBeGreaterThan(y);
      y = b.y;
    }
    await shotOf(sample, `${p.lang}-1280-sample-nojs`);
    await ctx.close();
  });

  for (const scheme of ['light', 'dark']) {
    test(`ai-authoring AC26 — ${p.lang} ${scheme}: at 360 and 1280 px no page scroll, code scrolls in its own box, WCAG 2.2 AA`, async ({ browser }) => {
      for (const width of [360, 1280]) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        const art = await roundOf(page);
        const panel = await openAuthoring(art);
        await panel.locator('.metric-switch button').nth(1).click();
        await art.locator('section.sample [role="tab"]').nth(2).click();
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `no page scroll at ${width} px`).toBe(true);
        for (const pre of await art.locator('section.sample pre:visible').all()) {
          const o = await pre.evaluate((e) => ({ wide: e.scrollWidth > e.clientWidth + 1, ox: getComputedStyle(e).overflowX }));
          if (o.wide) expect(['auto', 'scroll']).toContain(o.ox);
          expect(await contrastOf(pre), 'code text contrast').toBeGreaterThanOrEqual(4.5);
        }
        const res = await new AxeBuilder({ page }).include(`#round-${ROUND.id}`).withTags(WCAG).analyze();
        expect(res.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).slice(0, 3).join(', ')}`)).toEqual([]);
        await shotOf(art, `${p.lang}-${scheme}-${width}`);
        await ctx.close();
      }
    });
  }

  test(`ai-authoring AC26 — ${p.lang}: with reduced motion the sample viewer and switch do not animate`, async ({ browser }) => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce', viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.goto(p.url);
    const art = await roundOf(page);
    await openAuthoring(art);
    const moving = await art.evaluate((a) =>
      [...a.querySelectorAll('section.sample, section.sample *, .metric-switch button')]
        .filter((e) => getComputedStyle(e).transitionDuration.split(',').some((d) => parseFloat(d) > 0) || getComputedStyle(e).animationName !== 'none')
        .map((e) => e.tagName + '.' + e.className));
    expect(moving).toEqual([]);
    await ctx.close();
  });
}

test.describe('published site', () => {
  test.skip(!process.env.QA_LIVE, 'production check: qa runs it with QA_LIVE=1 after devops publishes');
  test('ai-authoring AC28 — both live pages return 200 with the AI-authoring round, its sample viewer and #m-ai', async ({ request }) => {
    expect(ROUND, 'the AI-authoring round in docs/benchmark/rounds').toBeTruthy();
    for (const u of ['https://pinsay-dev.github.io/fahis/', 'https://pinsay-dev.github.io/fahis/ar/']) {
      const res = await request.get(u);
      expect(res.status(), u).toBe(200);
      const body = await res.text();
      for (const s of [`id="round-${ROUND.id}"`, 'class="sample"', 'id="m-ai"', 'data-panel="authoring"']) expect(body, `${u} has ${s}`).toContain(s);
    }
    const rep = await request.get(`https://github.com/pinsay-dev/fahis/blob/main/docs/benchmark/rounds/${ROUND.id}/${ROUND.report}`);
    expect(rep.status(), 'the round report on GitHub').toBeLessThan(400);
  });
});
