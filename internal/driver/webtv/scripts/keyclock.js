// fahis-dom-script v1
(function (args) {
  'use strict';
  var KEY = '__fahisKey', k = window[KEY];
  function out(o) { return JSON.stringify(o); }
  if (args.op === 'read') { return out(k ? { state: 'ok', keyed: k.keyed, keyAt: k.keyAt } : { state: 'gone', keyed: false, keyAt: 0 }); }
  if (k) { window.removeEventListener('keydown', k.on, true); delete window[KEY]; }
  if (args.op === 'stop') { return out({ state: 'gone', keyed: false, keyAt: 0 }); }
  k = window[KEY] = { keyed: false, keyAt: 0, anchor: 0, on: null };
  k.on = function (e) { if (!k.keyed) { k.keyed = true; k.keyAt = e.timeStamp - k.anchor; } };
  window.addEventListener('keydown', k.on, true);
  k.anchor = performance.now(); console.timeStamp('fahis-anchor');
  return out({ state: 'ok', keyed: false, keyAt: 0 });
})
