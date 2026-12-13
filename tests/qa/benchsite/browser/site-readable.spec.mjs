// qa's browser checks of SPEC 2026-12-08-fahis-site-readable, Part A (AC1–AC18): what only a browser decides.
// Coverage filters, the verdict pair's layout and contrast, icons in right-to-left, the "How Fahis works" player
// (timing with a fake clock, reduced motion, JavaScript off), and the interactive charts (hover and focus readout,
// metric switch, tool highlight, keyboard, RTL, themes). Static facts (which items, data figures, series, icons,
// copy) are checked by the Go tests in ../site_readable_test.go.
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const PAGES = [
  { lang: 'en', url: './v1/' },
  { lang: 'ar', url: './ar/v1/' },
];
const EVIDENCE = process.env.QA_EVIDENCE;
// The site's Arabic font since 2026-12-13-fahis-thmanyah-fonts: the system Arabic fonts, no web font. fam() drops
// quotes and spaces around commas, so it compares the computed font-family with the stylesheet's list.
const fam = (s) => (s || '').replace(/["']/g, '').replace(/\s*,\s*/g, ',').trim();
const ARABIC_STACK = fam('"SF Arabic","Geeza Pro","Noto Sans Arabic","Segoe UI",Tahoma,system-ui,sans-serif');
const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];
const WIDTHS = [360, 390, 768, 960, 1024, 1280, 1440];

const json = (rel) => JSON.parse(fs.readFileSync(new URL(`../../../../docs/benchmark/${rel}`, import.meta.url), 'utf8'));
const COPY = { en: json('copy.en.json'), ar: json('copy.ar.json') };
const COVERAGE = json('coverage.json');
const MEASURED = COVERAGE.entries.filter((e) => e.measured).map((e) => e.id);
const NEEDS = ['no_source', 'smart_tv', 'ai_mcp', 'arabic_rtl', 'ios'];

async function shot(page, name, opts = {}) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await page.screenshot({ path: path.join(EVIDENCE, `site-readable-${name}.png`), ...opts });
}

async function shotOf(page, locator, name) {
  if (!EVIDENCE) return;
  fs.mkdirSync(EVIDENCE, { recursive: true });
  await locator.screenshot({ path: path.join(EVIDENCE, `site-readable-${name}.png`) });
}

async function noPageScroll(page) {
  return page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
}

const collapse = (s) => (s || '').replace(/\s+/g, ' ').trim();

// WCAG contrast of an element's colour (or its SVG stroke = currentColor) on its effective background.
async function contrastOf(locator) {
  return locator.evaluate((el) => {
    const parse = (c) => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) return null;
      const [r, g, b, a = 1] = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
      return { r, g, b, a };
    };
    const lum = ({ r, g, b }) => {
      const f = (v) => {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    let bg = null;
    for (let n = el; n; n = n.parentElement) {
      const c = parse(getComputedStyle(n).backgroundColor);
      if (c && c.a > 0.99) {
        bg = c;
        break;
      }
    }
    if (!bg) bg = parse(getComputedStyle(document.body).backgroundColor) || { r: 255, g: 255, b: 255 };
    const fg = parse(getComputedStyle(el).color);
    const [a, b] = [lum(fg), lum(bg)].sort((x, y) => y - x);
    return (a + 0.05) / (b + 0.05);
  });
}

// ---------------------------------------------------------------------------------------------------------------
// AC1–AC3: coverage table
for (const p of PAGES) {
  test(`site-readable AC1 — ${p.lang}: the coverage table shows exactly the measured tools`, async ({ page }) => {
    await page.goto(p.url);
    const rows = page.locator('#coverage tr[data-entry]');
    await expect(rows).toHaveCount(MEASURED.length);
    expect(await rows.evaluateAll((rs) => rs.map((r) => r.dataset.entry))).toEqual(MEASURED);
    for (const r of await rows.all()) await expect(r).toBeVisible();
    await expect(page.locator('#coverage .badge')).toHaveCount(0);
  });

  test(`site-readable AC2 — ${p.lang}: no "not measured" anywhere in #coverage, notes and details included`, async ({ page }) => {
    await page.goto(p.url);
    const all = await page.locator('#coverage').evaluate((el) => el.textContent);
    expect(all.toLowerCase()).not.toContain('not measured');
    expect(all.replace(/[ً-ٰٟ]/g, '')).not.toContain('لم يقس');
    await expect(page.locator('#conditions')).toBeVisible();
  });

  test(`site-readable AC3 — ${p.lang}: every combination of need chips leaves the matching rows and the right count`, async ({ page }) => {
    await page.goto(p.url);
    const chips = page.locator('#coverage button.chip[data-need]');
    expect(await chips.evaluateAll((cs) => cs.map((c) => c.dataset.need))).toEqual(NEEDS);
    const rows = page.locator('#coverage tr[data-entry]');
    const needsOf = await rows.evaluateAll((rs) => rs.map((r) => (r.dataset.needs || '').split(/\s+/).filter(Boolean)));
    const count = page.locator('#coverage-count');
    for (let mask = 1; mask < 1 << NEEDS.length; mask++) {
      const want = NEEDS.filter((_, i) => mask & (1 << i));
      for (let i = 0; i < NEEDS.length; i++) {
        const on = (await chips.nth(i).getAttribute('aria-pressed')) === 'true';
        if (on !== want.includes(NEEDS[i])) await chips.nth(i).click();
      }
      const vis = await rows.evaluateAll((rs) => rs.map((r) => r.offsetParent !== null && getComputedStyle(r).display !== 'none'));
      const expected = needsOf.map((n) => want.every((w) => n.includes(w)));
      expect(vis, `rows with ${want.join('+')}`).toEqual(expected);
      const n = expected.filter(Boolean).length;
      expect(collapse(await count.textContent()), `count with ${want.join('+')}`).toMatch(new RegExp(`^${n}(\\D|$)`));
    }
    // Details stay behind the info button with JavaScript on.
    const info = page.locator('#coverage button.info-btn').first();
    await info.click();
    const tip = page.locator(`[id="${await info.getAttribute('popovertarget')}"]`);
    await expect(tip).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(tip).toBeHidden();
  });
}

