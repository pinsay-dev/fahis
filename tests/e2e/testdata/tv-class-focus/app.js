// The app moves a CSS class, never the browser's focus, and shows a real text box only when window.tizen exists.
(function () {
  'use strict';
  var cards = document.querySelectorAll('.card');
  var at = 0;
  function show() {
    for (var i = 0; i < cards.length; i++) { cards[i].classList.toggle('f', i === at); }
  }
  show();
  var state = 'no tizen';
  if (window.tizen) {
    state = 'tizen ' + window.tizen.application.getCurrentApplication().appInfo.id;
    var input = document.createElement('input');
    input.id = 'search';
    input.type = 'text';
    input.addEventListener('input', function () { document.getElementById('typed').textContent = input.value; });
    document.getElementById('field').appendChild(input);
    window.addEventListener('beforeunload', function (e) { e.preventDefault(); e.returnValue = 'leave?'; });
  }
  document.getElementById('tizen-state').textContent = state;
  document.addEventListener('keydown', function (e) {
    document.getElementById('last-key').textContent = String(e.keyCode);
    if (e.keyCode === 39 && at < cards.length - 1) { at++; }
    if (e.keyCode === 37 && at > 0) { at--; }
    show();
    if (e.keyCode === 40) { document.getElementById('typed').textContent = 'exit ' + window.confirm('Exit?'); }
  });
})();
