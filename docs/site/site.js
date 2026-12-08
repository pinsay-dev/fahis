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
  // tap, Enter and Space (popovertarget, which also toggles it closed) and closes it on Escape or a tap elsewhere.
  // With it: also on hover and keyboard focus, placed next to the button and kept next to it on scroll. A click,
  // tap, Enter or Space on a button whose tip it already opened by click closes it again. A tip stays open while
  // its button has keyboard focus (a focused button scrolled into view keeps its tip); otherwise it closes once
  // the button has been outside the viewport for 150 ms after scrolling, and on resize.
  var infoBtns = $$('#coverage .info-btn[popovertarget]');
  if (infoBtns.length && typeof HTMLElement.prototype.showPopover === 'function') {
    var closeTimer = 0, followTimer = 0, current = null;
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
    // how: 'hover', 'focus' or 'click'; kept only when this call opens the tip (a later hover does not undo a click).
    var open = function (b, how) {
      clearTimeout(closeTimer);
      var tip = tipOf(b);
      if (!tip) return;
      if (!isOpen(tip)) {
        try { tip.showPopover(); } catch (e) { return; }
        b.setAttribute('data-opened-by', how);
      }
      current = b;
      place(b, tip);
    };
    var close = function (tip) { if (isOpen(tip)) tip.hidePopover(); };
    var focused = function (b) { return document.activeElement === b && b.matches(':focus-visible'); };
    var closeSoon = function (b, tip) {
      clearTimeout(closeTimer);
      closeTimer = setTimeout(function () { if (!tip.matches(':hover') && !focused(b)) close(tip); }, 200);
    };
    infoBtns.forEach(function (b) {
      var tip = tipOf(b);
      if (!tip) return;
      tip.classList.add('placed');
      tip.addEventListener('toggle', function (e) {
        var on = e.newState === 'open';
        b.classList.toggle('open', on);
        if (on) current = b;
        else {
          b.removeAttribute('data-opened-by');
          if (current === b) current = null;
        }
      });
      b.addEventListener('click', function (e) {
        e.preventDefault();
        if (isOpen(tip) && b.getAttribute('data-opened-by') === 'click') { close(tip); return; }
        open(b, 'click');
        b.setAttribute('data-opened-by', 'click');
      });
      b.addEventListener('mouseenter', function () { open(b, 'hover'); });
      b.addEventListener('mouseleave', function () { closeSoon(b, tip); });
      b.addEventListener('focus', function () { if (b.matches(':focus-visible')) open(b, 'focus'); });
      b.addEventListener('blur', function () { if (!tip.matches(':hover')) close(tip); });
      tip.addEventListener('mouseenter', function () { clearTimeout(closeTimer); });
      tip.addEventListener('mouseleave', function () { closeSoon(b, tip); });
    });
    // On scroll the open popover follows its button. It closes only when, 150 ms after the last scroll event, its
    // button is outside the viewport and has no keyboard focus (focus scrolls a button into view smoothly, and the
    // first scroll events still find it below the fold).
    var outside = function (b) {
      var r = b.getBoundingClientRect(), vh = window.innerHeight, vw = document.documentElement.clientWidth;
      return r.bottom < 0 || r.top > vh || r.right < 0 || r.left > vw;
    };
    var follow = function () {
      var b = current, t = b && tipOf(b);
      if (!t || !isOpen(t)) { current = null; return; }
      place(b, t);
      clearTimeout(followTimer);
      followTimer = setTimeout(function () {
        if (isOpen(t) && document.activeElement !== b && outside(b)) close(t);
      }, 150);
    };
    var closeAll = function () { infoBtns.forEach(function (b) { var t = tipOf(b); if (t) close(t); }); };
    window.addEventListener('scroll', follow, { passive: true });
    window.addEventListener('resize', closeAll);
    $$('#coverage .scroll').forEach(function (s) { s.addEventListener('scroll', follow, { passive: true }); });
  }
})();