// ---------------------------------------------------------------------------------------------------------------
// AC4–AC6: the verdict pair
for (const p of PAGES) {
  test(`site-readable AC4 — ${p.lang}: each not-ahead and ahead item shows its icon and a figure that stands out`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    for (const id of ['limits', 'strengths']) {
      const items = page.locator(`#${id} li.point`);
      expect(await items.count()).toBeGreaterThanOrEqual(3);
      for (const it of await items.all()) {
        await expect(it).toBeVisible();
        const ic = await it.locator('svg.icon').first().boundingBox();
        expect(ic && ic.width >= 12 && ic.height >= 12, 'icon rendered at a readable size').toBe(true);
        const fig = it.locator('p.figure');
        if (!(await fig.count())) continue;
        const [f, t] = await Promise.all([
          fig.evaluate((el) => ({ size: parseFloat(getComputedStyle(el).fontSize), weight: +getComputedStyle(el).fontWeight })),
          it.locator('p:not(.figure)').first().evaluate((el) => parseFloat(getComputedStyle(el).fontSize)),
        ]);
        expect(f.size, `figure larger than its sentence in #${id}`).toBeGreaterThanOrEqual(t * 1.3);
        expect(f.weight).toBeGreaterThanOrEqual(600);
      }
    }
  });

  for (const scheme of ['light', 'dark']) {
    test(`site-readable AC5 — ${p.lang} ${scheme}: not-ahead and ahead side by side from 960 px, stacked below, never collapsed, no page scroll`, async ({ browser }) => {
      for (const width of WIDTHS) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        const lim = page.locator('#limits');
        const str = page.locator('#strengths');
        await expect(lim).toBeVisible();
        await expect(str).toBeVisible();
        expect(await lim.evaluate((el) => +getComputedStyle(el).opacity), '#limits not dimmed').toBe(1);
        expect(await lim.locator('li.point:visible').count()).toBe(await lim.locator('li.point').count());
        const [l, s] = [await lim.boundingBox(), await str.boundingBox()];
        if (width >= 960) {
          expect(Math.abs(l.y - s.y), `tops aligned at ${width} px`).toBeLessThanOrEqual(2);
          expect(Math.min(l.width, s.width) / Math.max(l.width, s.width), `equal widths at ${width} px`).toBeGreaterThan(0.9);
          if (p.lang === 'ar') expect(l.x, '#limits at the inline start (right) in RTL').toBeGreaterThan(s.x);
          else expect(l.x, '#limits at the inline start (left)').toBeLessThan(s.x);
        } else {
          expect(s.y, `stacked at ${width} px, #limits first`).toBeGreaterThanOrEqual(l.y + l.height - 1);
        }
        expect(await noPageScroll(page), `horizontal page scroll at ${width} px`).toBe(true);
        // Cues besides colour: each heading has its own icon; the two accents differ.
        const cue = (sel) => page.locator(sel).evaluate((el) => {
          const h = el.querySelector('h2');
          const u = h.querySelector('svg.icon use');
          const cs = getComputedStyle(el);
          return { icon: u && u.getAttribute('href'), text: h.textContent.trim(), accent: cs.borderTopColor + ' ' + cs.borderTopWidth, iconColor: getComputedStyle(h.querySelector('svg.icon')).color };
        });
        const [cl, cs] = [await cue('#limits'), await cue('#strengths')];
        expect(cl.icon && cs.icon && cl.icon !== cs.icon, 'different heading icons').toBe(true);
        expect(cl.text && cs.text && cl.text !== cs.text).toBe(true);
        expect(cl.accent !== cs.accent || cl.iconColor !== cs.iconColor, 'distinct visual accent').toBe(true);
        if (width === 360 || width === 1280) {
          await shotOf(page, page.locator('.verdict'), `${p.lang}-${scheme}-${width}-verdict`);
        }
        await ctx.close();
      }
    });

    test(`site-readable AC6 — ${p.lang} ${scheme}: the verdict pair passes WCAG 2.2 AA; icons ≥ 3:1; mirrored in RTL`, async ({ browser }) => {
      const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width: 1280, height: 900 } });
      const page = await ctx.newPage();
      await page.goto(p.url);
      const r = await new AxeBuilder({ page }).include('#limits').include('#strengths').withTags(WCAG).analyze();
      expect(r.violations.map((x) => `${x.id} (${x.impact}): ${x.nodes.length} × ${x.nodes[0]?.target}`)).toEqual([]);
      for (const ic of await page.locator('#limits svg.icon, #strengths svg.icon').all()) {
        expect(await contrastOf(ic), 'icon contrast on its background').toBeGreaterThanOrEqual(3);
      }
      for (const fig of await page.locator('#limits p.figure, #strengths p.figure').all()) {
        expect(await contrastOf(fig), 'figure text contrast').toBeGreaterThanOrEqual(4.5);
      }
      for (const id of ['limits', 'strengths']) {
        expect(await page.locator(`#${id}`).evaluate((el) => getComputedStyle(el).direction)).toBe(p.lang === 'ar' ? 'rtl' : 'ltr');
        for (const it of await page.locator(`#${id} li.point`).all()) {
          const [ic, h] = [await it.locator('svg.icon').first().boundingBox(), await it.locator('h3').boundingBox()];
          if (p.lang === 'ar') expect(ic.x, 'icon on the right of its title in RTL').toBeGreaterThan(h.x);
          else expect(ic.x, 'icon on the left of its title').toBeLessThan(h.x);
        }
      }
      await ctx.close();
    });
  }
}

