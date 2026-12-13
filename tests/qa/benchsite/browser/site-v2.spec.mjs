// qa's browser checks of the v2 benchmark site (2026-12-09-fahis-site-v2, PLAN.md AC1–AC8): what only a browser
// shows — requests, fonts, motion, popovers and <details>, widths, colour schemes, keyboard focus, axe, the language
// switch, the v1 backup still working. What the files say (structure, numbers, links) is checked in Go by
// ../site_v2_test.go. Local by default (python serves docs/); live with QA_BASE_URL=https://pinsay-dev.github.io/fahis/.
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';
import { FONT_BASE, LIVE, fam, ARABIC_STACK, isFontRequest, isAllowedFont } from './fonts.mjs';

const EVIDENCE = process.env.QA_EVIDENCE;
const json = (rel) => JSON.parse(fs.readFileSync(new URL(`../../../../docs/benchmark/${rel}`, import.meta.url), 'utf8'));
const COPY = { en: json('copy.en.json'), ar: json('copy.ar.json') };
const OTHER = { en: 'ar', ar: 'en' };

const KINDS = ['home', 'results', 'compare'];
const urlOf = (kind, lang) => `./${lang === 'ar' ? 'ar/' : ''}${kind === 'home' ? '' : `${kind}/`}`;
const PAGES = KINDS.flatMap((kind) => ['en', 'ar'].map((lang) => ({ kind, lang, url: urlOf(kind, lang) })));
const pathOf = (kind, lang) => urlOf(kind, lang).slice(1); // "/ar/results/"

const collapse = (s) => (s || '').replace(/\s+/g, ' ').trim();
const plain = (s) => collapse((s || '').replace(/<[^>]*>/g, ' ').replace(/\{\{[^}]*\}\}/g, ' '));

async function shot(page, name) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await page.screenshot({ path: path.join(EVIDENCE, `site-v2-${name}.png`), fullPage: true });
}

async function noPageScroll(page) {
  return page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
}

// ---------------------------------------------------------------------------------------------------------------
// AC1: the v1 backup still works where it moved.

