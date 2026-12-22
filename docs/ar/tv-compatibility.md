---
topic: tv-compatibility
title: توافق التلفاز
---

# توافق التلفاز

يعرض هذا الجدول حالة مساري التلفاز في المرحلة 5: Samsung Tizen وLG webOS. لمعرفة خطوات التجهيز راجع [إعداد التلفاز](tv-setup.md)،
ولمعنى كل حالة راجع [سياسة الإصدار](release-policy.md).

## الجدول حسب الشركة المصنِّعة

| البند | Samsung Tizen | LG webOS |
|---|---|---|
| نظام التلفاز المستهدف | Tizen 7.0 | webOS TV 6.0 (SPEC §5.5) |
| أدوات المضيف | `sdb` و`tizen` من Tizen Studio CLI، ويسجّل مدخل القفل `tizen-studio-cli` الإصدار 6.1 خطَّ أساس (غير مُختبَر: لم يُسجَّل إصدار TV Extension). لدى فاحِص دوال لقراءة إصدارات الأدوات، لكن الاتصال والتقارير لا تسجّل هذه الإصدارات بعد (عمل تكامل معلّق). `tizen.bat` على Windows غير مُختبَر | `@webos-tools/cli` 3.2.6: `ares-install`، `ares-launch`، `ares-inspect`، `ares-setup-device`، `ares-device`. على Windows تُشغَّل ملفات `.cmd` عبر Node وملف JavaScript الرئيسي للحزمة، ولم يُجرَّب ذلك على Windows بعد |
| الحالة | غير مُختبَر على العتاد الفعلي (D49) | غير مُختبَر على العتاد الفعلي (D49). أتمتة webOS غير متاحة: نفق المفتش الأصلي في الإصدار 3.2.6 يستمع على جميع واجهات الشبكة، فيرفضه فاحِص (`PolicyDenied`) حتى يُعتمد نقل مربوط بالحلقة المحلية (loopback) |
| ما يُختبر | اختبارات بمحاكٍ لأوامر `sdb` و`tizen`، وتحليل ملف `.wgt`، واختبارات الجلسة | اختبارات بمحاكٍ لأوامر الأدوات، وخرج `--help` و`--version` المسجَّل من الإصدار 3.2.6، وجدول `ares-setup-device --list` المسجَّل، ورفض نفق المفتش (`PolicyDenied`)، وتحليل ملف `.ipk` |
| زر الرجوع (BACK) | `XF86Back` (10009) | `GoBack` (461) |
| اختبار المتصفح | `demo-web` في Chrome بلا واجهة عبر CDP عند تحديد `FAHIS_CHROME` | `demo-web` في Chrome بلا واجهة عبر CDP عند تحديد `FAHIS_CHROME` |
| هدف متصفح | `fahis run` وMCP على Chrome 159 بلا واجهة وChromium 63.0.3239.0 (مُختبَر، بلا تلفاز) | غير متاح |

لم يُختبر أي من المسارين على تلفاز أو أداة شركة حقيقية. الاختبارات بمحاكٍ تتحقق من سلوك فاحِص عند تشغيل الأدوات،
ولا تتحقق من سلوك الأدوات نفسها.

يشغّل `fahis run` وMCP هدف `tizen` الذي يحدد `devtools` (هدف متصفح): راجع [متصفح Tizen، Chrome بلا واجهة](../../qualification/tizen-browser-headless.md) و[متصفح Tizen، Chromium 63](../../qualification/tizen-browser-chromium63.md). ويرفضان هدف `tizen` الذي يحدد `device` (تلفاز عبر `sdb`) بالرمز `UNSUPPORTED_CAPABILITY` ("tizen TV targets (a device through sdb) are not supported yet; …"). ويرفض `fahis app install|launch|stop` هدف المتصفح بالرمز `UNSUPPORTED_CAPABILITY`؛ وعلى هدف `device` يفشل هو و`fahis device start --platform tizen` بالرمز `UNAVAILABLE_FEATURE`، ولا يعرض `fahis devices --platform tizen` أي جهاز. اختبارات المحاكي (fake CLI) والمشغّل أعلاه هي اختبارات Go الخاصة بفاحِص، وليست تشغيلاً على تلفاز.

## القدرات كما يكتشفها فاحِص

يشغّل فاحِص اختبارات فعلية على تطبيق الويب (SPEC §5.6) ولا يكتفي بإصدار النظام. الجدول التالي يصف النتيجة التي يعيدها
المُسبِر (probe) في الكود، وهو مشترك بين الشركتين.

