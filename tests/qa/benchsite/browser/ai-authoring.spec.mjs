// qa's browser checks of SPEC 2026-12-08-fahis-site-readable, Part B (AC26, AC28): the AI-authoring round on the site.
// Re-planned 2026-12-09 for site v2 (PLAN B6): the round's full view is static on the v2 results page (/results/,
// /ar/results/; no script): ten charts, the table in details.tables, a sample viewer of open details side by side.
// Amended 2026-12-11 (SPEC Amendment 1, PLAN B7): five arms; the fifth, fahis-src, is labelled from copy
// ai.tool.fahis-src.name and is never the bar-fahis brand bar.
// The v1 backup (/v1/) shows the round only through its existing panel and metric switch. What only a browser decides:
// layout (two sample columns at >= 60rem, stacked at 360 px, the reading direction), JavaScript off, widths, colour
// schemes, contrast, reduced motion, and the v1 switch. What the files say (the numbers against data/ai/arms.tsv, the
// code against data/ai/sample/, links, agent and model) is checked in ../ai_authoring_test.go.
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const PAGES = [
  { lang: 'en', url: './results/', v1: './v1/' },
  { lang: 'ar', url: './ar/results/', v1: './ar/v1/' },
];
const EVIDENCE = process.env.QA_EVIDENCE;
const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];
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
// The arms in round.json's order (the page's order); five since SPEC Amendment 1.
const TOOLS = ROUND ? ROUND.tools.map((t) => t.id) : ['fahis', 'fahis-src', 'maestro', 'appium', 'espresso'];
const SRC = 'fahis-src';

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

// v1 backup: the round's one results tab opens its authoring panel.
async function openAuthoring(art) {
  const tab = art.locator(':scope > div[role="tablist"] > button[role="tab"]');
  await expect(tab, 'the AI-authoring round has one results tab').toHaveCount(1);
  await tab.click();
  return art.locator(':scope > section[role="tabpanel"][data-panel="authoring"]');
}

// v2 results: the authoring panel (static).
const v2Panel = (art) => art.locator(`section.panel#r-${ROUND.id}-authoring`);