// Since 2026-12-13-fahis-benchmark-growth-review (F4) no v2 page links v1; v1 stays at /v1/ (growth-review AC6).
test('site-v2 AC1 — v1 at /v1/ (no longer linked from the v2 footer): its script, tabs and language switch still work between the v1 pages', async ({ page }) => {
  await page.goto('./');
  await expect(page.locator('footer a[href*="v1/"]')).toHaveCount(0);
  await page.goto('./v1/');
  await expect(page).toHaveURL(/\/v1\/$/);
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await expect(page.locator('meta[name="robots"]')).toHaveAttribute('content', 'noindex');
  await expect(page.locator('html')).not.toHaveClass(/no-js/); // site.js ran
  const tabs = page.locator('article.round').first().locator(':scope > div[role=tablist] > button[role=tab]');
  expect(await tabs.count()).toBeGreaterThan(1);
  await tabs.nth(1).click();
  await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true');
  await page.locator('header.site .lang-switch').click();
  await expect(page).toHaveURL(/\/ar\/v1\/(#.*)?$/);
  await page.locator('header.site .lang-switch').click();
  await expect(page).toHaveURL(/\/v1\/\?lang=en(#.*)?$/);
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
});

test.describe('v1, Arabic browser', () => {
  test.use({ locale: 'ar-EG' });
  test('site-v2 AC1 — an Arabic browser opening v1 lands on ar/v1/', async ({ page }) => {
    await page.goto('./v1/');
    await expect(page).toHaveURL(/\/ar\/v1\/$/);
    await expect(page.locator('html')).toHaveAttribute('lang', 'ar');
  });
  test('site-v2 AC2 — the v2 home page does not redirect (no script): an Arabic browser stays where it is sent', async ({ page }) => {
    await page.goto('./');
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(page).toHaveURL(/\/fahis\/$|:\d+\/$/);
  });
});

// ---------------------------------------------------------------------------------------------------------------
// AC3: the home page reads top-down; the hero links work.

for (const lang of ['en', 'ar']) {
  test(`site-v2 AC3 — ${lang}: header items in reading order, See the benchmark goes to #numbers, Get started to the quick start`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(urlOf('home', lang));
    const header = page.locator('header').first();
    // GitHub second since 2026-12-13-fahis-benchmark-growth-review (F9).
    const names = [plain(COPY[lang]['v2.nav.benchmark']), 'GitHub', plain(COPY[lang]['v2.nav.compare']), plain(COPY[lang]['v2.nav.docs'])];
    const xs = [];
    for (const n of names) {
      const l = header.getByRole('link', { name: n, exact: true });
      await expect(l, n).toBeVisible();
      const b = await l.boundingBox();
      xs.push(b.x);
    }
    const sorted = [...xs].sort((a, b) => (lang === 'ar' ? b - a : a - b));
    expect(xs, 'nav order follows the reading direction').toEqual(sorted);
    await expect(header.locator('.lang-switch')).toBeVisible();
    // The hero, its two links and the sample are on the first screen.
    const hero = page.locator('main section').first();
    await expect(hero.locator('h1')).toBeInViewport();
    const start = hero.getByRole('link', { name: plain(COPY[lang]['v2.hero.start']) });
    await expect(start).toBeInViewport();
    expect(await start.getAttribute('href')).toBe(`https://github.com/pinsay-dev/fahis/blob/main/docs/${lang}/quick-start.md`);
    await expect(hero.locator('pre.sample')).toHaveCSS('direction', 'ltr');
    await hero.getByRole('link', { name: plain(COPY[lang]['v2.hero.numbers']) }).click();
    await expect(page).toHaveURL(/#numbers$/);
    await expect(page.locator('#numbers h2')).toBeInViewport();
    // The sticky header does not cover the section heading it jumped to.
    const hb = await header.boundingBox();
    const h2 = await page.locator('#numbers h2').boundingBox();
    expect(h2.y, '#numbers heading below the sticky header').toBeGreaterThanOrEqual(hb.y + hb.height - 1);
  });

  test(`site-v2 AC3 — ${lang}: at 360 px the header keeps the language switch and fits`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(urlOf('home', lang));
    await expect(page.locator('header .lang-switch').first()).toBeVisible();
    await expect(page.locator('header').first().getByRole('link', { name: plain(COPY[lang]['v2.nav.benchmark']), exact: true })).toBeVisible();
    expect(await noPageScroll(page)).toBe(true);
  });
}

// ---------------------------------------------------------------------------------------------------------------
// AC4: fast — no script, nothing from another host except the Thmanyah files on pinsay.dev, no long motion.

for (const p of PAGES) {
  test(`site-v2 AC4 — ${p.lang} ${p.kind}: no script, no request leaves the site except Thmanyah from ${FONT_BASE}, no motion over 0.2 s`, async ({ page, baseURL }) => {
    const reqs = [];
    page.on('request', (r) => reqs.push(r.url()));
    await page.goto(p.url, { waitUntil: 'networkidle' });
    await page.evaluate(() => document.fonts.ready);
    const origin = new URL(baseURL).origin;
    // The one external origin is FONT_BASE, and only for its three Thmanyah files (2026-12-13-fahis-thmanyah-fonts).
    expect(reqs.filter((u) => !u.startsWith(origin) && !u.startsWith('data:') && !isAllowedFont(u)), 'requests to another host').toEqual([]);
    // JSON-LD data blocks are allowed since 2026-12-13-fahis-benchmark-growth-review (growth-review AC10).
    expect(await page.evaluate(() => [...document.scripts].filter((s) => s.type !== 'application/ld+json').length), 'script elements').toBe(0);
    // Font files come only from FONT_BASE (none from the site itself); an English page fetches one only for Arabic
    // text in its content (unicode-range: <span lang="ar">); the language switch uses the system font on English pages.
    const fontReqs = reqs.filter(isFontRequest);
    for (const u of fontReqs) expect(isAllowedFont(u), `font file ${u}`).toBe(true);
    if (p.lang === 'en' && (await page.locator('[lang="ar"]:not(.lang-switch)').count()) === 0) expect(fontReqs, 'font files on an English page with no Arabic text').toEqual([]);
    const longest = await page.evaluate(() => {
      const secs = (v) => v.split(',').map((x) => (x.trim().endsWith('ms') ? parseFloat(x) / 1000 : parseFloat(x)) || 0);
      let worst = { s: 0, el: '' };
      for (const el of [document.documentElement, ...document.querySelectorAll('*')]) {
        for (const pseudo of [null, '::before', '::after']) {
          const cs = getComputedStyle(el, pseudo);
          const s = Math.max(...secs(cs.transitionDuration), ...secs(cs.animationDuration));
          if (s > worst.s) worst = { s, el: el.tagName + (el.className ? '.' + el.className : '') + (pseudo || '') };
        }
      }
      return worst;
    });
    expect(longest.s, `longest transition/animation (${longest.el})`).toBeLessThanOrEqual(0.2);
    expect(await page.evaluate(() => document.getAnimations().length), 'running animations').toBe(0);
  });
}

// ---------------------------------------------------------------------------------------------------------------
// AC5: detail one click away.

for (const lang of ['en', 'ar']) {
  test(`site-v2 AC5 — ${lang}: results tables sit in closed <details> that open with one click, without JavaScript`, async ({ browser, baseURL }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, baseURL });
    const page = await ctx.newPage();
    await page.goto(urlOf('results', lang));
    // The AI-authoring sample viewer shows its samples side by side, open by design (PLAN B6; ai-authoring AC26).
    const det = page.locator('#rounds details:not(.sample-tool)');
    const n = await det.count();
    expect(n).toBeGreaterThan(0);
    for (let i = 0; i < n; i++) expect(await det.nth(i).evaluate((d) => d.open), `details ${i} closed at load`).toBe(false);
    expect(await page.locator('#rounds details table').count(), 'tables are in the HTML').toBeGreaterThan(n - 1);
    await det.first().locator('summary').click();
    await expect(det.first().locator('table').first()).toBeVisible();
    for (const id of ['conditions', 'verdict', 'rounds', 'method']) await expect(page.locator(`#${id}`)).toBeVisible();
    await ctx.close();
  });

  test(`site-v2 AC5 — ${lang}: every coverage note opens from its ⓘ button without JavaScript and closes with Escape`, async ({ browser, baseURL }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, baseURL });
    const page = await ctx.newPage();
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(urlOf('compare', lang));
    const btns = page.locator('#coverage .info-btn');
    const n = await btns.count();
    expect(n).toBeGreaterThan(0);
    for (let i = 0; i < n; i++) {
      const b = btns.nth(i);
      const tip = page.locator(`[id="${await b.getAttribute('popovertarget')}"]`);
      await b.scrollIntoViewIfNeeded();
      await b.click();
      await expect(tip, `note ${i} opens`).toBeVisible();
      expect(collapse(await tip.innerText()).length).toBeGreaterThan(0);
      await page.keyboard.press('Escape');
      await expect(tip, `note ${i} closes`).toBeHidden();
    }
    await expect(page.locator('#coverage a.source').first()).toBeVisible();
    // The legend moved to #reading in 2026-12-13-fahis-benchmark-growth-review (PLAN: "it moved to #reading").
    await expect(page.locator('#reading .cov-legend')).toBeVisible();
    await ctx.close();
  });
}

