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
    if (/^ar/i.test(first)) { var sw = document.getElementById('lang-switch'); if (sw) { location.replace(sw.getAttribute('href') + location.hash); return; } }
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

  // How Fahis works: the four steps light up in turn; Play / Pause and the step dots take over.
  (function () {
    var how = document.getElementById('how');
    if (!how) return;
    var steps = $$('.how-step', how), gos = $$('.how-go', how);
    var play = how.querySelector('.how-play'), list = how.querySelector('.how-steps');
    var controls = how.querySelector('.how-controls');
    if (!steps.length || !play || !list) return;
    var label = play.querySelector('span'), use = play.querySelector('use');
    var idx = 0, wanted = false, onScreen = true, timer = 0;
    var reduce = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : null;
    function show(i) {
      idx = i;
      steps.forEach(function (s, j) { s.classList.toggle('is-active', j === i); });
      gos.forEach(function (g, j) {
        if (j === i) g.setAttribute('aria-current', 'step'); else g.removeAttribute('aria-current');
      });
    }
    function sync() {
      var run = wanted && onScreen && !document.hidden;
      if (run && !timer) timer = setInterval(function () { show((idx + 1) % steps.length); }, 2800);
      if (!run && timer) { clearInterval(timer); timer = 0; }
    }
    function setPlaying(on) {
      wanted = on;
      play.removeAttribute('aria-pressed');
      if (label && controls) label.textContent = controls.getAttribute(on ? 'data-pause' : 'data-play') || label.textContent;
      if (use) {
        var href = use.getAttribute('href') || '';
        use.setAttribute('href', href.split('#')[0] + (on ? '#i-pause' : '#i-play'));
      }
      list.classList.toggle('is-playing', on);
      sync();
    }
    play.addEventListener('click', function () { setPlaying(!wanted); });
    gos.forEach(function (g) {
      g.addEventListener('click', function () {
        setPlaying(false);
        var n = parseInt(g.getAttribute('data-step'), 10);
        if (n >= 0 && n < steps.length) show(n);
      });
    });
    if (reduce && reduce.addEventListener) {
      reduce.addEventListener('change', function () { if (reduce.matches) setPlaying(false); });
    }
    if ('IntersectionObserver' in window) {
      new IntersectionObserver(function (entries) {
        onScreen = entries[entries.length - 1].isIntersecting;
        sync();
      }, { threshold: 0.2 }).observe(how);
    }
    document.addEventListener('visibilitychange', sync);
    show(0);
    setPlaying(!(reduce && reduce.matches));
  })();

  // Charts: readout with a comparison, roving focus, metric switch, tool highlight.
  $$('article.round').forEach(function (round) {
    var ds = round.dataset;
    var vs = { ratio: ds.vsRatio || '', more: ds.vsMore || '', less: ds.vsLess || '', same: ds.vsSame || '', part: ds.vsPart || '' };
    var na = ds.na || '';
    function fmt(x) {
      var loc = root.lang === 'ar' ? 'ar-u-nu-latn' : root.lang;
      var s = x.toLocaleString(loc, { maximumFractionDigits: x < 1 ? 2 : 1 });
      if (x > 0 && parseFloat(s.replace(/[^0-9.]/g, '')) === 0) s = Number(x.toPrecision(1)).toLocaleString(loc, { maximumSignificantDigits: 1 });
      return s;
    }
    function read(bar) {
      var d = bar.querySelectorAll('.bar-value data');
      if (!d.length) return null;
      var v = String(d[0].value);
      if (v.indexOf('/') !== -1) { var p = v.split('/'); return { x: +p[0], of: +p[1] }; }
      if (d.length > 1) return { x: +v, of: +d[1].value };
      return { x: +v, of: null };
    }
    function score(b) { var r = read(b); return !r ? NaN : (r.of ? r.x / r.of : r.x); }
    function nameOf(bar) { var l = bar.querySelector('.bar-label'); return l ? l.textContent.trim() : (bar.dataset.tool || ''); }
    function fill(t, x, ref) {
      return t.replace(/\{x\}/g, function () { return x; }).replace(/\{tool\}/g, function () { return nameOf(ref); });
    }
    function compare(bar, chart) {
      if (bar.dataset.na) return na;
      var ref = null;
      if (bar.dataset.tool !== 'fahis') {
        ref = chart.querySelector('button.bar[data-tool=fahis]');
        if (ref && ref.dataset.na) ref = null;
      } else {
        var higher = chart.dataset.better === 'higher', best = NaN;
        $$('button.bar', chart).forEach(function (b) {
          if (b === bar || b.dataset.na) return;
          var mine = read(bar), rb = read(b);
          if (mine && mine.of && (!rb || rb.of !== mine.of)) return;
          var s = score(b);
          if (isNaN(s)) return;
          if (!ref || (higher ? s > best : s < best)) { ref = b; best = s; }
        });
      }
      if (!ref) return '';
      var a = read(bar), r = read(ref);
      if (!a || !r) return '';
      if (a.of && r.of && a.of === r.of) {
        var diff = a.x - r.x;
        if (diff === 0) return fill(vs.same, '', ref);
        return fill(diff > 0 ? vs.more : vs.less, fmt(Math.abs(diff)), ref);
      }
      if (a.of === null && r.of === null && r.x > 0) {
        if (a.x === r.x) return fill(vs.same, '', ref);
        var num = fmt(a.x / r.x);
        return fill(parseFloat(num) < 1 && vs.part ? vs.part : vs.ratio, num, ref);
      }
      return '';
    }
    function readoutOf(chart) {
      for (var n = chart.nextElementSibling; n; n = n.nextElementSibling) {
        if (n.classList.contains('readout')) return n;
      }
      return null;
    }
    function showReadout(bar) {
      var chart = bar.closest('.chart'), out = chart && readoutOf(chart);
      if (!out) return;
      var cmp = compare(bar, chart);
      var val = bar.querySelector('.bar-value'), v = '';
      if (val) {
        val = val.cloneNode(true);
        var n = val.querySelector('.bar-na');
        if (n) n.parentNode.removeChild(n);
        v = val.textContent.trim();
      }
      var text = ' · ' + v + (cmp ? ' · ' + cmp : '');
      var wasHidden = out.hidden;
      clearTimeout(out._t);
      out.hidden = false;
      out.textContent = '';
      var put = function () {
        if (out.hidden) return;
        var strong = document.createElement('strong');
        strong.textContent = nameOf(bar);
        out.appendChild(strong);
        out.appendChild(document.createTextNode(text));
      };
      if (wasHidden) out._t = setTimeout(put, 30); else put();
    }
    function hideReadout(bar) {
      var chart = bar.closest('.chart'), out = chart && readoutOf(chart);
      if (!out) return;
      clearTimeout(out._t);
      out.hidden = true;
      out.textContent = '';
    }

    // Tool highlight.
    var picks = $$('.tool-pick button[data-pick]', round);
    function matches(id, tool) { return id === tool || id.indexOf(tool + '-') === 0; }
    function pick(tool) {
      if (ds.picked === tool) delete ds.picked; else ds.picked = tool;
      var cur = ds.picked;
      $$('button.bar, tr[data-tool]', round).forEach(function (el) {
        var on = !!cur && matches(el.getAttribute('data-tool') || '', cur);
        el.classList.toggle('is-picked', on);
        if (el.tagName === 'BUTTON') el.setAttribute('aria-pressed', on ? 'true' : 'false');
      });
      picks.forEach(function (b) { b.setAttribute('aria-pressed', cur && b.getAttribute('data-pick') === cur ? 'true' : 'false'); });
    }
    picks.forEach(function (b) { b.addEventListener('click', function () { pick(b.getAttribute('data-pick')); }); });

    // Bars and roving focus.
    $$('.chart', round).forEach(function (chart) {
      var bars = $$('button.bar', chart);
      bars.forEach(function (bar, i) {
        bar.tabIndex = i === 0 ? 0 : -1;
        bar.addEventListener('mouseenter', function () { showReadout(bar); });
        bar.addEventListener('focus', function () { showReadout(bar); });
        bar.addEventListener('mouseleave', function () { if (document.activeElement !== bar) hideReadout(bar); });
        bar.addEventListener('blur', function () { hideReadout(bar); });
        bar.addEventListener('click', function () { pick((bar.getAttribute('data-tool') || '').split('-')[0]); });
        bar.addEventListener('keydown', function (e) {
          var n = bars.length, to = -1;
          if (e.key === 'Escape') { hideReadout(bar); return; }
          if (e.key === 'ArrowDown' || e.key === (rtl ? 'ArrowLeft' : 'ArrowRight')) to = (i + 1) % n;
          else if (e.key === 'ArrowUp' || e.key === (rtl ? 'ArrowRight' : 'ArrowLeft')) to = (i - 1 + n) % n;
          else if (e.key === 'Home') to = 0;
          else if (e.key === 'End') to = n - 1;
          if (to < 0) return;
          e.preventDefault();
          bar.tabIndex = -1;
          bars[to].tabIndex = 0;
          bars[to].focus();
        });
      });
    });

    // Metric switch: one chart of the block at a time; the other run language's switch follows.
    function apply(sw, series) {
      var btns = $$('button[data-series]', sw);
      if (!btns.some(function (b) { return b.getAttribute('data-series') === series; })) return;
      btns.forEach(function (b) { b.setAttribute('aria-pressed', b.getAttribute('data-series') === series ? 'true' : 'false'); });
      $$('.chart', sw.parentNode).forEach(function (c) {
        if (c.parentNode === sw.parentNode) c.hidden = c.getAttribute('data-series') !== series;
      });
      $$('.readout', sw.parentNode).forEach(function (o) { clearTimeout(o._t); o.hidden = true; o.textContent = ''; });
    }
    $$('.readout', round).forEach(function (o) { o.hidden = true; });
    var switches = $$('.metric-switch', round);
    switches.forEach(function (sw) {
      var on = sw.querySelector('button[aria-pressed=true]') || sw.querySelector('button[data-series]');
      if (on) apply(sw, on.getAttribute('data-series'));
      $$('button[data-series]', sw).forEach(function (b) {
        b.addEventListener('click', function () {
          var series = b.getAttribute('data-series');
          apply(sw, series);
          var panel = sw.closest('[role=tabpanel]');
          switches.forEach(function (o) { if (o !== sw && panel && panel.contains(o)) apply(o, series); });
        });
      });
    });
  });
})();
