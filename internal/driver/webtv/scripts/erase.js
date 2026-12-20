// fahis-dom-script v1
(function (args) {
  'use strict';
  var el = document.documentElement;
  if (args.handle !== '') {
    var parts = args.handle.split('/');
    for (var i = 0; i < parts.length; i++) {
      var n = Number(parts[i]);
      if (!/^[0-9]+$/.test(parts[i]) || !el.children[n]) {
        return JSON.stringify({ found: false });
      }
      el = el.children[n];
    }
  }
  var tag = el.tagName.toLowerCase();
  var type = tag === 'input' ? String(el.type || 'text').toLowerCase() : '';
  var textLike = { text: 1, search: 1, email: 1, url: 1, tel: 1, number: 1, password: 1 };
  var isValue = (tag === 'input' && !!textLike[type]) || tag === 'textarea';
  var isCE = !isValue && el.isContentEditable === true;
  if (!isValue && !isCE) {
    return JSON.stringify({ found: true, editable: false });
  }
  el.focus();
  var current = isValue ? el.value : el.textContent;
  var end = current.length;
  if (args.chars === 0) {
    end = 0;
  } else {
    for (var k = 0; k < args.chars && end > 0; k++) {
      var c = current.charCodeAt(end - 1);
      if (c >= 0xDC00 && c <= 0xDFFF && end > 1) {
        var h = current.charCodeAt(end - 2);
        if (h >= 0xD800 && h <= 0xDBFF) {
          end -= 1;
        }
      }
      end -= 1;
    }
  }
  var v = current.slice(0, end);
  if (isValue) {
    var p = Object.getPrototypeOf(el), d;
    while (p && !(d = Object.getOwnPropertyDescriptor(p, 'value'))) { p = Object.getPrototypeOf(p); }
    if (d && d.set) { d.set.call(el, v); } else { el.value = v; }
  } else {
    el.textContent = v;
  }
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  var back = isValue ? el.value : el.textContent;
  return JSON.stringify({ found: true, editable: true, match: back === v });
})