// ---------------------------------------------------------------------------------------------------------------
// AC7: quality bars — axe in both schemes, no page scroll, focus visible, RTL in Thmanyah Sans, same without JavaScript.

for (const p of PAGES) {
  for (const scheme of ['light', 'dark']) {
    test(`site-v2 AC7 — ${p.lang} ${p.kind} ${scheme}: axe finds no violations; no page scroll from 360 to 1440 px`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme });
      for (const width of [360, 390, 768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(p.url);
        expect(await noPageScroll(page), `horizontal page scroll at ${width} px`).toBe(true);
        if (width === 360 || width === 1440) await shot(page, `${p.kind}-${p.lang}-${scheme}-${width}`);
      }
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(p.url);
      if (p.kind === 'results') for (const d of await page.locator('details').all()) await d.evaluate((el) => (el.open = true));
      const r = await new AxeBuilder({ page }).analyze();
      expect(r.violations.map((v) => `${v.id}: ${v.help} (${v.nodes.length}: ${v.nodes.slice(0, 3).map((n) => n.target.join(' ')).join(' | ')})`)).toEqual([]);
    });
  }

  test(`site-v2 AC7 — ${p.lang} ${p.kind}: Tab reaches every visible link and each shows a focus ring`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const visibleLinks = await page.locator('a[href]').evaluateAll((as) => as.filter((a) => a.checkVisibility()).length);
    // One stop per element: the walk ends when focus comes back to an element it already visited (by identity, not
    // by text or position: the compare page's text-less ⓘ buttons share a row and would otherwise collide).
    let reachedLinks = 0;
    const bad = [];
    for (let i = 0; i < 600; i++) {
      await page.keyboard.press('Tab');
      const f = await page.evaluate(() => {
        const el = document.activeElement;
        if (!el || el === document.body) return null;
        window.__qaTabSeen ||= new WeakSet();
        if (window.__qaTabSeen.has(el)) return { again: true };
        window.__qaTabSeen.add(el);
        const cs = getComputedStyle(el);
        const ring = (cs.outlineStyle !== 'none' && parseFloat(cs.outlineWidth) >= 2) || (cs.boxShadow && cs.boxShadow !== 'none');
        return { ring, link: el.tagName === 'A' && el.hasAttribute('href'), tag: el.tagName, label: (el.textContent.trim() || el.getAttribute('aria-label') || '').slice(0, 40) };
      });
      if (!f || f.again) break;
      if (f.link) reachedLinks++;
      if (!f.ring) bad.push(`${f.tag} "${f.label}"`);
    }
    expect(bad, 'focused without a visible ring').toEqual([]);
    expect(reachedLinks, 'links reached by Tab').toBe(visibleLinks);
  });

  test(`site-v2 AC7 — ${p.lang} ${p.kind}: with JavaScript off the page shows the same text`, async ({ browser, page, baseURL }) => {
    await page.goto(p.url);
    const on = collapse(await page.locator('body').innerText());
    const ctx = await browser.newContext({ javaScriptEnabled: false, baseURL });
    const off = await ctx.newPage();
    await off.goto(p.url);
    expect(collapse(await off.locator('body').innerText())).toBe(on);
    await ctx.close();
  });
}