// ---------------------------------------------------------------------------------------------------------------
// AC7–AC9: copy, icons, polish
for (const p of PAGES) {
  test(`site-readable AC7 — ${p.lang}: short hero; conditions and method read in full without JavaScript`, async ({ browser }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.goto(p.url);
    const lede = page.locator('#what h1 ~ p').first();
    const lines = await lede.evaluate((el) => Math.round(el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight)));
    expect(lines, 'hero summary lines at 1280 px').toBeLessThanOrEqual(3);
    for (const id of ['conditions', 'method']) {
      await expect(page.locator(`#${id}`)).toBeVisible();
      for (const el of await page.locator(`#${id} li, #${id} p`).all()) {
        expect(await el.evaluate((e) => getComputedStyle(e).display !== 'none' && getComputedStyle(e).visibility !== 'hidden')).toBe(true);
      }
    }
    await ctx.close();
  });

  test(`site-readable AC8 — ${p.lang}: icons come from the site's own sprite and the arrow mirrors in RTL`, async ({ page, baseURL }) => {
    const sprite = [];
    page.on('response', (r) => {
      if (r.url().includes('icons.svg')) sprite.push({ url: r.url(), status: r.status(), type: r.headers()['content-type'] || '' });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    await page.waitForLoadState('networkidle');
    expect(sprite.length, 'the sprite is requested').toBeGreaterThan(0);
    for (const s of sprite) {
      expect(new URL(s.url).origin).toBe(new URL(baseURL).origin);
      expect(s.status).toBe(200);
      expect(s.type).toContain('svg');
    }
    for (const sel of ['#what li.cap svg.icon', '#limits svg.icon', '#strengths svg.icon', '#coverage td[data-value] svg.icon', '[role="tab"] svg.icon']) {
      const icons = page.locator(sel);
      expect(await icons.count(), sel).toBeGreaterThan(0);
      const b = await icons.first().boundingBox();
      expect(b && b.width > 0, `${sel} rendered`).toBe(true);
    }
    const dir = page.locator('#how .icon-dir').first();
    await expect(dir).toBeAttached();
    const t = await dir.evaluate((el) => getComputedStyle(el).transform);
    if (p.lang === 'ar') expect(t, 'arrow mirrored in RTL').toMatch(/^matrix\(-1, 0, 0, 1,/);
    else expect(['none', 'matrix(1, 0, 0, 1, 0, 0)']).toContain(t);
  });

  for (const scheme of ['light', 'dark']) {
    test(`site-readable AC9 — ${p.lang} ${scheme}: no horizontal page scroll from 360 to 1440 px; wide tables scroll in their own box`, async ({ browser }) => {
      for (const width of WIDTHS) {
        const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        await page.goto(p.url);
        expect(await noPageScroll(page), `horizontal page scroll at ${width} px`).toBe(true);
        for (const s of await page.locator('.scroll').all()) {
          expect(['auto', 'scroll']).toContain(await s.evaluate((el) => getComputedStyle(el).overflowX));
        }
        if (width === 360 || width === 1280) await shot(page, `${p.lang}-${scheme}-${width}-page`, { fullPage: true });
        await ctx.close();
      }
    });
  }
}

test('site-readable AC9 — ar: Arabic text uses the system Arabic fonts, no font file', async ({ page }) => {
  const fonts = [];
  page.on('request', (r) => {
    if (/\.(woff2?|ttf|otf|eot)($|\?)/.test(r.url())) fonts.push(r.url());
  });
  await page.goto('./ar/v1/', { waitUntil: 'networkidle' });
  await page.evaluate(() => document.fonts.ready);
  expect(fam(await page.locator('body').evaluate((el) => getComputedStyle(el).fontFamily))).toBe(ARABIC_STACK);
  expect(fonts, 'font files requested').toEqual([]);
});

// ---------------------------------------------------------------------------------------------------------------
// AC10–AC12: How Fahis works
const activeStep = (page) => page.locator('#how .how-step.is-active').evaluateAll((els) => els.map((e) => e.dataset.step));

// The play control's state (SPEC AC11: aria-pressed or a toggled label). The lead chose the label swap (answer to
// d-01m9b3mcgx7jddv1vj631fkew0, 2026-12-08): the name says the action (Pause while playing) and there is no
// aria-pressed, since both at once reads "Pause, pressed".
async function playState(btn, lang) {
  const pressed = await btn.getAttribute('aria-pressed');
  const name = collapse((await btn.getAttribute('aria-label')) || (await btn.textContent()));
  return { pressed, name, playingByName: name === COPY[lang]['how.pause'], pausedByName: name === COPY[lang]['how.play'] };
}

async function expectPlaying(btn, lang, playing, firstName) {
  const s = await playState(btn, lang);
  expect(s.pressed, 'the play control has no aria-pressed (label swap only)').toBeNull();
  expect(playing ? s.playingByName : s.pausedByName, `name "${s.name}" says the action`).toBe(true);
}

for (const p of PAGES) {
  test(`site-readable AC10 — ${p.lang}: How Fahis works sits between the summary and the verdict and shows four steps`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const [w, h, l] = [await page.locator('#what').boundingBox(), await page.locator('#how').boundingBox(), await page.locator('#limits').boundingBox()];
    expect(h.y).toBeGreaterThan(w.y);
    expect(h.y).toBeLessThan(l.y);
    const steps = page.locator('#how li.how-step');
    await expect(steps).toHaveCount(4);
    for (const s of await steps.all()) {
      await expect(s).toBeVisible();
      await expect(s.locator('h3')).toBeVisible();
    }
  });

  test(`site-readable AC11 — ${p.lang}: the animation loops through the steps; Play/Pause and step buttons work by mouse and keyboard`, async ({ page }) => {
    await page.clock.install();
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const how = page.locator('#how');
    await how.scrollIntoViewIfNeeded();
    await page.clock.runFor(500);
    const play = how.locator('button.how-play');
    await expect(play).toBeVisible();
    const firstName = collapse((await play.getAttribute('aria-label')) || (await play.textContent()));
    await expectPlaying(play, p.lang, true, firstName);
    expect(await activeStep(page)).toEqual(['0']);
    // Loops 0 → 1 → 2 → 3 → 0.
    const seen = [];
    for (let i = 0; i < 4; i++) {
      await page.clock.runFor(2800);
      seen.push((await activeStep(page))[0]);
    }
    expect(seen).toEqual(['1', '2', '3', '0']);
    await shotOf(page, how, `${p.lang}-how-playing`);
    // Pause stops it, Play resumes.
    await play.click();
    await expectPlaying(play, p.lang, false, firstName);
    const at = await activeStep(page);
    await page.clock.runFor(8000);
    expect(await activeStep(page)).toEqual(at);
    await play.focus();
    await page.keyboard.press('Enter');
    await expectPlaying(play, p.lang, true, firstName);
    await page.clock.runFor(2900);
    expect(await activeStep(page)).not.toEqual(at);
    // Step buttons: named after their step, jump there and pause.
    const gos = how.locator('button.how-go');
    await expect(gos).toHaveCount(4);
    const titles = await how.locator('li.how-step h3').allTextContents();
    for (let i = 0; i < 4; i++) {
      await expect(gos.nth(i)).toHaveAccessibleName(collapse(titles[i]));
      await gos.nth(i).click();
      expect(await activeStep(page)).toEqual([String(i)]);
      await expect(gos.nth(i)).toHaveAttribute('aria-current', 'step');
      for (let j = 0; j < 4; j++) if (j !== i) await expect(gos.nth(j)).not.toHaveAttribute('aria-current', 'step');
      await expectPlaying(play, p.lang, false, firstName);
    }
    await page.clock.runFor(8000);
    expect(await activeStep(page)).toEqual(['3']);
    await gos.nth(1).focus();
    await page.keyboard.press('Enter');
    expect(await activeStep(page)).toEqual(['1']);
    await gos.nth(2).focus();
    await page.keyboard.press('Space');
    expect(await activeStep(page)).toEqual(['2']);
    // Tab moves between the controls.
    await gos.nth(0).focus();
    await page.keyboard.press('Tab');
    await expect(gos.nth(1)).toBeFocused();
  });

  test(`site-readable AC11 — ${p.lang}: with reduced motion the steps do not play and stay legible; steps still jump`, async ({ browser }) => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce', viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.clock.install();
    await page.goto(p.url);
    const how = page.locator('#how');
    await how.scrollIntoViewIfNeeded();
    const play = how.locator('button.how-play');
    const firstName = collapse((await play.getAttribute('aria-label')) || (await play.textContent()));
    await expectPlaying(play, p.lang, false, firstName);
    const at = await activeStep(page);
    await page.clock.runFor(12000);
    expect(await activeStep(page)).toEqual(at);
    for (const s of await how.locator('li.how-step').all()) {
      await expect(s).toBeVisible();
      const st = await s.evaluate((el) => ({ o: +getComputedStyle(el).opacity, t: getComputedStyle(el).transitionDuration }));
      expect(st.o, 'every step fully legible').toBe(1);
      expect(st.t.split(',').every((d) => parseFloat(d) === 0), `no transition (${st.t})`).toBe(true);
    }
    await how.locator('button.how-go').nth(2).click();
    expect(await activeStep(page)).toEqual(['2']);
    expect(await how.locator('li.how-step.is-active').evaluate((el) => getComputedStyle(el).transform)).toMatch(/^(none|matrix\(1, 0, 0, 1, 0, 0\))$/);
    await ctx.close();
  });

  test(`site-readable AC12 — ${p.lang}: without JavaScript all four steps read as a static list and the controls are hidden`, async ({ browser }) => {
    for (const width of [360, 1280]) {
      const ctx = await browser.newContext({ javaScriptEnabled: false, viewport: { width, height: 900 } });
      const page = await ctx.newPage();
      await page.goto(p.url);
      const steps = page.locator('#how li.how-step');
      await expect(steps).toHaveCount(4);
      for (const s of await steps.all()) {
        await expect(s).toBeVisible();
        await expect(s.locator('h3')).toBeVisible();
        await expect(s.locator('p').first()).toBeVisible();
        expect(await s.evaluate((el) => +getComputedStyle(el).opacity)).toBe(1);
      }
      await expect(page.locator('#how .how-controls')).toBeHidden();
      expect(await noPageScroll(page)).toBe(true);
      await shotOf(page, page.locator('#how'), `${p.lang}-${width}-how-nojs`);
      await ctx.close();
    }
  });

  test(`site-readable AC12 — ${p.lang}: steps run in the reading direction; in Arabic right to left with Arabic labels`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const boxes = [];
    for (const s of await page.locator('#how li.how-step').all()) boxes.push(await s.boundingBox());
    for (let i = 1; i < boxes.length; i++) {
      if (p.lang === 'ar') expect(boxes[i].x, `step ${i + 1} left of step ${i}`).toBeLessThan(boxes[i - 1].x);
      else expect(boxes[i].x, `step ${i + 1} right of step ${i}`).toBeGreaterThan(boxes[i - 1].x);
    }
    if (p.lang === 'ar') {
      for (const t of await page.locator('#how li.how-step').allTextContents()) expect(t).toMatch(/[؀-ۿ]/);
      for (const n of await page.locator('#how button').evaluateAll((bs) => bs.map((b) => b.getAttribute('aria-label') || b.textContent))) {
        expect(n).toMatch(/[؀-ۿ]/);
      }
      await shotOf(page, page.locator('#how'), 'ar-1280-how');
    }
  });
}

