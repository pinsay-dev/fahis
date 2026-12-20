(function () {
  'use strict';

  var TEXT = {
    ar: {
      title: 'فاحص — عرض التلفاز',
      langToggle: 'English',
      card: 'بطاقة ',
      nameLabel: 'الاسم',
      namePlaceholder: 'اكتب اسمك',
      notesLabel: 'ملاحظات',
      mixed: 'المجموع: 123 SAR',
      overflowToggle: 'خلل الفيض',
      overflowText: 'هذه جملة تجريبية طويلة عمدا لكي يظهر خلل الفيض بوضوح تماما على شاشة التلفاز عند تفعيل المفتاح الخاص بالمراجعة والاختبار.'
    },
    en: {
      title: 'Fahis TV demo',
      langToggle: 'العربية',
      card: 'Card ',
      nameLabel: 'Name',
      namePlaceholder: 'Type your name',
      notesLabel: 'Notes',
      mixed: 'Total: ١٢٣ ريال',
      overflowToggle: 'Overflow defect',
      overflowText: 'This sample sentence is intentionally long so that the overflow defect is visible on the TV screen when it is turned on.'
    }
  };

  var KEY_LEFT = 37;
  var KEY_UP = 38;
  var KEY_RIGHT = 39;
  var KEY_DOWN = 40;
  var KEY_ENTER = 13;
  var KEY_BACK_TIZEN = 10009;
  var KEY_BACK_WEBOS = 461;

  var params = new URLSearchParams(location.search);
  var lang = params.get('lang') === 'en' ? 'en' : 'ar';
  var defect = params.get('defects') === 'overflow';
  var backCount = 0;

  function byId(id) {
    return document.getElementById(id);
  }

  var titleEl = byId('title');
  var langToggle = byId('lang-toggle');
  var nameLabel = byId('name-label');
  var nameInput = byId('name-input');
  var notesInput = byId('notes');
  var mixedEl = byId('mixed');
  var overflowToggle = byId('overflow-toggle');
  var overflowBox = byId('overflow-box');
  var overflowText = byId('overflow-text');
  var echoEl = byId('echo');
  var selectedEl = byId('selected');
  var lastKeyEl = byId('last-key');
  var lastKeyNameEl = byId('last-key-name');
  var backStatusEl = byId('back-status');

  function applyLang() {
    var t = TEXT[lang];
    document.documentElement.lang = lang;
    document.documentElement.dir = lang === 'ar' ? 'rtl' : 'ltr';
    titleEl.textContent = t.title;
    langToggle.textContent = t.langToggle;
    for (var i = 1; i <= 6; i++) {
      byId('card-' + i).textContent = t.card + i;
    }
    nameLabel.textContent = t.nameLabel;
    nameInput.placeholder = t.namePlaceholder;
    notesInput.setAttribute('aria-label', t.notesLabel);
    mixedEl.textContent = t.mixed;
    overflowToggle.textContent = t.overflowToggle;
    overflowText.textContent = t.overflowText;
  }

  function applyDefect() {
    overflowBox.classList.toggle('defect', defect);
  }

  function isTextInput(el) {
    return !!el && (el.tagName === 'TEXTAREA' || (el.tagName === 'INPUT' && (el.type === 'text' || el.type === 'password')));
  }

  function centerOf(el) {
    var r = el.getBoundingClientRect();
    return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
  }

  // Physical spatial navigation: LEFT/RIGHT compare x, UP/DOWN compare y, never mirrored for RTL.
  function findNext(from, code) {
    var fc = centerOf(from);
    var items = document.querySelectorAll('[data-nav]');
    var best = null;
    var bestScore = Infinity;
    for (var i = 0; i < items.length; i++) {
      var el = items[i];
      if (el === from) {
        continue;
      }
      var c = centerOf(el);
      var dx = c.x - fc.x;
      var dy = c.y - fc.y;
      var primary;
      var secondary;
      if (code === KEY_LEFT) {
        if (!(dx < 0)) { continue; }
        primary = -dx;
        secondary = Math.abs(dy);
      } else if (code === KEY_RIGHT) {
        if (!(dx > 0)) { continue; }
        primary = dx;
        secondary = Math.abs(dy);
      } else if (code === KEY_UP) {
        if (!(dy < 0)) { continue; }
        primary = -dy;
        secondary = Math.abs(dx);
      } else {
        if (!(dy > 0)) { continue; }
        primary = dy;
        secondary = Math.abs(dx);
      }
      var score = primary + 2 * secondary;
      if (score < bestScore) {
        bestScore = score;
        best = el;
      }
    }
    return best;
  }

  document.addEventListener('keydown', function (e) {
    var code = e.keyCode;
    lastKeyEl.textContent = String(code);
    lastKeyNameEl.textContent = String(e.key || '');
    var active = document.activeElement;

    if (code === KEY_LEFT || code === KEY_UP || code === KEY_RIGHT || code === KEY_DOWN) {
      if ((code === KEY_LEFT || code === KEY_RIGHT) && isTextInput(active)) {
        return;
      }
      var next = findNext(active, code);
      if (next) {
        next.focus();
      }
      e.preventDefault();
      return;
    }

    if (code === KEY_ENTER) {
      if (active && active.classList && active.classList.contains('card')) {
        selectedEl.textContent = active.id;
      }
      return;
    }

    if (code === KEY_BACK_TIZEN || code === KEY_BACK_WEBOS) {
      backCount += 1;
      backStatusEl.textContent = 'back:' + code + ':' + backCount;
      e.preventDefault();
    }
  });

  langToggle.addEventListener('click', function () {
    lang = lang === 'ar' ? 'en' : 'ar';
    applyLang();
  });

  overflowToggle.addEventListener('click', function () {
    defect = !defect;
    applyDefect();
  });

  nameInput.addEventListener('input', function () {
    echoEl.textContent = nameInput.value;
  });

  applyLang();
  applyDefect();
  byId('card-1').focus();
})();