| القدرة | النتيجة عند توفر الميزة | ملاحظة |
|---|---|---|
| `tree` | مدعوم | يحتاج `Runtime.evaluate`؛ غير مدعوم إذا لم يتوفر |
| `dom` | مدعوم | يحتاج `Runtime.evaluate` |
| `focus` | مدعوم | يحتاج `Runtime.evaluate` |
| `layout_direction` | مدعوم | يحتاج `Runtime.evaluate` |
| `fill` | مدعوم | تعديل قيم الحقول عبر DOM |
| `unicode_input` | محدود | تعديل قيمة DOM فقط، بلا محاكاة كاملة للوحة المفاتيح |
| `dpad` | مدعوم | يحتاج `Input.dispatchKeyEvent` وزر BACK معرّفاً؛ محدود إذا لم يكن BACK معرّفاً |
| `key_press` | محدود | الإدخال والرجوع والحذف للخلف وTab فقط؛ يحتاج `Input.dispatchKeyEvent`، وغير مدعوم إن غاب |
| `screenshot` | مدعوم | يحتاج `Page.captureScreenshot` |
| `tap` و`long_press` | غير مدعوم | اللمس غير مدعوم على واجهة الويب للتلفاز |
| `physical_swipe` و`logical_navigation` | غير مدعوم | الإيماءات والتنقل بالسحب غير مدعومين |
| `video` | غير مدعوم | غير متاح على واجهة الويب للتلفاز |
| `app_install` و`app_reset` | غير مدعوم | دورة حياة التطبيق تتم بأداة الشركة المصنِّعة |

## أهداف متصفح Tizen: المفاتيح والنص والتركيز