// ---------------------------------------------------------------------------------------------------------------
// AC13–AC16: interactive charts

// Reads a bar's value the way the readout must: "x/of", "x of y", or a plain number, from its <data value>s.
const readBar = (bar) => bar.evaluate((b) => {
  const d = [...b.querySelectorAll('.bar-value data')].map((e) => e.value);
  const v = d[0] || '';
  if (v.includes('/')) {
    const [x, of] = v.split('/').map(Number);
    return { x, of };
  }
  return d.length > 1 ? { x: +v, of: +d[1] } : { x: +v, of: null };
});

const latin = (s) => s.replace(/[٠-٩]/g, (c) => String(c.charCodeAt(0) - 0x660)).replace(/[۰-۹]/g, (c) => String(c.charCodeAt(0) - 0x6f0));

// The readout text a bar must produce (PLAN A4): non-Fahis bars compare with Fahis in the same chart; the Fahis bar
// with the best other comparable bar (only bars with its denominator, when it has one); same denominator → difference
// in count, equal plain numbers → same, else ratio (1 decimal, below 1: 2 decimals and `chart.cmp.part`; T06 step 4–6).
// The value text leaves out the bar's own "not comparable" mark, which the comparison says (T06 step 8).
async function expectedReadout(bar, chart, lang) {
  const c = COPY[lang];
  const info = await bar.evaluate((b) => ({
    tool: b.dataset.tool,
    na: b.dataset.na === 'true',
    name: b.querySelector('.bar-label').textContent.trim(),
    value: (() => { const v = b.querySelector('.bar-value').cloneNode(true); v.querySelector('.bar-na')?.remove(); return v.textContent.replace(/\s+/g, ' ').trim(); })(),
  }));
  const head = `${info.name} · ${info.value}`;
  if (info.na) return { head, cmp: c['chart.na'] };
  const better = await chart.getAttribute('data-better');
  const bars = chart.locator('button.bar');
  const others = [];
  for (const o of await bars.all()) {
    const oi = await o.evaluate((b) => ({ tool: b.dataset.tool, na: b.dataset.na === 'true', name: b.querySelector('.bar-label').textContent.trim() }));
    others.push({ ...oi, v: await readBar(o) });
  }
  const a = await readBar(bar);
  let ref = null;
  if (info.tool !== 'fahis') {
    ref = others.find((o) => o.tool === 'fahis' && !o.na) || null;
  } else {
    const score = (o) => (o.v.of ? o.v.x / o.v.of : o.v.x);
    const cand = others.filter((o) => o.tool !== 'fahis' && !o.na && (a.of === null || o.v.of === a.of));
    if (cand.length) ref = cand.reduce((m, o) => ((better === 'higher' ? score(o) > score(m) : score(o) < score(m)) ? o : m));
  }
  if (!ref) return { head, cmp: '' };
  const r = ref.v;
  const fill = (tpl, x) => tpl.replace('{x}', x).replace('{tool}', ref.name);
  if (a.of !== null && r.of !== null && a.of === r.of) {
    const diff = a.x - r.x;
    if (diff === 0) return { head, cmp: fill(c['chart.cmp.same'], '') };
    return { head, cmp: fill(c[diff > 0 ? 'chart.cmp.more' : 'chart.cmp.less'], String(Math.abs(diff))) };
  }
  if (a.of === null && r.of === null && r.x > 0) {
    if (a.x === r.x) return { head, cmp: fill(c['chart.cmp.same'], '') };
    const ratio = a.x / r.x;
    const loc = lang === 'ar' ? 'ar-u-nu-latn' : 'en';
    let x = ratio.toLocaleString(loc, { maximumFractionDigits: ratio < 1 ? 2 : 1 });
    if (ratio > 0 && parseFloat(x.replace(/[^0-9.]/g, '')) === 0) x = Number(ratio.toPrecision(1)).toLocaleString(loc, { maximumSignificantDigits: 1 });
    return { head, cmp: fill(c[ratio < 1 && c['chart.cmp.part'] ? 'chart.cmp.part' : 'chart.cmp.ratio'], x) };
  }
  return { head, cmp: '' };
}