// Each element's top and left, to read a layout.
const boxes = (loc) => loc.evaluateAll((es) => es.map((e) => { const r = e.getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width }; }));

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
  test(`ai-authoring AC26 — ${p.lang} v2 results: the round reads statically: setup line, ten charts in order with five bars each, the table in its details`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    await expect(page.locator('script:not([type="application/ld+json"])')).toHaveCount(0); // JSON-LD only (growth-review AC10)
    const art = await roundOf(page);
    await expect(art.locator('p.ai-setup')).toBeVisible();
    for (const v of [ROUND.agent.name, ROUND.agent.version, ROUND.agent.model]) await expect(art.locator('p.ai-setup')).toContainText(v);
    const panel = v2Panel(art);
    await expect(panel).toBeVisible();
    await expect(panel.locator('.metric-switch, [role="tab"]')).toHaveCount(0);
    const charts = panel.locator('figure.chart');
    await expect(charts).toHaveCount(SERIES.length);
    expect((await charts.locator('figcaption.chart-title').allTextContents()).map(collapse)).toEqual(SERIES.map((s) => plain(COPY[p.lang][s[1]])));
    // Tokens: uncached and cache are different charts with different names.
    expect(new Set(SERIES.slice(0, 3).map((s) => plain(COPY[p.lang][s[1]]))).size).toBe(3);
    expect(TOOLS, 'five arms, fahis-src among them (SPEC Amendment 1)').toHaveLength(5);
    expect(TOOLS).toContain(SRC);
    const srcName = plain(COPY[p.lang][`ai.tool.${SRC}.name`]);
    for (const ch of await charts.all()) {
      await expect(ch).toBeVisible();
      await expect(ch.locator('li.bar')).toHaveCount(TOOLS.length);
      for (const b of await ch.locator('li.bar').all()) await expect(b).toBeVisible();
      // The fifth arm shows as its own bar, labelled plainly, and is not the brand bar.
      const src = ch.locator('li.bar').filter({ has: page.locator(`data[data-metric^="ai.${SRC}."]`) });
      await expect(src).toHaveCount(1);
      await expect(src.locator('.bar-name')).toHaveText(srcName);
      await expect(src).not.toHaveClass(/\bbar-fahis\b/);
    }
    await expect(charts.first().locator('.chart-note')).toHaveText(plain(COPY[p.lang]['chart.note.ai_tokens']));
    const det = panel.locator('details.tables');
    await expect(det).toHaveCount(1);
    await det.locator('summary').click();
    await expect(det.locator('table')).toBeVisible();
    expect(await det.locator('table tr[data-tool]').evaluateAll((rs) => rs.map((r) => r.dataset.tool))).toEqual(TOOLS);
    await expect(det.locator(`table tr[data-tool="${SRC}"] th`).first()).toHaveText(srcName);
  });

  test(`ai-authoring AC26 — ${p.lang} v2 results: the sample shows all five arms at once, two columns at 60rem and wider in the reading direction, stacked at 360 px; code left to right in monospace`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const art = await roundOf(page);
    const sample = art.locator('section.ai-sample');
    await expect(sample).toBeVisible();
    await expect(sample).toContainText(ROUND.sample);
    await expect(sample.locator('[role="tab"], [role="tablist"]')).toHaveCount(0);
    const dets = sample.locator('details.sample-tool');
    expect(await dets.evaluateAll((ds) => ds.map((d) => [d.dataset.tool, d.open]))).toEqual(TOOLS.map((t) => [t, true]));
    for (const [i, d] of (await dets.all()).entries()) {
      await expect(d.locator('pre.sample').first()).toBeVisible();
      await expect(d.locator('code.sample-file').first()).toBeVisible();
      await expect(d.locator(`a[href*="/data/ai/tests/${TOOLS[i]}"]`)).toBeVisible();
    }
    await expect(sample.locator(`details.sample-tool[data-tool="${SRC}"] > summary`)).toHaveText(plain(COPY[p.lang][`ai.tool.${SRC}.name`]));
    // 1280 px (>= 60rem): two columns; the first tool at the inline start (left in English, right in Arabic).
    let b = await boxes(dets);
    expect(Math.abs(b[0].y - b[1].y), 'first two samples on one row at 1280 px').toBeLessThan(2);
    expect(b[2].y, 'third sample on the next row').toBeGreaterThan(b[0].y);
    if (p.lang === 'ar') expect(b[0].x, 'first sample on the right in Arabic').toBeGreaterThan(b[1].x);
    else expect(b[0].x).toBeLessThan(b[1].x);
    // 360 px: one column, each below the previous.
    await page.setViewportSize({ width: 360, height: 800 });
    b = await boxes(dets);
    for (let i = 1; i < b.length; i++) expect(b[i].y, `${TOOLS[i]}'s sample below ${TOOLS[i - 1]}'s at 360 px`).toBeGreaterThan(b[i - 1].y);
    // Code reads left to right in both languages, in a monospace font.
    for (const pre of await sample.locator('pre.sample').all()) {
      const st = await pre.evaluate((e) => ({ dir: getComputedStyle(e).direction, align: getComputedStyle(e).textAlign, font: getComputedStyle(e).fontFamily }));
      expect(st.dir).toBe('ltr');
      expect(['left', 'start']).toContain(st.align);
      expect(st.font).toMatch(/mono|courier|consolas|menlo/i);
    }
  });

  test(`ai-authoring AC26 — ${p.lang} v2 results: without JavaScript the ten charts, the table and all five samples read the same`, async ({ browser }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.goto(p.url);
    const art = await roundOf(page);
    const panel = v2Panel(art);
    await expect(panel.locator('figure.chart')).toHaveCount(SERIES.length);
    for (const ch of await panel.locator('figure.chart').all()) await expect(ch).toBeVisible();
    await panel.locator('details.tables summary').click();
    await expect(panel.locator('details.tables table')).toBeVisible();
    const sample = art.locator('section.ai-sample');
    for (const tool of TOOLS) {
      const d = sample.locator(`details.sample-tool[data-tool="${tool}"]`);
      await expect(d).toBeVisible();
      for (const pre of await d.locator('pre.sample').all()) await expect(pre).toBeVisible();
      await expect(d.locator(`a[href*="/data/ai/tests/${tool}"]`)).toBeVisible();
    }
    await shotOf(sample, `${p.lang}-1280-sample-nojs`);
    await ctx.close();
  });

  for (const scheme of ['light', 'dark']) {
    test(`ai-authoring AC26 — ${p.lang} ${scheme} v2 results: at 360 and 1280 px no page scroll, code scrolls in its own box, WCAG 2.2 AA`, async ({ browser }) => {
      for (const width of [360, 1280]) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        const art = await roundOf(page);
        await v2Panel(art).locator('details.tables summary').click();
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `no page scroll at ${width} px`).toBe(true);
        for (const pre of await art.locator('section.ai-sample pre.sample').all()) {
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

  test(`ai-authoring AC26 — ${p.lang} v2 results: with reduced motion the round does not animate`, async ({ browser }) => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce', viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.goto(p.url);
    const art = await roundOf(page);
    const moving = await art.evaluate((a) =>
      [...a.querySelectorAll('*')]
        .filter((e) => getComputedStyle(e).transitionDuration.split(',').some((d) => parseFloat(d) > 0) || getComputedStyle(e).animationName !== 'none')
        .map((e) => e.tagName + '.' + e.className));
    expect(moving).toEqual([]);
    await ctx.close();
  });

  test(`ai-authoring AC26 — ${p.lang} v1 backup: the authoring panel switches across its ten metrics, all five arms in each; no sample viewer`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.v1);
    const art = await roundOf(page);
    await expect(art.locator('section.ai-sample, details.sample-tool')).toHaveCount(0);
    const panel = await openAuthoring(art);
    const btns = panel.locator('.metric-switch button');
    expect(await btns.evaluateAll((bs) => bs.map((b) => b.dataset.series))).toEqual(SERIES.map((s) => s[0]));
    expect((await btns.allTextContents()).map(collapse)).toEqual(SERIES.map((s) => plain(COPY[p.lang][s[1]])));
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
      await expect(bars.and(panel.locator(`[data-tool="${SRC}"]`)).locator('.bar-label')).toHaveText(plain(COPY[p.lang][`ai.tool.${SRC}.name`]));
      if (i === 0) await expect(panel.locator('.chart[data-series="tokens_total"] .chart-note')).toHaveText(plain(COPY[p.lang]['chart.note.ai_tokens']));
      await bars.first().hover();
      await expect(panel.locator('p.readout')).toContainText(collapse(await bars.first().locator('.bar-label').textContent()));
    }
    await expect(panel.locator('table')).toBeVisible();
    expect(await panel.locator('table tr[data-tool]').evaluateAll((rs) => rs.map((r) => r.dataset.tool))).toEqual(TOOLS);
  });
}