for (const kind of KINDS) {
  test(`site-v2 AC7 — ar ${kind}: right to left in Thmanyah Sans from ${FONT_BASE} (system fallback); the YAML and tables keep their own direction`, async ({ page }) => {
    const fonts = [];
    page.on('request', (r) => { if (isFontRequest(r.url())) fonts.push(r.url()); });
    await page.goto(urlOf(kind, 'ar'), { waitUntil: 'networkidle' });
    await page.evaluate(() => document.fonts.ready);
    await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
    expect(await page.locator('body').evaluate((el) => getComputedStyle(el).direction)).toBe('rtl');
    expect(fam(await page.locator('h1').evaluate((el) => getComputedStyle(el).fontFamily))).toBe(ARABIC_STACK);
    expect(fonts.length, 'Thmanyah requested').toBeGreaterThan(0);
    for (const u of fonts) expect(isAllowedFont(u), `font file ${u}`).toBe(true);
    // Locally the font cannot load (its CORS allows only github.io); on the published site it must.
    if (LIVE) expect(await page.evaluate(() => document.fonts.check('16px "thmanyah sans"', 'عربي'))).toBe(true);
    if (kind === 'home') {
      await expect(page.locator('pre.sample')).toHaveCSS('direction', 'ltr');
      // The matrix's tool column is on the right.
      const th = await page.locator('#compare tbody th').first().boundingBox();
      const td = await page.locator('#compare tbody td').first().boundingBox();
      expect(th.x).toBeGreaterThan(td.x);
      // Bars grow from the right.
      const track = await page.locator('#numbers .bar-track').first().boundingBox();
      const fill = await page.locator('#numbers .bar-fill').first().boundingBox();
      expect(Math.abs(fill.x + fill.width - (track.x + track.width))).toBeLessThanOrEqual(1.5);
    }
  });
}