const readoutOf = (bar) => bar.locator('xpath=ancestor::div[contains(concat(" ", normalize-space(@class), " "), " chart ")]/following-sibling::p[contains(@class, "readout")][1]');

async function checkReadout(bar, chart, lang) {
  const ro = readoutOf(bar);
  await expect(ro).toBeVisible();
  const want = await expectedReadout(bar, chart, lang);
  const full = want.cmp ? `${want.head} · ${want.cmp}` : want.head;
  // A readout that was hidden is filled a moment after it shows, so the live region announces it (T06): wait for it.
  // Same digits as the page (Latin), and the exact data-derived comparison (d-01m9b3mcgx7jddv1vj631fkew0, default).
  await expect.poll(async () => collapse(await ro.textContent()), { message: 'readout: tool · value · comparison', timeout: 2000 }).toBe(full);
  const got = collapse(await ro.textContent());
  expect(latin(got)).toBe(got);
  // The tool name starts the line in the reading direction and the value with its unit follows it: in Arabic no part
  // of the text may render on the right of the (Latin) name, or the value reads before the tool, split from its unit.
  const order = await ro.evaluate((o) => {
    const rtl = getComputedStyle(o).direction === 'rtl';
    const s = o.querySelector('strong').getBoundingClientRect();
    const bad = [];
    for (const n of o.childNodes) {
      if (n.nodeType !== Node.TEXT_NODE || !n.textContent.trim()) continue;
      const rg = document.createRange();
      rg.selectNodeContents(n);
      for (const r of rg.getClientRects()) {
        if (r.top >= s.bottom - 1) continue; // a wrapped line is not beside the name
        if (rtl ? r.right > s.left + 1 : r.left < s.right - 1) bad.push(`${Math.round(r.left)}–${Math.round(r.right)}`);
      }
    }
    return { rtl, name: `${Math.round(s.left)}–${Math.round(s.right)}`, bad };
  });
  expect(order.bad, `readout text beside the tool name (${order.name}) on its ${order.rtl ? 'right' : 'left'}: "${got}"`).toEqual([]);
}

// A round's own results tabs and its shown panel: not the sample viewer's tabs inside the AI-authoring panel
// (2026-12-08-fahis-site-readable Part B, T16), which are tabs and tab panels too.
const resultTabs = (art) => art.locator(':scope > div[role="tablist"] > button[role="tab"]');
const resultPanel = (art) => art.locator(':scope > section[role="tabpanel"]:visible');
// A runtime round has a time panel; the AI-authoring round has only its authoring panel.
const RUNTIME_ROUND = 'article.round:has(button[role="tab"][aria-controls$="-time"])';

async function visibleCharts(art) {
  return art.locator('[role="tabpanel"]:visible .chart:visible').all();
}

