// qa's browser checks of the coverage-table revision (2026-12-08): cell details behind an info button (popover)
// and the "Where Fahis is ahead" section. Only what a browser decides is here: JavaScript on and off, hover, keyboard
// focus, tap, Escape, placement in left-to-right and right-to-left, both colour schemes, widths. Static facts (which
// cells, names, ids, sources, numbers) are checked by the Go tests in ../coverage_unknowns_test.go.
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const PAGES = [
  { lang: 'en', url: './v1/' },
  { lang: 'ar', url: './ar/v1/' },
];
const EVIDENCE = process.env.QA_EVIDENCE;
const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];

const json = (rel) => JSON.parse(fs.readFileSync(new URL(`../../../../docs/benchmark/${rel}`, import.meta.url), 'utf8'));
const COPY = { en: json('copy.en.json'), ar: json('copy.ar.json') };
const COVERAGE = json('coverage.json');

// The crowded cell quoted when this change was asked for: Fahis, Smart TV (a note and a support level).
const FAHIS = COVERAGE.entries.find((e) => e.id === 'fahis');
const TV_COL = COVERAGE.attributes.findIndex((a) => a.id === 'smart_tv') + 1; // td index (1-based) in the row
const tvName = (lang) => `${COPY[lang]['cov.details']}: ${FAHIS.name}${lang === 'ar' ? '، ' : ', '}${COPY[lang]['cov.attr.smart_tv']}`;
const tvNote = (lang) => (lang === 'ar' && FAHIS.cells.smart_tv.text_ar) || FAHIS.cells.smart_tv.text_en;

async function shot(page, name, clip) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await page.screenshot({ path: path.join(EVIDENCE, `coverage-unknowns-${name}.png`), ...(clip ? { clip } : {}) });
}

async function noPageScroll(page) {
  return page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
}

// The Fahis smart-TV info button and the popover it opens.
async function tvDetails(page, lang) {
  const btn = page.locator(`#coverage tr[data-entry="fahis"] td:nth-of-type(${TV_COL}) button.info-btn`);
  await expect(btn).toHaveCount(1);
  const id = await btn.getAttribute('popovertarget');
  return { btn, tip: page.locator(`[id="${id}"]`), name: tvName(lang) };
}

// Waits until the page and every scroll box stop moving (the site scrolls smoothly), as a person would before acting.
async function settle(page) {
  let last = '';
  for (let i = 0; i < 40; i++) {
    const now = await page.evaluate(() => [scrollX, scrollY, ...[...document.querySelectorAll('.scroll')].map((s) => s.scrollLeft)].join(','));
    if (now === last) return;
    last = now;
    await page.waitForTimeout(100);
  }
}

async function insideViewport(page, loc) {
  const b = await loc.boundingBox();
  const vw = await page.evaluate(() => document.documentElement.clientWidth);
  const vh = await page.evaluate(() => window.innerHeight);
  return b && b.x >= 0 && b.y >= 0 && b.x + b.width <= vw + 0.5 && b.y + b.height <= vh + 0.5;
}

test.describe('JavaScript off', () => {
  test.use({ javaScriptEnabled: false, viewport: { width: 360, height: 800 } });
  for (const p of PAGES) {
    test(`coverage-unknowns AC4 — ${p.lang} without JavaScript: cells show only values; click, Enter and Space open the details; Escape and a click elsewhere close them`, async ({ page }) => {
      await page.goto(p.url);
      await expect(page.locator('html')).toHaveClass(/no-js/);
      const tips = page.locator('#coverage .tip');
      expect(await tips.count()).toBeGreaterThan(0);
      for (const t of await tips.all()) await expect(t).toBeHidden();
      for (const n of await page.locator('#coverage .note, #coverage .level').all()) await expect(n).toBeHidden();

      const { btn, tip, name } = await tvDetails(page, p.lang);
      await expect(btn).toBeVisible();
      await expect(btn).toHaveAccessibleName(name);
      await expect(btn).toHaveAccessibleDescription(new RegExp(tvNote(p.lang).slice(0, 12).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));

      await btn.click();
      await expect(tip).toBeVisible();
      await expect(tip).toContainText(tvNote(p.lang));
      await expect(tip.locator('.level')).toBeVisible();
      expect(await insideViewport(page, tip), 'details inside the viewport').toBe(true);
      expect(await noPageScroll(page), 'no page scroll with the details open').toBe(true);
      await page.keyboard.press('Escape');
      await expect(tip).toBeHidden();

      await btn.focus();
      await page.keyboard.press('Enter');
      await expect(tip).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(tip).toBeHidden();
      await btn.focus();
      await page.keyboard.press('Space');
      await expect(tip).toBeVisible();
      await page.locator('h1').click();
      await expect(tip).toBeHidden();
    });
  }
});

