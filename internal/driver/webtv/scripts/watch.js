// fahis-dom-script v1
(function (args) {
  'use strict';
  var KEY = '__fahisWatch', MAX = args.maxNodes, FOLLOW = 30;
  var w = window[KEY];
  function now() { return performance.now(); }
  function out(o) { return JSON.stringify(o); }
  if (args.op === 'read') {
    if (!w) { return out({ state: 'gone' }); }
    return out({ state: 'ok', self: w.self, changed: w.done, sinceAnchor: w.done ? w.at - w.anchor : 0, keyed: w.keyed, keyAt: w.keyAt, error: w.error });
  }
  if (args.op === 'ready') {
    if (!w) { return out({ state: 'gone' }); }
    w.phase = 'ready'; w.first = -1; w.follow = 0;
    w.anchor = now(); console.timeStamp('fahis-anchor');
    return out({ state: 'ok', self: w.self, changed: false, sinceAnchor: 0, keyed: false, keyAt: 0, error: w.error });
  }
  if (w) { w.stop(); }
  if (args.op === 'stop') { return out({ state: 'gone' }); }
  function find() {
    var el = document.documentElement;
    if (args.handle === '') { return el; }
    var parts = args.handle.split('/');
    for (var i = 0; i < parts.length; i++) { el = el && el.children[Number(parts[i])]; }
    return el || null;
  }
  var PROPS = ['color', 'backgroundColor', 'backgroundImage', 'backgroundPosition', 'opacity', 'transform', 'visibility', 'display',
    'filter', 'boxShadow', 'outlineStyle', 'outlineColor', 'outlineWidth', 'borderTopColor', 'borderRightColor',
    'borderBottomColor', 'borderLeftColor', 'borderTopWidth', 'borderLeftWidth', 'fontWeight', 'textDecoration'];
  function style(el, pseudo) {
    var cs = window.getComputedStyle(el, pseudo), s = '';
    if (pseudo) {
      if (!cs || !cs.content || cs.content === 'none' || cs.content === 'normal') { return ''; }
      s = cs.content + '|' + cs.width + '|' + cs.height + '|' + cs.left + '|' + cs.top;
    }
    for (var i = 0; i < PROPS.length; i++) { s += '|' + cs[PROPS[i]]; }
    return s;
  }
  var count = 0, blocked = '';
  function sign(el) {
    if (++count > MAX) { return ''; }
    var tag = el.tagName.toLowerCase();
    if (tag === 'canvas' || tag === 'video' || tag === 'iframe' || tag === 'object' || tag === 'embed') { blocked = tag; return ''; }
    var r = el.getBoundingClientRect();
    var s = '<' + tag + ' ' + r.left.toFixed(2) + ' ' + r.top.toFixed(2) + ' ' + r.width.toFixed(2) + ' ' + r.height.toFixed(2) +
      ' ' + el.scrollLeft + ' ' + el.scrollTop + style(el, null) + style(el, '::before') + style(el, '::after');
    if (tag === 'input' || tag === 'textarea' || tag === 'select') { s += '=' + el.value + el.checked; }
    if (tag === 'img') { s += '=' + (el.currentSrc || el.src) + el.complete; }
    var kids = el.shadowRoot ? [el.shadowRoot, el] : [el];
    for (var k = 0; k < kids.length; k++) {
      for (var n = kids[k].firstChild; n; n = n.nextSibling) {
        if (n.nodeType === 3) { s += '"' + n.nodeValue + '"'; }
        if (n.nodeType === 1) { s += sign(n); }
      }
    }
    return s + '>';
  }
  function signature() {
    count = 0; blocked = '';
    var el = find();
    return el ? sign(el) : 'missing';
  }
  var ch = new MessageChannel(), pending = false, dead = false, frameAt = 0;
  w = window[KEY] = { phase: 'quiet', self: false, at: -1, done: false, anchor: 0, keyed: false, keyAt: 0, first: -1, follow: 0, error: '', base: signature() };
  if (w.base === 'missing') { w.error = 'missing'; } else if (blocked) { w.error = 'blocked:' + blocked; } else if (count > MAX) { w.error = 'big'; }
  function frame() { pending = false; if (dead) { return; } frameAt = now(); ch.port2.postMessage(0); }
  function next() { if (!pending && !dead) { pending = true; window.requestAnimationFrame(frame); } }
  ch.port1.onmessage = function () {
    if (dead || w.error || w.done) { return; }
    if (w.at >= 0) { w.done = true; return; } // one frame later: the frame that shows the change is in the trace
    var first = w.first, s = signature();
    if (blocked) { w.error = 'blocked:' + blocked; return; } // put there after the watch began
    if (count > MAX) { w.error = 'big'; return; }
    w.first = -1;
    if (s !== w.base) {
      w.base = s;
      if (w.phase === 'key') { w.at = first >= 0 ? first : frameAt; next(); return; }
      w.self = true;
    }
    if (w.phase === 'quiet') { next(); } else if (w.follow > 0) { w.follow--; next(); }
  };
  function trigger(node) {
    if (dead || w.phase === 'quiet' || w.at >= 0) { return; }
    if (w.first < 0) { w.first = now(); }
    var el = find();
    if (!el || !node || node === document || el === node || el.contains(node) || node.contains(el) || (node.getRootNode && node.getRootNode() !== document)) { w.follow = FOLLOW; }
    next();
  }
  function onEvent(e) { trigger(e.target); }
  function onKey(e) {
    if (w.phase !== 'ready') { return; }
    w.phase = 'key'; w.keyed = true; w.keyAt = e.timeStamp - w.anchor;
  }
  var EVENTS = ['focusin', 'focusout', 'scroll', 'input', 'transitionrun', 'transitionstart', 'animationstart', 'load'];
  var mo = new MutationObserver(function (list) { for (var i = 0; i < list.length; i++) { trigger(list[i].target); } });
  var opts = { subtree: true, childList: true, attributes: true, characterData: true }, roots = [];
  function watchRoot(r) {
    mo.observe(r, opts); roots.push(r);
    for (var i = 0; i < EVENTS.length; i++) { r.addEventListener(EVENTS[i], onEvent, true); }
  }
  function shadows(el) {
    if (el.shadowRoot) { watchRoot(el.shadowRoot); for (var c = el.shadowRoot.firstElementChild; c; c = c.nextElementSibling) { shadows(c); } }
    for (var k = el.firstElementChild; k; k = k.nextElementSibling) { shadows(k); }
  }
  watchRoot(document);
  if (!w.error) { shadows(find()); }
  window.addEventListener('keydown', onKey, true);
  w.stop = function () {
    dead = true; mo.disconnect(); window.removeEventListener('keydown', onKey, true);
    for (var i = 0; i < roots.length; i++) { for (var j = 0; j < EVENTS.length; j++) { roots[i].removeEventListener(EVENTS[j], onEvent, true); } }
    ch.port1.close(); delete window[KEY];
  };
  next();
  return out({ state: 'ok', self: false, changed: false, sinceAnchor: 0, keyed: false, keyAt: 0, error: w.error });
})
