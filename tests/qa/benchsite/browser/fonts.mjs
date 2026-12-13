// The site's Arabic font since round 2 of 2026-12-13-fahis-thmanyah-fonts: Thmanyah Sans, loaded only
// from PinSay's own server, never a file in the repo, the system Arabic fonts as fallback. FONT_BASE is the one
// external origin any page may request. Its CORS allows only https://pinsay-dev.github.io, so in local runs
// (127.0.0.1) the files are requested but cannot load: local tests assert the request URLs and the computed stack;
// LIVE (QA_BASE_URL on github.io) also asserts the font loaded.
export const FONT_BASE = 'https://pinsay.dev/fonts/thmanyah/';
export const FONT_FILES = ['thmanyahsans-Regular.woff2', 'thmanyahsans-Medium.woff2', 'thmanyahsans-Bold.woff2'];
export const PRELOADS = [FONT_BASE + 'thmanyahsans-Regular.woff2', FONT_BASE + 'thmanyahsans-Bold.woff2'];
export const LIVE = /^https:\/\/pinsay-dev\.github\.io\//.test(process.env.QA_BASE_URL || '');
// fam() drops quotes and spaces around commas, so a computed font-family compares with the stylesheet's list.
export const fam = (s) => (s || '').replace(/["']/g, '').replace(/\s*,\s*/g, ',').trim().toLowerCase();
export const ARABIC_STACK = fam('"thmanyah sans","SF Arabic","Geeza Pro","Noto Sans Arabic","Segoe UI",Tahoma,system-ui,sans-serif');
export const isFontRequest = (u) => /\.(woff2?|ttf|otf|eot)(\?|$)/i.test(u);
export const isAllowedFont = (u) => u.startsWith(FONT_BASE) && FONT_FILES.includes(u.slice(FONT_BASE.length));