for (const js of [false, true]) {
  test.describe(`phone, JavaScript ${js ? 'on' : 'off'}`, () => {
    test.use({ javaScriptEnabled: js, hasTouch: true, isMobile: true, viewport: { width: 360, height: 800 } });
    for (const p of PAGES) {
      test(`coverage-unknowns AC4 — ${p.lang} on a phone, JavaScript ${js ? 'on' : 'off'}: a tap opens the details, a tap elsewhere closes them`, async ({ page }) => {
        await page.goto(p.url);
        const { btn, tip } = await tvDetails(page, p.lang);
        const box = await btn.boundingBox();
        expect(Math.min(box.width, box.height), 'info button target at least 24 px').toBeGreaterThanOrEqual(24);
        await btn.tap();
        await expect(tip).toBeVisible();
        await expect(tip).toContainText(tvNote(p.lang));
        expect(await insideViewport(page, tip), 'details inside the viewport').toBe(true);
        expect(await noPageScroll(page)).toBe(true);
        await page.locator('h1').tap();
        await expect(tip).toBeHidden();
      });
    }
  });
}

test.describe('phone, JavaScript on, toggle', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 360, height: 800 } });
  for (const p of PAGES) {
    test(`coverage-unknowns AC4 — ${p.lang} on a phone with JavaScript: a second tap on the info button closes the details`, async ({ page }) => {
      await page.goto(p.url);
      const { btn, tip } = await tvDetails(page, p.lang);
      await btn.scrollIntoViewIfNeeded();
      await settle(page);
      await btn.tap();
      await expect(tip).toBeVisible();
      await page.waitForTimeout(300);
      await btn.tap({ force: true });
      await expect(tip).toBeHidden();
    });
  }
});

// Reviewer's case (REVIEW-feature-glm, 2026-12-08): Tab from the top of the page with no pause between presses; the
// first info button's details opened by focus stay open once the smooth scroll that reveals it has settled.
test.describe('JavaScript on, phone width, fast Tab', () => {
  test.use({ viewport: { width: 360, height: 800 } });
  for (const p of PAGES) {
    test(`coverage-unknowns AC4 — ${p.lang} with JavaScript at 360 px: fast Tab from the top onto the first info button keeps its details open after the scroll`, async ({ page }) => {
      await page.goto(p.url);
      let id = null;
      for (let i = 0; i < 400 && !id; i++) {
        await page.keyboard.press('Tab');
        id = await page.evaluate(() => (document.activeElement?.classList.contains('info-btn') ? document.activeElement.getAttribute('popovertarget') : null));
      }
      expect(id, 'Tab reaches an info button').toBeTruthy();
      await settle(page);
      await page.waitForTimeout(300);
      const tip = page.locator(`[id="${id}"]`);
      await expect(tip, 'details still open after the scroll settled').toBeVisible();
      const st = await page.evaluate(() => {
        const r = document.activeElement.getBoundingClientRect();
        return { top: r.top, bottom: r.bottom, vh: innerHeight };
      });
      expect(st.top >= 0 && st.bottom <= st.vh, `info button in view ${JSON.stringify(st)}`).toBe(true);
      expect(await insideViewport(page, tip), 'details inside the viewport').toBe(true);
    });
  }
});

