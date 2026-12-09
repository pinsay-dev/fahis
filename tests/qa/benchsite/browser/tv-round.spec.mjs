// qa's browser checks of the Android TV round (work 2026-12-06-fahis-android-tv-benchmark, SPEC AC17, PLAN § D14):
// the round's limits are visible without a click, with JavaScript on and off, and with the same weight as the
// results (their text is not smaller than the panels' captions). What the files say (panels, numbers, the limits'
// place in the HTML, separation from the phone rounds) is checked in Go by ../tv_round_test.go.
import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';

const ROUND = '2026-12-06-jellyfin-androidtv';
const EVIDENCE = process.env.QA_EVIDENCE;
const json = (rel) => JSON.parse(fs.readFileSync(new URL(`../../../../docs/benchmark/${rel}`, import.meta.url), 'utf8'));
const COPY = { en: json('copy.en.json'), ar: json('copy.ar.json') };
// A filled {{placeholder}} becomes \u0000: only the text before it is matched on the page.
const plain = (s) => (s || '').replace(/<[^>]*>/g, ' ').replace(/\{\{[^}]*\}\}/g, '\u0000').replace(/\s+/g, ' ').trim();
const limitsOf = (lang) => {
  const out = [];
  for (let i = 1; COPY[lang][`round.${ROUND}.limit.${i}`] !== undefined; i++) out.push(plain(COPY[lang][`round.${ROUND}.limit.${i}`]));
  return out;
};

const PAGES = [
  { name: 'v2 results en', url: './results/', lang: 'en' },
  { name: 'v2 results ar', url: './ar/results/', lang: 'ar' },
  { name: 'v1 en', url: './v1/', lang: 'en' },
  { name: 'v1 ar', url: './ar/v1/', lang: 'ar' },
];

for (const js of [true, false]) {
  test.describe(`JavaScript ${js ? 'on' : 'off'}`, () => {
    test.use({ javaScriptEnabled: js });
    for (const p of PAGES) {
      test(`tv-round AC17 — ${p.name}: the round's limits are visible without a click, as large as the captions`, async ({ page }) => {
        const limits = limitsOf(p.lang);
        expect(limits.length, `copy.${p.lang}.json round.${ROUND}.limit.<n>`).toBeGreaterThanOrEqual(6);
        await page.goto(p.url);
        const art = page.locator(`article#round-${ROUND}`);
        await expect(art).toHaveCount(1);
        await art.scrollIntoViewIfNeeded();
        for (const l of limits) {
          // T14's list: section.round-limits > ul > li (the text before any filled placeholder identifies it).
          const li = art.locator('section.round-limits li', { hasText: l.split('\u0000')[0].slice(0, 40) }).first();
          await expect(li, `limit "${l}"`).toBeVisible();
        }
        const sizes = await art.evaluate((a, first) => {
          const li = [...a.querySelectorAll('li')].find((x) => x.textContent.replace(/\s+/g, ' ').includes(first));
          const cap = a.querySelector('.panel .caption, [role=tabpanel] .caption');
          const fs = (el) => (el ? parseFloat(getComputedStyle(el).fontSize) : NaN);
          return { limit: fs(li), caption: fs(cap) };
        }, limits[0].split('\u0000')[0].slice(0, 40));
        expect(sizes.limit, `limit font ${sizes.limit}px vs caption ${sizes.caption}px`).toBeGreaterThanOrEqual(sizes.caption);
        if (EVIDENCE && js && p.lang === 'ar' && p.url.includes('results')) { // Arabic RTL only (overlay)
          fs.mkdirSync(EVIDENCE, { recursive: true });
          await art.screenshot({ path: path.join(EVIDENCE, `tv-round-${p.lang}.png`) });
        }
      });
    }
  });
}