for (const p of PAGES) {
  test(`site-readable AC13 — ${p.lang}: hovering or focusing any bar shows tool, exact value and a data-derived comparison; Escape and blur hide it`, async ({ page }) => {
    test.setTimeout(180_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    for (const art of await page.locator('article.round').all()) {
      if (!(await art.locator('.tool-pick').count())) continue; // planned rounds have no charts
      const tabs = resultTabs(art);
      for (let ti = 0; ti < (await tabs.count()); ti++) {
        await tabs.nth(ti).click();
        for (const loc of ['en', 'ar']) {
          const rb = art.locator(`button[data-runs="${loc}"]`);
          if (await rb.isVisible()) await rb.click();
          for (const chart of await visibleCharts(art)) {
            const bars = chart.locator('button.bar');
            for (const bar of await bars.all()) {
              await bar.hover();
              await checkReadout(bar, chart, p.lang);
            }
            await page.mouse.move(0, 0);
            await expect(readoutOf(bars.first())).toBeHidden();
            // Keyboard: focus shows it, Escape hides it and keeps focus, blur hides it.
            await bars.first().focus();
            await checkReadout(bars.first(), chart, p.lang);
            await page.keyboard.press('Escape');
            await expect(readoutOf(bars.first())).toBeHidden();
            await expect(bars.first()).toBeFocused();
            await bars.first().blur();
            await bars.first().focus();
            await expect(readoutOf(bars.first())).toBeVisible();
            await bars.first().evaluate((b) => b.blur());
            await expect(readoutOf(bars.first())).toBeHidden();
          }
        }
      }
    }
  });

  test(`site-readable AC14 — ${p.lang}: each multi-metric panel switches its charted metric in place; notes stay with their metric`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const c = COPY[p.lang];
    for (const art of await page.locator('article.round').all()) {
      if (!(await art.locator('.tool-pick').count())) continue;
      const isTV = (await art.locator('button[role="tab"][aria-controls$="-focus"]').count()) > 0;
      const tabs = resultTabs(art);
      for (let ti = 0; ti < (await tabs.count()); ti++) {
        await tabs.nth(ti).click();
        const panel = resultPanel(art);
        const pid = await panel.getAttribute('data-panel');
        for (const sw of await panel.locator('.metric-switch:visible').all()) {
          const block = sw.locator('xpath=..');
          const btns = sw.locator('button');
          const names = await btns.allTextContents();
          if (pid === 'time') expect(names.map(collapse)).toEqual([c['tbl.total_med'], c['tbl.tool_med']].map(collapse));
          if (pid === 'resources') expect(names.length).toBe(3);
          if (pid === 'breaks') expect(names.length).toBe(3);
          if (pid === 'arabic') expect(names.length).toBeGreaterThan(2);
          for (let i = 0; i < (await btns.count()); i++) {
            const series = await btns.nth(i).getAttribute('data-series');
            await btns.nth(i).click();
            for (let j = 0; j < (await btns.count()); j++) await expect(btns.nth(j)).toHaveAttribute('aria-pressed', String(i === j));
            const charts = block.locator(':scope > .chart');
            for (const ch of await charts.all()) {
              if ((await ch.getAttribute('data-series')) === series) await expect(ch).toBeVisible();
              else await expect(ch).toBeHidden();
            }
            const shown = block.locator(`:scope > .chart[data-series="${series}"]`);
            // Phone rounds only: on the TV round (it has a focus tab) every tool launches the app inside its own time,
            // so the phone note would be false there (SPEC AC14).
            if (series === 'tool_med' && !isTV) await expect(shown.locator('.chart-note')).toHaveText(c['chart.note.tool_time']);
            if (series === 'tool_med' && isTV) await expect(shown.getByText(c['chart.note.tool_time'])).toHaveCount(0);
            if (series === 'rss_mb_med' || series === 'host_cpu_s_med') {
              await expect(shown.locator('.chart-note')).toHaveText(c['chart.note.adb']);
              await expect(shown.locator('button.bar[data-tool="espresso"]')).toContainText(c['chart.na']);
            }
            for (const tb of await block.locator('table').all()) await expect(tb).toBeVisible();
            const bar = shown.locator('button.bar').first();
            await bar.hover();
            await checkReadout(bar, shown, p.lang);
          }
          await btns.first().click();
        }
      }
      // The chosen series carries over when the run language changes (runtime rounds: the AI-authoring round has no
      // time panel and no run languages).
      const timeTab = art.locator('button[role="tab"][aria-controls$="-time"]');
      if (!(await timeTab.count())) continue;
      await timeTab.click();
      const panel = resultPanel(art);
      await art.locator('button[data-runs="en"]').click();
      await panel.locator('div[data-runs="en"] .metric-switch button[data-series="tool_med"]').click();
      await art.locator('button[data-runs="ar"]').click();
      await expect(panel.locator('div[data-runs="ar"] .metric-switch button[data-series="tool_med"]')).toHaveAttribute('aria-pressed', 'true');
      await expect(panel.locator('div[data-runs="ar"] .chart[data-series="tool_med"]')).toBeVisible();
    }
  });

  test(`site-readable AC15 — ${p.lang}: highlighting a tool marks its bars and table rows across panels; again clears it`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    for (const art of await page.locator('article.round').all()) {
      if (!(await art.locator('.tool-pick').count())) continue;
      const picks = art.locator('.tool-pick button[data-pick]');
      const tabs = resultTabs(art);
      for (let k = 0; k < (await picks.count()); k++) {
        const tool = await picks.nth(k).getAttribute('data-pick');
        await picks.nth(k).click();
        await expect(art).toHaveAttribute('data-picked', tool);
        for (let j = 0; j < (await picks.count()); j++) await expect(picks.nth(j)).toHaveAttribute('aria-pressed', String(j === k));
        for (let ti = 0; ti < (await tabs.count()); ti++) {
          await tabs.nth(ti).click();
          const panel = resultPanel(art);
          const mine = (t) => t === tool || (t || '').startsWith(tool + '-');
          for (const bar of await panel.locator('.chart:visible button.bar').all()) {
            const t = await bar.getAttribute('data-tool');
            const st = await bar.evaluate((b) => ({ picked: b.classList.contains('is-picked'), pressed: b.getAttribute('aria-pressed'), o: +getComputedStyle(b).opacity * +getComputedStyle(b.querySelector('.bar-fill') || b).opacity }));
            expect(st.picked, `${t} bar picked`).toBe(mine(t));
            expect(st.pressed).toBe(String(mine(t)));
            // Effective opacity of the bar and its fill (T06 dims the fill, not the button).
            if (mine(t)) expect(st.o).toBe(1);
            else expect(st.o, `${t} bar dimmed`).toBeLessThan(0.9);
          }
          const rows = panel.locator('tr[data-tool]:visible');
          const bgs = {};
          for (const r of await rows.all()) {
            const t = await r.getAttribute('data-tool');
            const st = await r.evaluate((tr) => ({ picked: tr.classList.contains('is-picked'), bg: getComputedStyle(tr.cells[tr.cells.length - 1]).backgroundColor }));
            expect(st.picked, `${t} row picked`).toBe(mine(t));
            (bgs[mine(t)] ||= new Set()).add(st.bg);
          }
          if (bgs.true && bgs.false) for (const b of bgs.true) expect(bgs.false.has(b), 'picked row looks different').toBe(false);
        }
        await picks.nth(k).click();
        await expect(art).not.toHaveAttribute('data-picked', /./);
        for (const bar of await art.locator('[role="tabpanel"]:visible .chart:visible button.bar').all()) {
          expect(await bar.evaluate((b) => +getComputedStyle(b).opacity * +getComputedStyle(b.querySelector('.bar-fill') || b).opacity)).toBe(1);
        }
        await expect(art.locator('tr.is-picked')).toHaveCount(0);
      }
      // A bar works the same way (Enter and Space on a focused bar).
      await tabs.first().click();
      const bar = art.locator('[role="tabpanel"]:visible .chart:visible button.bar[data-tool="maestro"]').first();
      await bar.focus();
      await page.keyboard.press('Enter');
      await expect(art).toHaveAttribute('data-picked', 'maestro');
      await expect(art.locator('.tool-pick button[data-pick="maestro"]')).toHaveAttribute('aria-pressed', 'true');
      await page.keyboard.press('Space');
      await expect(art).not.toHaveAttribute('data-picked', /./);
    }
    await page.locator('article.round .tool-pick button[data-pick="maestro"]').first().click();
    await page.waitForTimeout(300); // the picker's .15 s colour transition, so the evidence shows the pressed state
    await shotOf(page, page.locator(RUNTIME_ROUND).first(), `${p.lang}-picked-maestro`);
  });

  test(`site-readable AC16 — ${p.lang}: one Tab stop per chart, arrows move between bars in the reading direction, Home/End`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    const art = page.locator(RUNTIME_ROUND).first();
    await art.locator('button[role="tab"][aria-controls$="-time"]').click();
    const chart = art.locator('[role="tabpanel"]:visible .chart:visible').first();
    await expect(chart).toHaveAttribute('role', 'group');
    await expect(chart).toHaveAccessibleName(/\S/);
    const bars = chart.locator('button.bar');
    const n = await bars.count();
    expect(n).toBeGreaterThan(1);
    for (const b of await bars.all()) {
      const label = collapse(await b.locator('.bar-label').textContent());
      const value = collapse(await b.locator('.bar-value').textContent());
      await expect(b).toHaveAccessibleName(new RegExp(`${label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}.*${value.split(' ')[0].replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`));
    }
    expect(await bars.evaluateAll((bs) => bs.filter((b) => b.tabIndex === 0).length), 'one Tab stop per chart').toBe(1);
    // Tab from the control just before the chart lands on its first bar.
    await chart.locator('xpath=preceding::button[1]').focus();
    await page.keyboard.press('Tab');
    await expect(bars.first()).toBeFocused();
    const next = p.lang === 'ar' ? 'ArrowLeft' : 'ArrowRight';
    const prev = p.lang === 'ar' ? 'ArrowRight' : 'ArrowLeft';
    await page.keyboard.press(next);
    await expect(bars.nth(1)).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(bars.nth(2 % n)).toBeFocused();
    await page.keyboard.press('Home');
    await expect(bars.first()).toBeFocused();
    await page.keyboard.press(prev);
    await expect(bars.nth(n - 1), 'wraps to the last').toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(bars.nth(n - 2)).toBeFocused();
    await page.keyboard.press('End');
    await expect(bars.nth(n - 1)).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(bars.first(), 'wraps to the first').toBeFocused();
    expect(await bars.evaluateAll((bs) => bs.filter((b) => b.tabIndex === 0).length)).toBe(1);
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Tab');
    await expect(bars.first(), 'Tab returns to the bar last focused').toBeFocused();
  });

  // PLAN A2 (amended 2026-12-08): the static HTML has no hidden attribute anywhere; with JavaScript off every series
  // chart shows, stacked, each starting with its p.chart-cap; the script hides the inactive charts and the empty
  // readout at load.
  test(`site-readable AC16 — ${p.lang}: without JavaScript every series chart reads stacked under its caption, with every table; switch, picker and readout are hidden`, async ({ browser }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 1280, height: 900 } });
    const page = await ctx.newPage();
    await page.goto(p.url);
    expect(await page.locator('[hidden]').count(), 'no hidden attribute in the static HTML').toBe(0);
    for (const sel of ['.metric-switch', '.tool-pick', '.readout']) {
      for (const el of await page.locator(sel).all()) await expect(el, sel).toBeHidden();
    }
    let multi = 0;
    for (const blk of await page.locator('article.round > section[role="tabpanel"] > div').all()) {
      const charts = blk.locator(':scope > .chart');
      const n = await charts.count();
      let prevBottom = -Infinity;
      for (let i = 0; i < n; i++) {
        const ch = charts.nth(i);
        await expect(ch).toBeVisible();
        if (n > 1) {
          const first = ch.locator(':scope > :first-child');
          await expect(first, 'a stacked chart starts with its caption').toHaveClass(/\bchart-cap\b/);
          await expect(first).toBeVisible();
          expect(collapse(await first.textContent())).not.toBe('');
          const box = await ch.boundingBox();
          expect(box.y, 'charts stack one under the other').toBeGreaterThanOrEqual(prevBottom - 1);
          prevBottom = box.y + box.height;
        }
      }
      if (n > 1) multi++;
    }
    expect(multi, 'some blocks have several series charts').toBeGreaterThan(0);
    for (const tb of await page.locator('article.round [role="tabpanel"] table').all()) await expect(tb).toBeVisible();
    await ctx.close();
  });

  test(`site-readable AC14 — ${p.lang}: with JavaScript, at load each block shows only its first chart and no readout`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(p.url);
    let blocks = 0;
    for (const art of await page.locator('article.round').all()) {
      if (!(await art.locator('.tool-pick').count())) continue;
      const tabs = resultTabs(art);
      for (let ti = 0; ti < (await tabs.count()); ti++) {
        await tabs.nth(ti).click();
        for (const loc of ['en', 'ar']) {
          const rb = art.locator(`button[data-runs="${loc}"]`);
          if (await rb.isVisible()) await rb.click();
          for (const blk of await art.locator(':scope > section[role="tabpanel"]:visible > div:visible').all()) {
            const charts = blk.locator(':scope > .chart');
            const n = await charts.count();
            if (!n) continue;
            blocks++;
            await expect(charts.first()).toBeVisible();
            for (let i = 1; i < n; i++) await expect(charts.nth(i), 'inactive chart hidden by the script').toBeHidden();
            for (const ro of await blk.locator(':scope > .readout').all()) await expect(ro, 'empty readout hidden at load').toBeHidden();
          }
        }
      }
    }
    expect(blocks).toBeGreaterThan(0);
  });

  for (const scheme of ['light', 'dark']) {
    test(`site-readable AC16 — ${p.lang} ${scheme}: charts read in the page's direction and pass WCAG 2.2 AA with a readout open and a tool picked`, async ({ browser }) => {
      const ctx = await browser.newContext({ colorScheme: scheme, viewport: { width: 1280, height: 900 } });
      const page = await ctx.newPage();
      await page.goto(p.url);
      const art = page.locator(RUNTIME_ROUND).first();
      await art.locator('button[role="tab"][aria-controls$="-time"]').click();
      const chart = art.locator('[role="tabpanel"]:visible .chart:visible').first();
      const bar = chart.locator('button.bar').first();
      const [label, track] = [await bar.locator('.bar-label').boundingBox(), await bar.locator('.bar-track').boundingBox()];
      if (p.lang === 'ar') expect(label.x, 'label on the right in RTL').toBeGreaterThan(track.x);
      else expect(label.x).toBeLessThan(track.x);
      const fill = await bar.locator('.bar-fill').boundingBox();
      if (p.lang === 'ar') expect(Math.abs(fill.x + fill.width - (track.x + track.width))).toBeLessThanOrEqual(1.5);
      else expect(Math.abs(fill.x - track.x)).toBeLessThanOrEqual(1.5);
      await art.locator('.tool-pick button[data-pick="fahis"]').click();
      await bar.focus();
      const ro = readoutOf(bar);
      await expect(ro).toBeVisible();
      expect(await ro.evaluate((el) => getComputedStyle(el).direction)).toBe(p.lang === 'ar' ? 'rtl' : 'ltr');
      const r = await new AxeBuilder({ page }).include('#results').withTags(WCAG).analyze();
      expect(r.violations.map((x) => `${x.id} (${x.impact}): ${x.nodes.length} × ${x.nodes[0]?.target}`)).toEqual([]);
      await shotOf(page, resultPanel(art), `${p.lang}-${scheme}-1280-readout`);
      await ctx.close();
    });
  }

  test(`site-readable AC16 — ${p.lang}: reduced motion stops bar transitions`, async ({ browser }) => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce' });
    const page = await ctx.newPage();
    await page.goto(p.url);
    const d = await page.locator('.bar-fill').first().evaluate((el) => getComputedStyle(el).transitionDuration);
    expect(d.split(',').every((x) => parseFloat(x) === 0), `bar transition ${d}`).toBe(true);
    await ctx.close();
  });
}