test.describe('JavaScript on, desktop', () => {
  test.use({ viewport: { width: 1280, height: 900 } });
  for (const p of PAGES) {
    test(`coverage-unknowns AC4 — ${p.lang} with JavaScript: hover opens the details next to the button, they stay open under the pointer, leaving closes them`, async ({ page }) => {
      await page.goto(p.url);
      const { btn, tip } = await tvDetails(page, p.lang);
      await btn.scrollIntoViewIfNeeded();
      await settle(page);
      await btn.hover();
      await expect(tip).toBeVisible();
      const b = await btn.boundingBox();
      const t = await tip.boundingBox();
      const vw = await page.evaluate(() => document.documentElement.clientWidth);
      // Under the button (or above it when there is no room), aligned to its start edge unless kept inside the viewport.
      const below = t.y - (b.y + b.height);
      const above = b.y - (t.y + t.height);
      expect((below >= -1 && below <= 16) || (above >= -1 && above <= 16), `details next to the button (gap below ${below}, above ${above})`).toBe(true);
      if (p.lang === 'ar') {
        expect(Math.abs(t.x + t.width - (b.x + b.width)) <= 2 || t.x <= 9, 'RTL: details aligned to the button\'s right edge').toBe(true);
      } else {
        expect(Math.abs(t.x - b.x) <= 2 || t.x + t.width >= vw - 9, 'LTR: details aligned to the button\'s left edge').toBe(true);
      }
      expect(await insideViewport(page, tip)).toBe(true);
      // WCAG 1.4.13: the pointer can move onto the details without them closing.
      await page.mouse.move(t.x + t.width / 2, t.y + t.height / 2, { steps: 8 });
      await page.waitForTimeout(500);
      await expect(tip).toBeVisible();
      await page.mouse.move(5, 895, { steps: 4 });
      await expect(tip).toBeHidden({ timeout: 2_000 });
    });

    test(`coverage-unknowns AC4 — ${p.lang} with JavaScript: Tab onto the info button opens its details, Escape closes them, focus stays`, async ({ page }) => {
      await page.goto(p.url);
      const { btn, tip, name } = await tvDetails(page, p.lang);
      await expect(btn).toHaveAccessibleName(name);
      const target = await btn.getAttribute('popovertarget');
      // Start on the row's tool link, with the row in view, and Tab along the row at a person's pace.
      await btn.scrollIntoViewIfNeeded();
      await settle(page);
      await page.locator('#coverage tr[data-entry="fahis"] th a').focus();
      await settle(page);
      let reached = false;
      for (let i = 0; i < 12 && !reached; i++) {
        await page.keyboard.press('Tab');
        await settle(page);
        reached = await page.evaluate((id) => document.activeElement?.getAttribute('popovertarget') === id, target);
      }
      expect(reached, 'Tab reaches the info button').toBe(true);
      await expect(tip).toBeVisible();
      expect(await insideViewport(page, tip)).toBe(true);
      await page.keyboard.press('Escape');
      await expect(tip).toBeHidden();
      expect(await page.evaluate((id) => document.activeElement?.getAttribute('popovertarget') === id, target)).toBe(true);
    });

    test(`coverage-unknowns AC4 — ${p.lang} with JavaScript: Tab onto an info button at the bottom edge scrolls it into view and its details stay open`, async ({ page }) => {
      await page.goto(p.url);
      const { btn, tip } = await tvDetails(page, p.lang);
      const target = await btn.getAttribute('popovertarget');
      // The button's row sits on the bottom edge of the window: half of the button is out of view.
      await page.evaluate((id) => {
        const b = document.querySelector(`[popovertarget="${id}"]`).getBoundingClientRect();
        window.scrollBy({ top: b.top + b.height / 2 - window.innerHeight, behavior: 'instant' });
      }, target);
      await settle(page);
      // Focus the control just before it without scrolling, then Tab: the browser scrolls the button into view.
      await page.evaluate((id) => {
        const all = [...document.querySelectorAll('#coverage a[href], #coverage button')];
        const i = all.findIndex((el) => el.getAttribute('popovertarget') === id);
        all[i - 1].focus({ preventScroll: true });
      }, target);
      await page.keyboard.press('Tab');
      await settle(page);
      expect(await page.evaluate((id) => document.activeElement?.getAttribute('popovertarget') === id, target), 'focus on the info button').toBe(true);
      await expect(tip, 'details stay open after the focus scrolled the button into view').toBeVisible();
      expect(await insideViewport(page, tip)).toBe(true);
    });

    // Spec change 2026-12-08 (lead, T04): with JavaScript the button toggles, as it does without.
    test(`coverage-unknowns AC4 — ${p.lang} with JavaScript: a second click closes details opened by click; Enter on a focus-opened tip pins it, the next Enter closes it`, async ({ page }) => {
      await page.goto(p.url);
      const { btn, tip } = await tvDetails(page, p.lang);
      await btn.scrollIntoViewIfNeeded();
      await settle(page);
      await btn.click();
      await expect(tip).toBeVisible();
      await btn.click();
      await expect(tip).toBeHidden();
      await btn.click();
      await expect(tip).toBeVisible();
      await btn.click();
      await expect(tip).toBeHidden();
      // Keyboard: focus opens, Enter pins (stays open), the next Enter closes, Space opens again, Space closes.
      await page.locator('h1').click();
      await btn.evaluate((b) => b.blur());
      const target = await btn.getAttribute('popovertarget');
      await page.evaluate((id) => {
        const all = [...document.querySelectorAll('#coverage a[href], #coverage button')];
        all[all.findIndex((el) => el.getAttribute('popovertarget') === id) - 1].focus();
      }, target);
      await page.keyboard.press('Tab');
      await settle(page);
      await expect(tip, 'focus opens the details').toBeVisible();
      await page.keyboard.press('Enter');
      await expect(tip, 'first Enter on a focus-opened tip keeps it open').toBeVisible();
      await page.keyboard.press('Enter');
      await expect(tip, 'second Enter closes it').toBeHidden();
      await page.keyboard.press('Space');
      await expect(tip, 'Space opens it again').toBeVisible();
      await page.keyboard.press('Space');
      await expect(tip, 'Space closes it').toBeHidden();
      expect(await page.evaluate((id) => document.activeElement?.getAttribute('popovertarget') === id, target), 'focus stays on the button').toBe(true);
    });

    test(`coverage-unknowns AC5 — ${p.lang}: source links stay visible outside the details and come next in the tab order`, async ({ page }) => {
      await page.goto(p.url);
      expect(await page.locator('#coverage .tip a').count(), 'no link inside the details').toBe(0);
      const sources = page.locator('#coverage a.source');
      expect(await sources.count()).toBeGreaterThan(0);
      for (const s of await sources.all()) await expect(s).toBeVisible();
      // A cell with details and a source: the info button, then its source link.
      const td = page.locator('#coverage td').filter({ has: page.locator('button.info-btn') }).filter({ has: page.locator('a.source') }).first();
      const btn = td.locator('button.info-btn');
      await btn.focus();
      await page.keyboard.press('Tab');
      expect(await td.locator('a.source').evaluate((a) => a === document.activeElement), 'Tab from the info button goes to its source link').toBe(true);
    });
  }
});