test.describe('published site', () => {
  test.skip(!process.env.QA_LIVE, 'production check: qa runs it with QA_LIVE=1 after devops publishes');
  test('ai-authoring AC28 — both live languages return 200 with the AI-authoring round: v2 results with its sample viewer and #m-ai, v1 backup with its panel and #m-ai', async ({ request }) => {
    expect(ROUND, 'the AI-authoring round in docs/benchmark/rounds').toBeTruthy();
    const base = 'https://pinsay-dev.github.io/fahis/';
    for (const [u, want] of [
      [`${base}results/`, [`id="round-${ROUND.id}"`, `id="r-${ROUND.id}-authoring"`, 'class="ai-sample"', 'class="ai-setup"', 'id="m-ai"']],
      [`${base}ar/results/`, [`id="round-${ROUND.id}"`, `id="r-${ROUND.id}-authoring"`, 'class="ai-sample"', 'class="ai-setup"', 'id="m-ai"']],
      [`${base}v1/`, [`id="round-${ROUND.id}"`, 'data-panel="authoring"', 'id="m-ai"']],
      [`${base}ar/v1/`, [`id="round-${ROUND.id}"`, 'data-panel="authoring"', 'id="m-ai"']],
    ]) {
      const res = await request.get(u);
      expect(res.status(), u).toBe(200);
      const body = await res.text();
      for (const s of want) expect(body, `${u} has ${s}`).toContain(s);
    }
    const rep = await request.get(`https://github.com/pinsay-dev/fahis/blob/main/docs/benchmark/rounds/${ROUND.id}/${ROUND.report}`);
    expect(rep.status(), 'the round report on GitHub').toBeLessThan(400);
  });
});