test('site-readable AC16 — ar 360 px: the readout and charts fit a phone in RTL', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 360, height: 800 } });
  const page = await ctx.newPage();
  await page.goto('./ar/v1/');
  const art = page.locator(RUNTIME_ROUND).first();
  const bar = art.locator('[role="tabpanel"]:visible .chart:visible button.bar').first();
  await bar.focus();
  await expect(readoutOf(bar)).toBeVisible();
  expect(await noPageScroll(page)).toBe(true);
  await shotOf(page, resultPanel(art), 'ar-360-readout');
  await ctx.close();
});

// ---------------------------------------------------------------------------------------------------------------
// AC18: published site (after devops publishes; the whole spec also runs against it with QA_BASE_URL)
test.describe('published site', () => {
  test.skip(!process.env.QA_LIVE, 'production check: qa runs it with QA_LIVE=1 after devops publishes');
  test('site-readable AC18 — both live v1 pages return 200 with the Part A site', async ({ request }) => {
    for (const u of ['https://pinsay-dev.github.io/fahis/v1/', 'https://pinsay-dev.github.io/fahis/ar/v1/']) {
      const r = await request.get(u);
      expect(r.status(), u).toBe(200);
      const html = await r.text();
      expect(html, `${u} has How Fahis works`).toContain('id="how"');
      expect(html, `${u} has the verdict pair`).toContain('class="verdict"');
      expect((html.match(/data-entry="/g) || []).length, `${u} coverage rows`).toBe(MEASURED.length);
      const sprite = await request.get(new URL('site/icons.svg', 'https://pinsay-dev.github.io/fahis/').href);
      expect(sprite.status()).toBe(200);
    }
  });
});
