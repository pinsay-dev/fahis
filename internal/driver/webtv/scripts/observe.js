// fahis-dom-script v1
(function (args) {
  'use strict';
  var maxNodes = args.maxNodes;
  var focusClass = args.focusClass; // '' = the browser's real focus
  var dpr = window.devicePixelRatio || 1;
  var SKIP = { head: 1, script: 1, style: 1, noscript: 1, template: 1, meta: 1, link: 1 };
  var TEXT_INPUT = { text: 1, search: 1, email: 1, url: 1, tel: 1, number: 1, password: 1 };
  var CLICK_ROLES = { button: 1, link: 1, checkbox: 1, radio: 1, 'switch': 1, tab: 1, menuitem: 1, combobox: 1 };

  function collapse(s) {
    return String(s == null ? '' : s).replace(/\s+/g, ' ').trim();
  }

  function inputType(el) {
    return el.tagName === 'INPUT' ? String(el.type || 'text').toLowerCase() : '';
  }

  function implicitRole(el, tag) {
    if (tag === 'input') {
      var t = inputType(el);
      if (t === 'checkbox') { return 'checkbox'; }
      if (t === 'radio') { return 'radio'; }
      if (t === 'button' || t === 'submit' || t === 'reset') { return 'button'; }
      return 'textbox';
    }
    if (tag === 'textarea') { return 'textbox'; }
    if (tag === 'button') { return 'button'; }
    if (tag === 'a' && el.hasAttribute('href')) { return 'link'; }
    if (tag === 'img' || tag === 'svg') { return 'img'; }
    if (/^h[1-6]$/.test(tag)) { return 'heading'; }
    if (tag === 'ul' || tag === 'ol') { return 'list'; }
    if (tag === 'li') { return 'listitem'; }
    if (tag === 'select') { return 'combobox'; }
    if (tag === 'output') { return 'status'; }
    return '';
  }

  function labelOf(el) {
    var v = el.getAttribute('aria-label');
    if (v) { return collapse(v); }
    if (el.id) {
      var labels = document.getElementsByTagName('label');
      for (var i = 0; i < labels.length; i++) {
        if (labels[i].htmlFor === el.id) { return collapse(labels[i].textContent); }
      }
    }
    v = el.getAttribute('alt');
    if (v) { return collapse(v); }
    v = el.getAttribute('title');
    return v ? collapse(v) : '';
  }

  function textOf(el, tag) {
    if (tag === 'input' || tag === 'textarea') {
      return inputType(el) === 'password' ? '' : String(el.value);
    }
    if (tag === 'select') {
      var o = el.options && el.options[el.selectedIndex];
      return o ? collapse(o.text) : '';
    }
    var parts = [];
    for (var n = el.firstChild; n; n = n.nextSibling) {
      if (n.nodeType === 3) { parts.push(n.nodeValue); }
    }
    return collapse(parts.join(' '));
  }

  function safeStyle(el) {
    try { return window.getComputedStyle(el); } catch (e) { return {}; }
  }

  function safeRect(el) {
    try { return el.getBoundingClientRect(); } catch (e) { return { left: 0, top: 0, width: 0, height: 0 }; }
  }

  var root = document.documentElement;

  function langOf(el) {
    for (; el; el = el.parentElement) {
      if (el.hasAttribute('lang')) { return el.getAttribute('lang'); }
    }
    return '';
  }

  // pageElement is where the page states its language and direction: <body>, which inherits them from <html>. An app may
  // set them only on its own root container; so when neither <html> nor <body> states a direction, it is the closest
  // element that holds all the text on screen; an accessible label or text outside the viewport does not count.
  function pageElement() {
    var body = document.body;
    if (!body) { return root; }
    if (root.hasAttribute('dir') || body.hasAttribute('dir') || safeStyle(body).direction === 'rtl') { return body; }
    var total = own.slice();
    for (var i = nodes.length - 1; i > 0; i--) { total[nodes[i].parent] += total[i]; }
    var found = body;
    for (var j = 0; j < nodes.length; j++) {
      // Such elements lie on one line down the tree, so the last one is the deepest. An element with only its own text is
      // not a container.
      if (total[0] > 0 && total[j] === total[0] && total[j] > own[j] && els[j] !== root) { found = els[j]; }
    }
    return found;
  }

  // textRect is the box of el's own direct text nodes: what shows of text that sits directly in a zero-size box.
  function textRect(el, fallback) {
    try {
      var range = document.createRange();
      var left = Infinity, top = Infinity, right = -Infinity, bottom = -Infinity;
      var found = false;
      for (var n = el.firstChild; n; n = n.nextSibling) {
        if (n.nodeType !== 3 || !collapse(n.nodeValue)) { continue; }
        range.selectNode(n);
        var nr = range.getBoundingClientRect();
        if (nr.width > 0 && nr.height > 0) {
          if (nr.left < left) { left = nr.left; }
          if (nr.top < top) { top = nr.top; }
          if (nr.right > right) { right = nr.right; }
          if (nr.bottom > bottom) { bottom = nr.bottom; }
          found = true;
        }
      }
      if (found) {
        return { left: left, top: top, right: right, bottom: bottom, width: right - left, height: bottom - top };
      }
    } catch (e) {}
    return fallback;
  }

  function has(v) { return !!v && v !== 'none'; }

  // bodyClips: the overflow of <body> applies to the viewport, not to its box, unless <html> has its own.
  var bodyClips = (function () {
    var h = root ? safeStyle(root) : {};
    return h.overflowX !== 'visible' || h.overflowY !== 'visible';
  })();

  // clipsAway: el clips what overflows it, and its box is empty or outside the viewport, so nothing in it shows. An
  // inset() clip path without negative offsets on an empty box leaves an empty region; other clip paths (negative
  // insets, shapes with lengths, url()) may reach outside the box and are not judged.
  function clipsAway(el, cs, r) {
    if (el === root || (el === document.body && !bodyClips) || cs.display === 'inline' || cs.display === 'contents') { return false; }
    var clip = cs.clipPath || '';
    if (/^inset\(/.test(clip) && clip.indexOf('-') < 0 && (r.width <= 0 || r.height <= 0)) { return true; }
    var paint = /paint|strict|content/.test(cs.contain || '');
    return ((paint || cs.overflowY !== 'visible') && (r.height <= 0 || r.bottom <= 0 || r.top >= window.innerHeight)) ||
      ((paint || cs.overflowX !== 'visible') && (r.width <= 0 || r.right <= 0 || r.left >= window.innerWidth));
  }

  var nodes = [];
  var els = [];
  var own = [];
  var truncated = false;
  var stack = root ? [{ el: root, parent: -1, handle: '', flow: false, abs: false, fix: false }] : [];
  while (stack.length) {
    var item = stack.pop();
    if (nodes.length >= maxNodes) { truncated = true; break; }
    var el = item.el;
    var tag = el.tagName.toLowerCase();
    var cs = safeStyle(el);
    var r = safeRect(el);
    // A box is clipped along its containing blocks: an in-flow box by its parent's clip (flow), an absolute one by its
    // nearest positioned ancestor's (abs), a fixed one by its nearest transformed ancestor's (fix).
    var pos = cs.position;
    var cut = pos === 'fixed' ? item.fix : pos === 'absolute' ? item.abs : item.flow;
    var traps = has(cs.transform) || has(cs.translate) || has(cs.scale) || has(cs.rotate) ||
      has(cs.perspective) || has(cs.filter) || has(cs.backdropFilter) || cs.transformStyle === 'preserve-3d' ||
      /transform|translate|scale|rotate|perspective|filter/.test(cs.willChange || '') ||
      /paint|layout|strict|content/.test(cs.contain || '');
    var cutKids = cut || clipsAway(el, cs, r);
    var absKids = pos !== 'static' || traps ? cutKids : item.abs;
    var fixKids = traps ? cutKids : item.fix;
    var text = textOf(el, tag);
    var label = labelOf(el);
    if (text && !cutKids && cs.display !== 'none' && cs.visibility === 'visible' &&
        (r.width <= 0 || r.height <= 0) && tag !== 'input' && tag !== 'textarea' && tag !== 'select') {
      r = textRect(el, r);
    }
    var role = el.getAttribute('role') || implicitRole(el, tag);
    var type = inputType(el);
    var editable = (tag === 'input' && !!TEXT_INPUT[type]) || tag === 'textarea' || el.isContentEditable === true;
    var focusable = el.tabIndex >= 0;
    var checkable = (tag === 'input' && (type === 'checkbox' || type === 'radio')) || el.hasAttribute('aria-checked');
    var checked = false;
    if (tag === 'input' && (type === 'checkbox' || type === 'radio')) { checked = !!el.checked; }
    else if (el.getAttribute('aria-checked') === 'true') { checked = true; }
    var ox = cs.overflowX;
    var oy = cs.overflowY;
    var scrollable = ((ox === 'auto' || ox === 'scroll') && el.scrollWidth > el.clientWidth + 1) ||
      ((oy === 'auto' || oy === 'scroll') && el.scrollHeight > el.clientHeight + 1);
    var displayed = !cut && r.width > 0 && r.height > 0 && cs.display !== 'none' && cs.visibility === 'visible';
    nodes.push({
      parent: item.parent,
      handle: item.handle,
      role: role,
      tag: tag,
      id: el.id || '',
      label: label,
      text: text,
      placeholder: tag === 'input' || tag === 'textarea' ? String(el.placeholder || '') : '',
      x: Math.floor(r.left * dpr),
      y: Math.floor(r.top * dpr),
      w: Math.ceil(r.width * dpr),
      h: Math.ceil(r.height * dpr),
      displayed: displayed,
      enabled: !el.disabled,
      focusable: focusable,
      focused: focusClass ? el.classList.contains(focusClass) :
        el === document.activeElement && el !== document.documentElement &&
          !(el === document.body && !el.hasAttribute('tabindex')),
      editable: editable,
      password: type === 'password',
      checkable: checkable,
      checked: checked,
      selected: el.getAttribute('aria-selected') === 'true' || (tag === 'option' && !!el.selected),
      heading: role === 'heading',
      clickable: !!CLICK_ROLES[role] || (focusable && !editable),
      scrollable: scrollable,
      dir: cs.direction || 'ltr',
      cw: Math.round(el.clientWidth * dpr),
      ch: Math.round(el.clientHeight * dpr),
      sw: Math.round(el.scrollWidth * dpr),
      sh: Math.round(el.scrollHeight * dpr)
    });
    els.push(el);
    own.push(displayed && text && r.right > 0 && r.left < window.innerWidth && r.bottom > 0 && r.top < window.innerHeight ? 1 : 0);
    var self = nodes.length - 1;
    var kids = [];
    var idx = 0;
    for (var c = el.firstElementChild; c; c = c.nextElementSibling) {
      var ctag = c.tagName.toLowerCase();
      if (!SKIP[ctag]) {
        kids.push({
          el: c, parent: self, handle: item.handle === '' ? String(idx) : item.handle + '/' + idx,
          flow: cutKids, abs: absKids, fix: fixKids
        });
      }
      idx++;
    }
    for (var k = kids.length - 1; k >= 0; k--) { stack.push(kids[k]); }
  }
  var page = root ? pageElement() : null;
  return JSON.stringify({
    v: 1,
    url: document.URL,
    lang: page ? langOf(page) : '',
    dir: page ? (safeStyle(page).direction || 'ltr') : 'ltr',
    dpr: dpr,
    vw: window.innerWidth,
    vh: window.innerHeight,
    truncated: truncated,
    nodes: nodes
  });
})