test('site-v2 AC7 — the current page is marked in the header (aria-current) and looks it', async ({ page }) => {
  for (const [kind, key] of [['results', 'v2.nav.benchmark'], ['compare', 'v2.nav.compare']]) {
    for (const lang of ['en', 'ar']) {
      await page.goto(urlOf(kind, lang));
      const cur = page.locator('header nav a[aria-current="page"]');
      await expect(cur).toHaveCount(1);
      await expect(cur).toHaveText(plain(COPY[lang][key]));
      const other = page.locator('header nav a:not([aria-current])').first();
      expect(await cur.evaluate((el) => getComputedStyle(el).color), `${lang} ${kind}: current item colour`).not.toBe(await other.evaluate((el) => getComputedStyle(el).color));
    }
  }
});

// ---------------------------------------------------------------------------------------------------------------
// AC8: the language switch keeps the page.

for (const p of PAGES) {
  test(`site-v2 AC8 — ${p.lang} ${p.kind}: the language switch opens the same page in the other language`, async ({ page }) => {
    await page.goto(p.url);
    await page.locator('header .lang-switch').first().click();
    await expect(page.locator('html')).toHaveAttribute('lang', OTHER[p.lang]);
    expect(new URL(page.url()).pathname.endsWith(pathOf(p.kind, OTHER[p.lang])), page.url()).toBe(true);
  });
}

test.describe('links on the internet', () => {
  test.skip(!process.env.QA_NET, 'link check: qa runs it with QA_NET=1 (needs the internet)');
  test('site-v2 AC8 — every external link of every v2 page resolves', async ({ page, request }) => {
    test.setTimeout(300_000);
    const urls = new Set();
    for (const p of PAGES) {
      await page.goto(p.url);
      for (const h of await page.locator('a[href^="http"]').evaluateAll((as) => as.map((a) => a.href))) urls.add(h.split('#')[0]);
    }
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
  test('site-v2 AC2 — the live root is v2 in both languages, v1 is live at /v1/ and /ar/v1/ with noindex', async ({ request }) => {
    const site = 'https://pinsay-dev.github.io/fahis/';
    for (const p of PAGES) {
      const r = await request.get(new URL(pathOf(p.kind, p.lang).slice(1), site).href);
      expect(r.status(), `${p.lang} ${p.kind}`).toBe(200);
      const html = await r.text();
      expect(html.replace(/<script type="application\/ld\+json">[\s\S]*?<\/script>/g, ''), `${p.lang} ${p.kind} has no script but JSON-LD`).not.toContain('<script');
      expect(html).not.toContain('name="robots"');
    }
    for (const u of ['v1/', 'ar/v1/']) {
      const r = await request.get(site + u);
      expect(r.status(), u).toBe(200);
      expect(await r.text()).toContain('<meta name="robots" content="noindex">');
    }
    expect((await (await request.get(site)).text())).toContain('class="hero"');
  });
});