for (const p of PAGES) {
  for (const scheme of ['light', 'dark']) {
    test(`coverage-unknowns AC4 — ${p.lang} ${scheme}: open details read in the page's direction, in contrast, inside the viewport, no page scroll at 360 and 1280 px`, async ({ browser }) => {
      for (const width of [360, 1280]) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 800 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        const { btn, tip } = await tvDetails(page, p.lang);
        await btn.scrollIntoViewIfNeeded();
        await settle(page);
        await btn.click();
        await expect(tip).toBeVisible();
        const st = await tip.evaluate((el) => {
          const cs = getComputedStyle(el);
          return { dir: cs.direction, bg: cs.backgroundColor, fg: cs.color };
        });
        expect(st.dir).toBe(p.lang === 'ar' ? 'rtl' : 'ltr');
        expect(st.bg, 'details have a background').not.toMatch(/rgba\(0, 0, 0, 0\)|transparent/);
        expect(st.bg).not.toBe(st.fg);
        expect(await insideViewport(page, tip), `details inside the viewport at ${width} px`).toBe(true);
        expect(await noPageScroll(page), `no page scroll at ${width} px`).toBe(true);
        const r = await new AxeBuilder({ page }).include('#coverage').withTags(WCAG).analyze();
        expect(r.violations.map((x) => `${x.id} (${x.impact}): ${x.nodes.length} × ${x.nodes[0]?.target}`)).toEqual([]);
        await shot(page, `${p.lang}-${scheme}-${width}-details`);
        await ctx.close();
      }
    });
  }
}

