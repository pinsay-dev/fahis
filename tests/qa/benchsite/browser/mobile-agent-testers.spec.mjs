// qa's browser checks of the compare page's exploration section (2026-12-15-fahis-mobile-agent-testers, SPEC AC14–AC15,
// PLAN D9): what only a browser shows — the section fits from 360 to 1440 px (its table scrolls in its own box if
// it must), reads right to left in Arabic in both colour schemes, and axe finds nothing in it. The structure and
// the copy are checked in Go by ../explore_test.go; the whole page's axe and page scroll by site-v2 AC7.
// Screenshots (Arabic RTL at 360 px, light and dark) only when QA_EVIDENCE is set.
import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const EVIDENCE = process.env.QA_EVIDENCE;
const urlOf = (lang) => `./${lang === 'ar' ? 'ar/' : ''}compare/`;

for (const lang of ['en', 'ar']) {
  for (const scheme of ['light', 'dark']) {
    test(`mobile-agent-testers AC15 — ${lang} ${scheme}: #explore fits from 360 to 1440 px, reads ${lang === 'ar' ? 'right to left' : 'left to right'}, axe finds nothing in it`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme });
      for (const width of [360, 390, 768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(urlOf(lang));
        const sec = page.locator('section#explore');
        await expect(sec).toBeVisible();
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `page scroll at ${width} px`).toBe(true);
        // The section never pushes past the viewport; a wide table scrolls inside its own box.
        const box = await sec.boundingBox();
        expect(box.x >= -1 && box.x + box.width <= width + 1, `#explore spans ${box.x}..${box.x + box.width} at ${width} px`).toBe(true);
        const table = sec.locator('table');
        const tbox = await table.boundingBox();
        if (tbox.x < box.x - 1 || tbox.x + tbox.width > box.x + box.width + 1) {
          const scroller = await table.evaluate((el) => {
            for (let p = el.parentElement; p; p = p.parentElement) {
              const o = getComputedStyle(p).overflowX;
              if (o === 'auto' || o === 'scroll') return o;
            }
            return null;
          });
          expect(scroller, `the table is wider than #explore at ${width} px and nothing scrolls it`).not.toBeNull();
        }
        const dir = await sec.evaluate((el) => getComputedStyle(el).direction);
        expect(dir).toBe(lang === 'ar' ? 'rtl' : 'ltr');
        if (lang === 'ar' && width === 360 && EVIDENCE) {
          fs.mkdirSync(EVIDENCE, { recursive: true });
          expect(await page.evaluate(() => matchMedia('(prefers-color-scheme: dark)').matches)).toBe(scheme === 'dark');
          // A page screenshot clipped to the section: an element screenshot of a section taller than the viewport
          // came out in the light scheme under dark emulation (qa check 2026-12-15), while the page itself was dark.
          const b = await sec.boundingBox();
          const top = await page.evaluate(() => window.scrollY);
          await page.screenshot({
            path: path.join(EVIDENCE, `mobile-agent-testers-explore-ar-${scheme}-360.png`),
            fullPage: true,
            clip: { x: 0, y: b.y + top, width, height: b.height },
          });
        }
      }
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(urlOf(lang));
      const r = await new AxeBuilder({ page }).include('section#explore').analyze();
      expect(r.violations.map((v) => `${v.id}: ${v.help} (${v.nodes.length})`)).toEqual([]);
    });
  }
}
