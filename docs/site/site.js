(function () {
  'use strict';
  var root = document.documentElement;
  root.classList.replace('no-js', 'js');
  var $$ = function (sel, ctx) { return Array.prototype.slice.call((ctx || document).querySelectorAll(sel)); };
  var store = {
    get: function (k) { try { return localStorage.getItem(k); } catch (e) { return null; } },
    set: function (k, v) { try { localStorage.setItem(k, v); } catch (e) { /* private mode */ } }
  };

  // Language: the English page follows the first browser language once, unless the reader chose.
  var isEn = root.lang === 'en';
  if (isEn && !/[?&]lang=en(&|$)/.test(location.search) && store.get('fahis-lang') === null) {
    var first = (navigator.languages && navigator.languages[0]) || navigator.language || '';
    if (/^ar/i.test(first)) { location.replace('ar/' + location.hash); return; }
  }
  $$('.lang-switch').forEach(function (a) {
    a.addEventListener('click', function () { store.set('fahis-lang', isEn ? 'ar' : 'en'); });
  });

  // Tabs and run language, per round.
  var rtl = root.dir === 'rtl';
  $$('article.round').forEach(function (round) {
    var tabs = $$('[role=tab]', round);
    var panels = tabs.map(function (t) { return document.getElementById(t.getAttribute('aria-controls')); });
    function select(i, focus, setHash) {
      tabs.forEach(function (t, j) {
        var on = i === j;
        t.setAttribute('aria-selected', on ? 'true' : 'false');
        t.tabIndex = on ? 0 : -1;
        if (panels[j]) panels[j].hidden = !on;
      });
      if (focus) tabs[i].focus();
      if (setHash && panels[i] && history.replaceState) try { history.replaceState(null, '', '#' + panels[i].id); } catch (e) { /* sandboxed or file:// */ }
    }
    tabs.forEach(function (t, i) {
      t.addEventListener('click', function () { select(i, false, true); });
      t.addEventListener('keydown', function (e) {
        var n = tabs.length, step = rtl ? -1 : 1, to = -1;
        if (e.key === 'ArrowRight') to = (i + step + n) % n;
        else if (e.key === 'ArrowLeft') to = (i - step + n) % n;
        else if (e.key === 'Home') to = 0;
        else if (e.key === 'End') to = n - 1;
        if (to < 0) return;
        e.preventDefault();
        select(to, true, true);
      });
    });
    var hashIdx = -1;
    if (/^#panel-/.test(location.hash)) hashIdx = panels.findIndex(function (p) { return p && '#' + p.id === location.hash; });
    select(hashIdx < 0 ? 0 : hashIdx, false, false);
    if (hashIdx >= 0) tabs[hashIdx].scrollIntoView();

    var runBtns = $$('.runs button[data-runs]', round);
    var blocks = $$('div[data-runs]', round);
    function showRuns(lang) {
      runBtns.forEach(function (b) { b.setAttribute('aria-pressed', b.getAttribute('data-runs') === lang ? 'true' : 'false'); });
      blocks.forEach(function (d) { d.hidden = d.getAttribute('data-runs') !== lang; });
    }
    runBtns.forEach(function (b) { b.addEventListener('click', function () { showRuns(b.getAttribute('data-runs')); }); });
    showRuns(isEn ? 'en' : 'ar');
  });

  // Coverage filter.
  var chips = $$('.chip[data-need]');
  var rows = $$('#coverage tbody tr[data-needs]');
  var count = document.getElementById('coverage-count');
  chips.forEach(function (c) {
    c.addEventListener('click', function () {
      c.setAttribute('aria-pressed', c.getAttribute('aria-pressed') === 'true' ? 'false' : 'true');
      var need = chips.filter(function (x) { return x.getAttribute('aria-pressed') === 'true'; })
        .map(function (x) { return x.getAttribute('data-need'); });
      var shown = 0;
      rows.forEach(function (r) {
        var has = (r.getAttribute('data-needs') || '').split(/\s+/);
        var ok = need.every(function (n) { return has.indexOf(n) !== -1; });
        r.hidden = !ok;
        if (ok) shown++;
      });
      if (!count) return;
      if (need.length) { count.textContent = shown + ' ' + (count.getAttribute('data-label') || ''); }
      else { count.textContent = ''; }
    });
  });

  // Coverage cell details: each ⓘ button opens its popover. Without this script the browser does it on click,
  // tap, Enter and Space (popovertarget) and closes it on Escape or a tap elsewhere. With it: also on hover and
  // keyboard focus, placed next to the button, kept next to it on scroll (closed once the button
  // leaves the viewport) and closed on resize.
  var infoBtns = $$('#coverage .info-btn[popovertarget]');
  if (infoBtns.length && typeof HTMLElement.prototype.showPopover === 'function') {
    var closeTimer = 0;
    var tipOf = function (b) { return document.getElementById(b.getAttribute('popovertarget')); };
    var isOpen = function (tip) { try { return tip.matches(':popover-open'); } catch (e) { return false; } };
    var place = function (b, tip) {
      var r = b.getBoundingClientRect(), w = tip.offsetWidth, h = tip.offsetHeight, gap = 6, pad = 8;
      var vw = document.documentElement.clientWidth, vh = window.innerHeight;
      var x = rtl ? r.right - w : r.left;
      x = Math.max(pad, Math.min(x, vw - w - pad));
      var y = r.bottom + gap;
      if (y + h > vh - pad && r.top - gap - h >= pad) y = r.top - gap - h;
      tip.style.left = Math.round(x) + 'px';
      tip.style.top = Math.round(y) + 'px';
    };
    var open = function (b) {
      clearTimeout(closeTimer);
      var tip = tipOf(b);
      if (!tip) return;
      if (!isOpen(tip)) { try { tip.showPopover(); } catch (e) { return; } }
      place(b, tip);
    };
    var close = function (tip) { if (isOpen(tip)) tip.hidePopover(); };
    var closeSoon = function (tip) {
      clearTimeout(closeTimer);
      closeTimer = setTimeout(function () { if (!tip.matches(':hover')) close(tip); }, 200);
    };
    infoBtns.forEach(function (b) {
      var tip = tipOf(b);
      if (!tip) return;
      tip.classList.add('placed');
      tip.addEventListener('toggle', function (e) { b.classList.toggle('open', e.newState === 'open'); });
      b.addEventListener('click', function (e) { e.preventDefault(); open(b); });
      b.addEventListener('mouseenter', function () { open(b); });
      b.addEventListener('mouseleave', function () { closeSoon(tip); });
      b.addEventListener('focus', function () { if (b.matches(':focus-visible')) open(b); });
      b.addEventListener('blur', function () { if (!tip.matches(':hover')) close(tip); });
      tip.addEventListener('mouseenter', function () { clearTimeout(closeTimer); });
      tip.addEventListener('mouseleave', function () { closeSoon(tip); });
    });
    // On scroll an open popover follows its button; it closes only once the button has left the viewport
    // (keyboard focus scrolls a button into view smoothly: closing on every scroll would close it at once).
    var follow = function () {
      var vh = window.innerHeight, vw = document.documentElement.clientWidth;
      infoBtns.forEach(function (b) {
        var t = tipOf(b);
        if (!t || !isOpen(t)) return;
        var r = b.getBoundingClientRect();
        if (r.bottom < 0 || r.top > vh || r.right < 0 || r.left > vw) close(t); else place(b, t);
      });
    };
    var closeAll = function () { infoBtns.forEach(function (b) { var t = tipOf(b); if (t) close(t); }); };
    window.addEventListener('scroll', follow, { passive: true });
    window.addEventListener('resize', closeAll);
    $$('#coverage .scroll').forEach(function (s) { s.addEventListener('scroll', follow, { passive: true }); });
  }
})();
