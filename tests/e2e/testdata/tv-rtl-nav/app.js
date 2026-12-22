(function () {
  'use strict';
  var nav = document.getElementById('nav');
  if (!nav) { return; }
  var pills = nav.querySelectorAll('.pill');
  var at = 0;
  for (var i = 0; i < pills.length; i++) {
    if (pills[i].classList.contains('f')) { at = i; }
  }
  function show() {
    for (var j = 0; j < pills.length; j++) {
      pills[j].classList.toggle('f', j === at);
    }
  }
  document.addEventListener('keydown', function (e) {
    document.getElementById('last-key').textContent = e.keyCode + ' ' + e.key;
    if (e.keyCode === 37 && at < pills.length - 1) { at++; }
    if (e.keyCode === 39 && at > 0) { at--; }
    show();
  });
})();