for (const p of PAGES) {
  test(`coverage-unknowns AC6 — ${p.lang}: where Fahis is ahead is visible at load, between not-ahead and coverage, reachable from the nav`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const lim = page.locator('#limits');
    const str = page.locator('#strengths');
    await expect(lim).toBeVisible();
    await expect(str).toBeVisible();
    expect(await str.locator('details').count()).toBe(0);
    const items = str.locator('li');
    expect(await items.count()).toBeGreaterThanOrEqual(4);
    for (const it of await items.all()) await expect(it).toBeVisible();
    const [l, s, c] = [await lim.boundingBox(), await str.boundingBox(), await page.locator('#coverage').boundingBox()];
    // Since 2026-12-08 (SPEC 2026-12-08-fahis-site-readable AC5) the two sit side by side from 960 px, not-ahead at
    // the inline start; stacked below that, not-ahead first.
    if (Math.abs(l.y - s.y) <= 2) {
      if (p.lang === 'ar') expect(l.x).toBeGreaterThan(s.x);
      else expect(l.x).toBeLessThan(s.x);
    } else {
      expect(l.y).toBeLessThan(s.y);
    }
    expect(s.y).toBeLessThan(c.y);
    const link = page.locator('header.site nav a[href="#strengths"]');
    await expect(link).toBeVisible();
    await link.click();
    await expect(page).toHaveURL(/#strengths$/);
    await expect(str.locator('h2')).toBeInViewport();
  });

  for (const scheme of ['light', 'dark']) {
    test(`coverage-unknowns AC6 — ${p.lang} ${scheme}: ahead is no more prominent than not-ahead, at 360 and 1280 px`, async ({ browser }) => {
      for (const width of [360, 1280]) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        const look = (sel) => page.locator(sel).evaluate((el) => {
          const cs = getComputedStyle(el);
          const h = getComputedStyle(el.querySelector('h2'));
          const li = getComputedStyle(el.querySelector('li'));
          return {
            h2: [h.fontSize, h.fontWeight, h.lineHeight].join(' '),
            li: [li.fontSize, li.fontWeight].join(' '),
            box: [cs.paddingTop, cs.paddingInlineStart, cs.borderTopWidth, cs.borderInlineStartWidth, cs.borderRadius, cs.backgroundColor].join(' '),
          };
        });
        expect(await look('#strengths'), `#strengths looks like #limits at ${width} px`).toEqual(await look('#limits'));
        expect(await noPageScroll(page)).toBe(true);
        const r = await new AxeBuilder({ page }).include('#limits').include('#strengths').withTags(WCAG).analyze();
        expect(r.violations.map((x) => `${x.id} (${x.impact}): ${x.nodes.length} × ${x.nodes[0]?.target}`)).toEqual([]);
        if (EVIDENCE) {
          // A viewport tall enough for both sections, then a clip from the top of #limits to the end of #strengths.
          const b = await page.locator('#strengths').boundingBox();
          await page.setViewportSize({ width, height: Math.ceil(b.y + b.height + 20) });
          const l2 = await page.locator('#limits').boundingBox();
          const s2 = await page.locator('#strengths').boundingBox();
          await shot(page, `${p.lang}-${scheme}-${width}-ahead`, { x: 0, y: l2.y - 8, width, height: s2.y + s2.height - l2.y + 16 });
        }
        await ctx.close();
      }
    });
  }
}
