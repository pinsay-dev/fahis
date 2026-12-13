// qa's browser checks for 2026-12-13-fahis-benchmark-growth-review (PLAN.md AC1–AC14): what only a browser shows.
// What the files say (numbers, head tags, JSON-LD, sitemap, links) is checked in Go by ../growth_review_test.go.
// Local by default (python serves docs/); live with QA_BASE_URL=https://pinsay-dev.github.io/fahis/ and QA_LIVE=1.
// Screenshots only where the look is the criterion (Arabic RTL, the phone width) and only when QA_EVIDENCE is set.
import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { PRELOADS, LIVE, isFontRequest, isAllowedFont } from './fonts.mjs';

const EVIDENCE = process.env.QA_EVIDENCE;
const json = (rel) => JSON.parse(fs.readFileSync(new URL(`../../../../docs/benchmark/${rel}`, import.meta.url), 'utf8'));
const COPY = { en: json('copy.en.json'), ar: json('copy.ar.json') };
const KINDS = ['home', 'results', 'compare'];
const urlOf = (kind, lang) => `./${lang === 'ar' ? 'ar/' : ''}${kind === 'home' ? '' : `${kind}/`}`;
const PAGES = KINDS.flatMap((kind) => ['en', 'ar'].map((lang) => ({ kind, lang, url: urlOf(kind, lang) })));
const INSTALL = 'npm i -g @pinsay/fahis && fahis doctor';
const plain = (s) => (s || '').replace(/<[^>]*>/g, ' ').replace(/\{\{[^}]*\}\}/g, ' ').replace(/\s+/g, ' ').trim();

async function shot(page, name) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await page.screenshot({ path: path.join(EVIDENCE, `growth-review-${name}.png`), fullPage: false });
}

// AC13 (F9): on a phone the header keeps Benchmark and GitHub, hides Compare and Docs, and fits.
for (const p of PAGES) {
  test(`growth-review AC13 — ${p.lang} ${p.kind} at 390 px: the header shows Benchmark and GitHub, not Compare or Docs; no page scroll`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(p.url);
    const header = page.locator('header').first();
    await expect(header.getByRole('link', { name: 'GitHub', exact: true })).toBeVisible();
    await expect(header.getByRole('link', { name: plain(COPY[p.lang]['v2.nav.benchmark']), exact: true })).toBeVisible();
    await expect(header.getByRole('link', { name: plain(COPY[p.lang]['v2.nav.compare']), exact: true })).toBeHidden();
    await expect(header.getByRole('link', { name: plain(COPY[p.lang]['v2.nav.docs']), exact: true })).toBeHidden();
    await expect(header.locator('.lang-switch')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no horizontal page scroll').toBe(true);
    if (p.kind === 'home') await shot(page, `header-${p.lang}-390`);
  });
}

// AC12 (F6/F7): the install line reads left to right, whole, inside the viewport (its own box scrolls if needed).
for (const p of PAGES) {
  test(`growth-review AC12 — ${p.lang} ${p.kind}: the install line reads "${INSTALL}" left to right at 390 and 1280 px; the page ends with the call to action`, async ({ page }) => {
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(p.url);
      const pres = page.locator('main pre', { hasText: 'fahis doctor' });
      await expect(pres).toHaveCount(p.kind === 'home' ? 2 : 1);
      for (let i = 0; i < (await pres.count()); i++) {
        const pre = pres.nth(i);
        await expect(pre).toHaveCSS('direction', 'ltr');
        expect((await pre.innerText()).trim()).toBe(INSTALL);
        const box = await pre.boundingBox();
        expect(box.x, 'install line starts inside the viewport').toBeGreaterThanOrEqual(0);
        expect(box.x + box.width, 'install line ends inside the viewport').toBeLessThanOrEqual(width + 1);
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `no page scroll at ${width}`).toBe(true);
      const lastSection = page.locator('main > section').last();
      await expect(lastSection).toHaveClass(/\bcta\b/);
      await expect(lastSection.getByRole('heading', { level: 2 })).toHaveText(plain(COPY[p.lang]['v2.cta.title']));
      if (p.kind === 'home' && p.lang === 'ar' && width === 390) {
        await page.locator('main section.hero pre', { hasText: 'fahis doctor' }).scrollIntoViewIfNeeded();
        await shot(page, 'install-ar-390');
      }
    }
  });
}

// AC13 (F8): the hero's devices line is visible on the first screen.
for (const lang of ['en', 'ar']) {
  test(`growth-review AC13 — ${lang}: the hero says where Fahis is qualified, on the first screen at 390 px`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(urlOf('home', lang));
    const line = page.locator('section.hero .hero-devices');
    await expect(line).toHaveText(plain(COPY[lang]['v2.hero.devices']));
    await expect(line).toBeVisible();
  });
}