تسري هذه القواعد على هدف `tizen` الذي يحدد `devtools` ([إعداد التلفاز](tv-setup.md#samsung-tizen-في-متصفح)).

يرسل `press_dpad` (في YAML وMCP) أيضاً مفاتيح الألوان أدناه. وهي تعمل على أهداف متصفح Tizen، وعلى أهداف ويب التلفاز الأخرى، وعلى Android وAndroid TV (`KEYCODE_PROG_RED` … `KEYCODE_PROG_BLUE`)، حيث تتجاهلها معظم التطبيقات ما لم تعالج هذه المفاتيح. وعلى تلفاز Samsung فعلي لا يصل مفتاح اللون إلى التطبيق إلا بعد `tizen.tvinputdevice.registerKey`؛ ولا يتحقق تشغيل المتصفح من ذلك.

| مفتاح `press_dpad` | رمز المفتاح | `key` |
|---|---|---|
| `RED` | 403 | `ColorF0Red` |
| `GREEN` | 404 | `ColorF1Green` |
| `YELLOW` | 405 | `ColorF2Yellow` |
| `BLUE` | 406 | `ColorF3Blue` |

يضيف `press_dpad` (في YAML وMCP) مفاتيح الوسائط أدناه، على Tizen فقط؛ وترفضها المنصات الأخرى بالرمز `UNSUPPORTED_CAPABILITY`.

| مفتاح `press_dpad` | رمز المفتاح | `key` |
|---|---|---|
| `MEDIA_PLAY` | 415 | `MediaPlay` |
| `MEDIA_PAUSE` | 19 | `MediaPause` |
| `MEDIA_PLAY_PAUSE` | 10252 | `MediaPlayPause` |
| `MEDIA_STOP` | 413 | `MediaStop` |
| `MEDIA_FAST_FORWARD` | 417 | `MediaFastForward` |
| `MEDIA_REWIND` | 412 | `MediaRewind` |
| `MEDIA_NEXT` | 10233 | `MediaTrackNext` |
| `MEDIA_PREVIOUS` | 10232 | `MediaTrackPrevious` |

- يُرفض `HOME` على Tizen.
- يقبل `press_key` على Tizen `enter` و`back` و`backspace` و`tab` فقط؛ ويُرفض `home` و`search`.
- يعمل `erase_text` على حقول DOM؛ و`chars: 0` يمسح الحقل.
- يُرفض `fill` مع `inputMode: ime`.
- التركيز: لا يُعدّ `<html>` ولا `<body>` بلا `tabindex` مُركَّزاً عليه أبداً. وعند ضبط `focusClass` تكون العناصر التي لها ذلك الصنف هي المُركَّز عليها ([إعداد التلفاز](tv-setup.md#التركيز-المعروض-بصنف-css)).
- لغة الصفحة: تُقرأ `locale` و`layoutDirection` للشاشة عند `<body>` (موروثتين من `<html>`). وإذا لم يذكر أيٌّ منهما اتجاهاً، فتُقرآن عند أقرب عنصر يحوي كل النصوص الظاهرة. وإذا ضبط التطبيق القيمتين من سكربته بعد التحميل، فقد تُظهر الشاشة الأولى من `start_session` مع `launch: true` القيمتين الأوليين للصفحة. اقرأ الشاشة مرة أخرى بعد `wait_for`.
- الصناديق ذات الحجم الصفري: يُحكم على كل عنصر بنفسه، فتُوجد المحتويات التي تفيض عن غلاف بلا ارتفاع أو عرض. أما المحتويات التي يقصّها صندوق له `overflow: hidden` وبلا حجم فلا تُوجد. ويبقى الغلاف الذي له `id` في الشجرة من أجل `within`، مع `visible: false` وبلا نص: تحقق من محتوياته، لا من الغلاف.
- يطابق `label:` اسم إمكانية الوصول (`aria-label` أو `<label for>` أو `alt` أو `title`) أو نص العنصر نفسه؛ ويطابق `name:` اسم إمكانية الوصول وحده. وللكلمات المعروضة على الصفحة استخدم `text: {value: "…"}`. ونص العنصر هو النص الموجود فيه مباشرة، لا في أبنائه.
- التوقيت: عندما يتفاعل التطبيق خلال ثانية أو ثانيتين (مثلاً يفتح لوحة مفاتيحه الخاصة إذا لم يُكتب شيء)، أرسل المفتاح والكتابة في `execute_batch` واحد: `{"actions": [{"op": "press_dpad", "key": "SELECT"}, {"op": "fill", "target": {"selector": {"resourceId": "search"}}, "text": "Fahis"}]}`. فاستدعاءات MCP المنفصلة تضيف بينها وقت تفكير الوكيل نفسه. أما في اختبار YAML فتتوالى الخطوات فوراً أصلاً.
- المفاتيح بعد تغيّر الشاشة مباشرة: بعض التطبيقات تتجاهل OK أو Back مدة قصيرة بعد فتح الشاشة، وفاحِص يضغط خلال أجزاء من الثانية. انتظر حتى يثبت التركيز مدة أطول من ذلك، ثم اضغط. و`stableForMs` حقل في `wait` بجانب `predicate`؛ وتقبله `wait_for` في MCP أيضاً ([الانتظار والتحقق](waits-assertions.md#توقيت-الانتظار)).

  ```yaml
  - id: ready
    wait: {predicate: {kind: focused, selector: {resourceId: card-1}}, stableForMs: 500}
  - id: open
    press_dpad: {key: SELECT}
  ```
- يستخدم `no_overflow` مقاييس DOM للصفحة.

**حدود الهدف المتصفح:**

- تُؤهِّل تشغيلات Chrome بلا واجهة وChromium 63 مسار المتصفح وحده، ولا تُؤهِّل أي تلفاز Samsung أبداً. تبقى التلفازات الفعلية `غير مُختبَر على العتاد الفعلي` حتى تُشغَّل مجموعة اختبارات على أحدها وتوضع أدلتها في `qualification/`.
- المتصفح ليس تلفازاً: واجهات Samsung البرمجية بلغة JavaScript (`tizen.*` و`webapis.*` وAVPlay و`tvinputdevice`) غير موجودة، فالتطبيق الذي يحتاجها يلزمه بديل (stub) لتشغيلات المتصفح ([`initScript`](tv-setup.md#سكربت-قبل-تحميل-التطبيق))؛ ولا يُمثَّل فيديو DRM وAVPlay، ولا حدود الذاكرة، ولا أداء التلفاز.
- أحداث المفاتيح أحداث DevTools اصطناعية تُرسَل إلى الصفحة؛ ولا تثبت أن التطبيق سجّل المفتاح بـ`tizen.tvinputdevice.registerKey`.
- يقرّب Chromium 63 على سطح المكتب محرك تلفاز بهذا الإصدار؛ وليس هو بناء متصفح التلفاز.
- غير مدعوم: تطبيقات Tizen الأصلية، وSmart Hub والنوافذ المتراكبة للنظام، و`HOME`، واللمس والسحب، والتقاط الفيديو، وإعادة ضبط التطبيق (`clear_data`)، وتثبيت `.wgt` وتشغيله على هدف متصفح، و`tizen.bat` على Windows. `unicode_input` محدود: يعدّل فاحِص قيمة DOM، لا لوحة مفاتيح التلفاز على الشاشة.
- ما زالت صيغتا `sdb shell 0 debug` و`sdb forward` من وثائق Samsung ومن بيانات اختبار مصطنعة.

## حدود التغطية

- النوافذ المتراكبة الأصلية وواجهات النظام ومربعات الحوار التي يرسمها التلفاز لا تُغطّى أبداً، لا بالاختبار ولا بالوصف.
- زر HOME غير مدعوم في واجهة الويب للتلفاز.
- نتائج الجدول تصف الكود والاختبارات، وليست شهادة تشغيل على جهاز. الأجهزة الفعلية تبقى غير مُختبَرة حتى تُجرى عليها الاختبارات.
