// qa's browser checks of the benchmark site: what only a browser shows (JavaScript on and off, widths, colour
// schemes, keyboard, right-to-left layout, filters and tabs). Static facts (numbers, entries, links) are checked by
// the Go tests in ../ (go test ./tests/qa/benchsite/...).
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';
import { FONT_BASE, isAllowedFont } from './fonts.mjs';

const PAGES = [
  { lang: 'en', url: './v1/' },
  { lang: 'ar', url: './ar/v1/' },
];
const EVIDENCE = process.env.QA_EVIDENCE;

async function shot(page, name) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await page.screenshot({ path: path.join(EVIDENCE, `benchsite-${name}.png`), fullPage: true });
}

// Brand colours from docs/brand/README.md (English part): ink and white.
function brand() {
  const md = fs.readFileSync(new URL('../../../../docs/brand/README.md', import.meta.url), 'utf8');
  const ink = md.match(/Ink[^`\n]*`(#[0-9A-Fa-f]{6})`/)[1];
  const white = md.match(/White versions:\s*`(#[0-9A-Fa-f]{6})`/)[1];
  const rgb = (h) => `rgb(${parseInt(h.slice(1, 3), 16)}, ${parseInt(h.slice(3, 5), 16)}, ${parseInt(h.slice(5, 7), 16)})`;
  return { light: rgb(white), dark: rgb(ink) };
}

async function noPageScroll(page) {
  return page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
}

test.describe('JavaScript off', () => {
  test.use({ javaScriptEnabled: false, viewport: { width: 360, height: 800 } });
  for (const p of PAGES) {
    test(`benchsite AC4 — ${p.lang}: summary, coverage, numbers and limits read without JavaScript`, async ({ page }) => {
      await page.goto(p.url);
      await expect(page.locator('html')).toHaveClass(/no-js/);
      await expect(page.locator('h1')).toBeVisible();
      await expect(page.locator('#limits')).toBeVisible();
      await expect(page.locator('#limits li').first()).toBeVisible();
      const rows = page.locator('#coverage tr[data-entry]');
      // The measured tools only since 2026-12-08 (SPEC 2026-12-08-fahis-site-readable AC1; was 8 rows).
      const measured = JSON.parse(fs.readFileSync(new URL('../../../../docs/benchmark/coverage.json', import.meta.url), 'utf8')).entries.filter((e) => e.measured);
      await expect(rows).toHaveCount(measured.length);
      for (const r of await rows.all()) await expect(r).toBeVisible();
      const cards = page.locator('.headline');
      expect(await cards.count()).toBeGreaterThanOrEqual(4);
      for (const c of await cards.all()) await expect(c).toBeVisible();
      const panels = page.locator('[role="tabpanel"]');
      expect(await panels.count()).toBeGreaterThanOrEqual(6);
      for (const pn of await panels.all()) await expect(pn).toBeVisible();
      for (const b of await page.locator('div[data-runs]').all()) await expect(b).toBeVisible();
      for (const tb of await page.locator('[role="tabpanel"] table').all()) await expect(tb).toBeAttached();
      expect(await noPageScroll(page)).toBe(true);
      await shot(page, `${p.lang}-360-nojs`);
    });
  }
});

for (const p of PAGES) {
  test(`benchsite AC5 — ${p.lang}: every request goes to the site itself, fonts only to ${FONT_BASE}`, async ({ page, baseURL }) => {
    const origin = new URL(baseURL).origin;
    const foreign = [];
    page.on('request', (r) => {
      const u = r.url();
      if (!u.startsWith('data:') && new URL(u).origin !== origin && !isAllowedFont(u)) foreign.push(u);
    });
    await page.goto(p.url);
    await page.waitForLoadState('networkidle');
    await page.locator('button[role="tab"]').nth(1).click();
    await page.locator('#coverage button.chip').first().click();
    await page.waitForLoadState('networkidle');
    expect(foreign, 'third-party requests').toEqual([]);
  });
}

test.describe('languages and right-to-left', () => {
  test('benchsite AC6 — Arabic page is rtl: tables, charts and navigation read right to left', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('./ar/v1/');
    await expect(page.locator('html')).toHaveAttribute('lang', 'ar');
    await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
    const dirOf = (sel) => page.locator(sel).first().evaluate((el) => getComputedStyle(el).direction);
    for (const sel of ['body', 'header.site nav', '#coverage table', '[role="tabpanel"] table', '.chart']) {
      expect(await dirOf(sel), `direction of ${sel}`).toBe('rtl');
    }
    const links = page.locator('header.site nav a');
    const [a, b] = [await links.nth(0).boundingBox(), await links.nth(1).boundingBox()];
    expect(a.x, 'first nav link is right of the second').toBeGreaterThan(b.x);
    // Bars grow from the right edge.
    const fill = await page.locator('[role="tabpanel"]:visible .bar-track:visible').first().locator('.bar-fill').boundingBox();
    const track = await page.locator('[role="tabpanel"]:visible .bar-track:visible').first().boundingBox();
    expect(Math.abs(fill.x + fill.width - (track.x + track.width)), 'bar fill starts at the right').toBeLessThanOrEqual(1.5);
    // The first column of the coverage table (tool names) is on the right.
    const th = await page.locator('#coverage tr[data-entry] th').first().boundingBox();
    const td = await page.locator('#coverage tr[data-entry] td').first().boundingBox();
    expect(th.x).toBeGreaterThan(td.x);
  });

  test('benchsite AC6 — English page is ltr, bars grow from the left', async ({ page }) => {
    await page.goto('./v1/');
    await expect(page.locator('html')).toHaveAttribute('dir', 'ltr');
    const fill = await page.locator('[role="tabpanel"]:visible .bar-track:visible').first().locator('.bar-fill').boundingBox();
    const track = await page.locator('[role="tabpanel"]:visible .bar-track:visible').first().boundingBox();
    expect(Math.abs(fill.x - track.x)).toBeLessThanOrEqual(1.5);
  });

  for (const width of [360, 1280]) {
    test(`benchsite AC6 — the language switch is visible and works both ways at ${width} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await page.goto('./v1/');
      const sw = page.locator('header.site .lang-switch');
      await expect(sw).toBeVisible();
      await sw.click();
      await expect(page).toHaveURL(/\/ar\/v1\/(#.*)?$/);
      await expect(page.locator('html')).toHaveAttribute('lang', 'ar');
      await expect(page.locator('header.site .lang-switch')).toBeVisible();
      await page.locator('header.site .lang-switch').click();
      await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    });
  }

  test.describe('first visit, Arabic browser', () => {
    test.use({ locale: 'ar-EG' });
    test('benchsite AC6 — first visit follows the browser language; a chosen language and ?lang=en win', async ({ page }) => {
      await page.goto('./v1/');
      await expect(page).toHaveURL(/\/ar\/v1\/$/);
      await page.goto('./v1/?lang=en');
      await expect(page.locator('html')).toHaveAttribute('lang', 'en');
      await page.goto('./ar/v1/');
      await page.locator('header.site .lang-switch').click();
      await expect(page.locator('html')).toHaveAttribute('lang', 'en');
      await page.goto('./v1/');
      await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    });
  });

  test('benchsite AC6 — an English browser stays on the English page', async ({ page }) => {
    await page.goto('./v1/');
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  });
});

for (const p of PAGES) {
  test(`benchsite AC11 — ${p.lang}: filtering the coverage table by need leaves the tools that meet every chosen need`, async ({ page }) => {
    await page.goto(p.url);
    const chips = page.locator('#coverage button.chip[data-need]');
    const n = await chips.count();
    expect(n).toBeGreaterThanOrEqual(4);
    const needs = [];
    for (let i = 0; i < n; i++) needs.push(await chips.nth(i).getAttribute('data-need'));
    for (const need of ['no_source', 'smart_tv', 'ai_mcp', 'arabic_rtl']) expect(needs).toContain(need);
    const rows = page.locator('#coverage tr[data-entry]');
    const check = async (pressed) => {
      const total = await rows.count();
      let visible = 0;
      for (let i = 0; i < total; i++) {
        const r = rows.nth(i);
        const has = ((await r.getAttribute('data-needs')) || '').split(/\s+/);
        const want = pressed.every((x) => has.includes(x));
        if (want) visible++;
        expect(await r.isVisible(), `${await r.getAttribute('data-entry')} with ${pressed.join('+')}`).toBe(want);
      }
      const count = page.locator('#coverage-count');
      if (pressed.length) {
        await expect(count).toBeVisible();
        expect((await count.textContent()).trim()).toMatch(new RegExp(`^${visible}\\b`));
      } else {
        await expect(count).toHaveText(/^\s*$/); // live region stays empty with no filter
      }
    };
    for (let i = 0; i < n; i++) {
      await chips.nth(i).click();
      await expect(chips.nth(i)).toHaveAttribute('aria-pressed', 'true');
      await check([needs[i]]);
      await chips.nth(i).click();
      await expect(chips.nth(i)).toHaveAttribute('aria-pressed', 'false');
    }
    await check([]);
    for (let i = 0; i < n; i++) await chips.nth(i).click();
    await check(needs);
    await expect(page.locator('#coverage tr[data-entry="fahis"]')).toBeVisible();
    await shot(page, `${p.lang}-filter-all`);
    // Keyboard: Space and Enter toggle a chip.
    for (let i = 0; i < n; i++) await chips.nth(i).click();
    await chips.first().focus();
    await page.keyboard.press('Space');
    await expect(chips.first()).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Enter');
    await expect(chips.first()).toHaveAttribute('aria-pressed', 'false');
  });

  test(`benchsite AC13 — ${p.lang}: results switch by run language and by metric, keyboard included`, async ({ page }) => {
    await page.goto(p.url);
    // A runtime round, and its own tabs and panels (not the AI-authoring round's sample viewer, 2026-12-08 Part B).
    const art = page.locator('article.round:has(button[role="tab"][aria-controls$="-time"])').first();
    const tabs = art.locator(':scope > div[role="tablist"] > button[role="tab"]');
    const panels = art.locator(':scope > section[role="tabpanel"]');
    const n = await tabs.count();
    expect(n).toBeGreaterThanOrEqual(6);
    // Metric tabs: exactly one panel visible, the selected one.
    for (let i = 0; i < n; i++) {
      await tabs.nth(i).click();
      await expect(tabs.nth(i)).toHaveAttribute('aria-selected', 'true');
      const id = await tabs.nth(i).getAttribute('aria-controls');
      for (let j = 0; j < n; j++) {
        const pn = panels.nth(j);
        if ((await pn.getAttribute('id')) === id) await expect(pn).toBeVisible();
        else await expect(pn).toBeHidden();
      }
      await expect(art.locator(`#${id} table`).first()).toBeAttached();
    }
    // Run language: the reliability panel shows only the chosen runs.
    await tabs.first().click();
    const shown = art.locator(':scope > section[role="tabpanel"]:visible');
    for (const loc of ['en', 'ar', p.lang === 'en' ? 'en' : 'ar']) {
      await art.locator(`button[data-runs="${loc}"]`).click();
      await expect(art.locator(`button[data-runs="${loc}"]`)).toHaveAttribute('aria-pressed', 'true');
      const other = loc === 'en' ? 'ar' : 'en';
      await expect(art.locator(`button[data-runs="${other}"]`)).toHaveAttribute('aria-pressed', 'false');
      await expect(shown.locator(`div[data-runs="${loc}"]`)).toBeVisible();
      await expect(shown.locator(`div[data-runs="${other}"]`)).toBeHidden();
    }
    // Keyboard on the tab list: arrows follow the reading direction, Home/End.
    const next = p.lang === 'ar' ? 'ArrowLeft' : 'ArrowRight';
    await tabs.first().click();
    await page.keyboard.press(next);
    await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true');
    await expect(tabs.nth(1)).toBeFocused();
    await page.keyboard.press('End');
    await expect(tabs.nth(n - 1)).toHaveAttribute('aria-selected', 'true');
    await page.keyboard.press('Home');
    await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
    await expect(tabs.nth(1)).toHaveAttribute('tabindex', '-1');
  });

  test(`benchsite AC15 — ${p.lang}: where Fahis is not ahead is visible at load, right after the headlines`, async ({ page }) => {
    await page.goto(p.url);
    const lim = page.locator('#limits');
    await expect(lim).toBeVisible();
    expect(await lim.locator('li:visible').count()).toBeGreaterThanOrEqual(3);
    expect(await lim.locator('details').count()).toBe(0);
    const [w, l, c] = [await page.locator('#what').boundingBox(), await lim.boundingBox(), await page.locator('#coverage').boundingBox()];
    expect(l.y).toBeGreaterThan(w.y);
    expect(l.y).toBeLessThan(c.y);
  });
}

for (const p of PAGES) {
  for (const scheme of ['light', 'dark']) {
    test(`benchsite AC22 — ${p.lang} ${scheme}: brand colours and logo, no page scroll from 360 px to desktop`, async ({ browser }) => {
      const colours = brand();
      for (const width of [360, 768, 1280]) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        expect(await noPageScroll(page), `horizontal page scroll at ${width} px`).toBe(true);
        expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe(colours[scheme]);
        const logo = await page.locator('header.site picture img').evaluate((img) => img.currentSrc);
        expect(logo).toMatch(scheme === 'dark' ? /fahis-logo-gold-transparent-white\.svg$/ : /fahis-logo-gold-transparent\.svg$/);
        for (const s of await page.locator('.scroll').all()) {
          expect(['auto', 'scroll']).toContain(await s.evaluate((el) => getComputedStyle(el).overflowX));
        }
        if (width !== 768) await shot(page, `${p.lang}-${width}-${scheme}`);
        await ctx.close();
      }
    });
  }
}

for (const p of PAGES) {
  for (const scheme of ['light', 'dark']) {
    test(`benchsite AC23 — ${p.lang} ${scheme}: no WCAG A/AA violations (axe)`, async ({ browser }) => {
      const ctx = await browser.newContext({ colorScheme: scheme });
      const page = await ctx.newPage();
      await page.goto(p.url);
      const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
      const v = r.violations.map((x) => `${x.id} (${x.impact}): ${x.nodes.length} × ${x.nodes[0]?.target}`);
      await ctx.close();
      expect(v).toEqual([]);
    });
  }

  test(`benchsite AC23 — ${p.lang}: every control is reachable by Tab with a visible focus ring`, async ({ page }) => {
    await page.goto(p.url);
    const reached = new Set();
    const noRing = [];
    // 400: the coverage table has an info button per cell with details since 2026-12-08.
    for (let i = 0; i < 400; i++) {
      await page.keyboard.press('Tab');
      const f = await page.evaluate(() => {
        const el = document.activeElement;
        if (!el || el === document.body) return null;
        const cs = getComputedStyle(el);
        const ring = (cs.outlineStyle !== 'none' && parseFloat(cs.outlineWidth) > 0) || cs.boxShadow !== 'none';
        const kind = el.matches('button.chip') ? 'chip'
          : el.matches('button[data-runs]') ? 'runs'
          : el.matches('[role="tab"]') ? 'tab'
          : el.matches('.lang-switch') ? 'lang'
          : el.matches('.scroll') ? 'scroll' : el.tagName.toLowerCase();
        return { kind, ring, desc: el.outerHTML.slice(0, 80) };
      });
      if (!f) continue;
      reached.add(f.kind);
      if (!f.ring) noRing.push(f.desc);
    }
    for (const k of ['lang', 'chip', 'runs', 'tab', 'scroll']) expect([...reached], `Tab reaches a ${k}`).toContain(k);
    expect(noRing, 'focused elements without a visible focus ring').toEqual([]);
  });
}

test.describe('network', () => {
  test.skip(!process.env.QA_NET, 'link check: qa runs it with QA_NET=1 (needs the internet)');
  test('benchsite AC24 — every external link on both pages resolves', async ({ page, request }) => {
    test.setTimeout(300_000);
    const urls = new Set();
    for (const p of PAGES) {
      await page.goto(p.url);
      for (const h of await page.locator('a[href^="http"]').evaluateAll((as) => as.map((a) => a.href))) urls.add(h.split('#')[0]);
    }
    expect(urls.size).toBeGreaterThan(10);
    const bad = [];
    for (const u of [...urls].sort()) {
      let status = 0;
      try {
        status = (await request.get(u, { maxRedirects: 10, timeout: 30_000, headers: { 'User-Agent': 'Mozilla/5.0 (link check)' } })).status();
      } catch (e) {
        status = String(e).slice(0, 80);
      }
      if (!(typeof status === 'number' && status < 400)) bad.push(`${status} ${u}`);
    }
    // A 403/429 from a site that refuses scripted requests is checked once by hand and noted in QA.md.
    expect(bad).toEqual([]);
  });
});

test.describe('published site', () => {
  test.skip(!process.env.QA_LIVE, 'production check: qa runs it with QA_LIVE=1 after devops publishes');
  test('benchsite AC1 — the Pages site is live and the repo Website field points at it', async ({ request }) => {
    for (const u of ['https://pinsay-dev.github.io/fahis/', 'https://pinsay-dev.github.io/fahis/ar/']) {
      expect((await request.get(u)).status(), u).toBe(200);
    }
    const repo = await (await request.get('https://api.github.com/repos/pinsay-dev/fahis')).json();
    expect(repo.homepage || '').toContain('pinsay-dev.github.io/fahis');
  });
});