// AC14 (F20): Arabic pages preload Thmanyah Regular and Bold, which since 2026-12-13-fahis-thmanyah-fonts round 2 come
// from pinsay.dev (never from the repo); English pages preload nothing. Every font file comes from that origin.
for (const p of PAGES) {
  test(`growth-review AC14 — ${p.lang} ${p.kind}: ${p.lang === 'ar' ? 'preloads the two Thmanyah fonts from pinsay.dev' : 'no font preload'}; font files only from pinsay.dev`, async ({ page }) => {
    const fonts = [];
    page.on('request', (r) => { if (isFontRequest(r.url())) fonts.push(r.url()); });
    await page.goto(p.url, { waitUntil: 'networkidle' });
    await page.evaluate(() => document.fonts.ready);
    const preloads = await page.locator('link[rel="preload"]').evaluateAll((ls) => ls.map((l) => ({ href: l.href, as: l.as, type: l.type, cors: l.crossOrigin })));
    for (const u of fonts) expect(isAllowedFont(u), `font file ${u}`).toBe(true);
    if (p.lang === 'en') {
      expect(preloads, 'preloads on an English page').toEqual([]);
      return;
    }
    expect(preloads.map((l) => l.href)).toEqual(PRELOADS);
    for (const l of preloads) expect(l, 'preload as=font type=font/woff2 crossorigin').toMatchObject({ as: 'font', type: 'font/woff2', cors: 'anonymous' });
    for (const u of PRELOADS) expect(fonts, `${u} requested`).toContain(u);
    if (LIVE) {
      // Each preloaded file is fetched once (a mismatched crossorigin makes the browser fetch it twice) and used.
      // Only live: locally the CORS failure may make the browser retry.
      for (const u of PRELOADS) expect(fonts.filter((f) => f === u).length, `${u} fetched once`).toBe(1);
      const used = await page.evaluate(() => [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family.replace(/["']/g, '')));
      expect(used.some((f) => /thmanyah/i.test(f)), `loaded font faces ${used}`).toBe(true);
    }
  });
}

// AC5 (F10): the jump list takes the reader to each round.
for (const lang of ['en', 'ar']) {
  test(`growth-review AC5 — ${lang} results: each jump link scrolls to its round, newest first`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(urlOf('results', lang));
    const links = page.locator('#rounds nav.round-jump a');
    const n = await links.count();
    expect(n).toBeGreaterThan(1);
    const articles = await page.locator('#rounds article.round').evaluateAll((as) => as.map((a) => a.id));
    expect(await links.evaluateAll((ls) => ls.map((l) => l.getAttribute('href').slice(1)))).toEqual(articles);
    for (let i = 0; i < n; i++) {
      await links.nth(i).click();
      await expect(page.locator(`#${articles[i]} h3`).first()).toBeInViewport();
      await page.goto(urlOf('results', lang));
    }
  });
}

// The published site, after devops publishes (qa runs it with QA_LIVE=1 and QA_BASE_URL set to the site).
test.describe('published site', () => {
  test.skip(!process.env.QA_LIVE, 'production check: qa runs it with QA_LIVE=1 after devops publishes');
  const site = 'https://pinsay-dev.github.io/fahis/';
  test('growth-review AC11 — sitemap.xml and robots.txt are live; every page in the sitemap returns 200', async ({ request }) => {
    const sm = await request.get(site + 'sitemap.xml');
    expect(sm.status()).toBe(200);
    const xml = await sm.text();
    const locs = [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
    expect(locs.length).toBe(6);
    for (const u of locs) expect((await request.get(u)).status(), u).toBe(200);
    const robots = await request.get(site + 'robots.txt');
    expect(robots.status()).toBe(200);
    expect(await robots.text()).toContain(`Sitemap: ${site}sitemap.xml`);
  });
  test('growth-review AC7/AC10 — the live pages carry the cards and the JSON-LD, the og:image is served', async ({ request }) => {
    for (const p of PAGES) {
      const u = new URL(urlOf(p.kind, p.lang).slice(2), site).href;
      const html = await (await request.get(u)).text();
      expect(html, u).toContain('<meta name="twitter:card" content="summary_large_image">');
      expect(html, u).toContain('<script type="application/ld+json">');
      expect(html.replace(/<script type="application\/ld\+json">[\s\S]*?<\/script>/g, ''), u).not.toContain('<script');
      const img = html.match(/<meta property="og:image" content="([^"]+)"/);
      expect(img, `${u} og:image`).not.toBeNull();
      const r = await request.get(img[1]);
      expect(r.status(), img[1]).toBe(200);
    }
  });
});
