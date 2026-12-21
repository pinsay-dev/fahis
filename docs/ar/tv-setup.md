---
topic: tv-setup
title: إعداد التلفاز
---

# إعداد التلفاز

> **الحالة:** لم يُختبر أي مسار على تلفاز فعلي (D49). تعمل تطبيقات ويب Samsung Tizen عبر `fahis run` وMCP في متصفح (Chrome بلا واجهة وChromium 63، راجع [مصفوفة الدعم](support-matrix.md))؛ ومسار التلفاز عبر `sdb` غير مربوط بعد. راجع [مصفوفة توافق التلفاز](tv-compatibility.md).

يصف هذا الدليل تجهيز المضيف لمسارين: Samsung Tizen وLG webOS. يتصل فاحِص بتطبيق الويب على التلفاز عبر بروتوكول CDP،
وتتم عمليات التثبيت والتشغيل بأداة الشركة المصنِّعة المثبّتة على جهازك.

## قواعد عامة

- فاحِص لا يحزم أدوات الشركات المصنِّعة ولا ينزّلها. ثبّت الأدوات بنفسك واجعلها متاحة في `PATH`.
- اتصال CDP محصور بالحلقة المحلية (loopback). يرفض فاحِص أي عنوان غير loopback.
- التطبيق المرجعي للاختبار هو `examples/demo-web`؛ راجع [README الخاص به](../../examples/demo-web/README.md).

## Samsung Tizen في متصفح

الهدف `tizen` الذي يحدد `devtools` **هدف متصفح**: يشغّل فاحِص تطبيق الويب في متصفح مبني على Chromium عبر منفذ DevTools الخاص به، ويعمل `fahis run` وMCP عليه. لا يدخل أي تلفاز في ذلك. استخدمه في CI وعند غياب التلفاز. وتأتي التلفازات بمحركات متصفح قديمة، فيمكنك أيضاً تشغيل المجموعة نفسها على Chromium قديم.

شغّل المتصفح بمنفذ DevTools على الحلقة المحلية (loopback) وعنوان التطبيق:

```text
chrome --headless=new --remote-debugging-port=9222 <app URL>
```

ثم اكتب الهدف في `fahis.config.json`:

```json fahis-config
{
  "schemaVersion": 1,
  "language": "ar",
  "targets": {
    "tv": {
      "platform": "tizen",
      "app": "FahisDemo0.demoweb",
      "devtools": "http://127.0.0.1:9222",
      "page": "demo-web"
    }
  },
  "allowedApps": ["FahisDemo0.demoweb"]
}
```

أو دع فاحِص يكتبه:

```sh
fahis target add tv --platform tizen --app FahisDemo0.demoweb --devtools http://127.0.0.1:9222 --page demo-web
```

حدّد واحداً فقط من `device` و`devtools` في الهدف `tizen`؛ ويُرفض `devtools` مع `worker`.

**اختيار الصفحة.** يختار `page` (اختياري) الصفحة: جزء مسار أو بادئة عنوان http(s). وبدونه يطابق فاحِص جزء المسار المأخوذ من معرّف التطبيق: معرّف تطبيق Tizen ‏`<package>.<name>` (حزمة من 10 أحرف) يطابق `/<package>/` (‏`FahisDemo0.demoweb` يطابق `/FahisDemo0/`)؛ وأي قيمة أخرى لـ`app` تُطابَق كـ`/<app>/`. إن لم تطابق أي صفحة يفشل التشغيل بالرمز `PREREQUISITE_MISSING` ويذكر الصفحات المفتوحة (دون الاستعلام أو الجزء أو بيانات المستخدم)؛ وإن طابقت أكثر من صفحة فبالرمز `AMBIGUOUS_SELECTOR`. تشغّل جلسة واحدة صفحة واحدة: والجلسة الثانية عليها تحصل على `SESSION_BUSY`.

**الأخطاء.** إذا كانت نقطة النهاية متوقفة: `PREREQUISITE_MISSING` مع "the DevTools endpoint http://127.0.0.1:9222 does not answer; start the browser with --remote-debugging-port=9222". ونقطة نهاية أو WebSocket لصفحة خارج الحلقة المحلية هي `POLICY_DENIED`.

**التشغيل وإعادة الضبط.** يربط `setup.launch: true` بالصفحة المفتوحة مع التحذير "browser DevTools targets do not launch a .wgt: Fahis attached to the open page". ومع ضبط `initScript` يعيد تحميل الصفحة بدلاً من ذلك ([أدناه](#سكربت-قبل-تحميل-التطبيق)). أما `reset: clear_data` وخيار اللغة وإجراءات `launch` فتفشل بالرمز `UNSUPPORTED_CAPABILITY`. ويرفض `fahis app install|launch|stop` هدف المتصفح أيضاً (`UNSUPPORTED_CAPABILITY`).

**doctor.** يفحص `fahis doctor --platform tizen` نقطة نهاية كل هدف متصفح (`tizen.devtools.NAME`، راجع [فحوص doctor](#فحوص-doctor)). ويسمّي تقرير `fahis run --report json` المتصفح: في `device` الاختبار الحقلان `mode` (`devtools`) و`engine` (سلسلة Browser من `/json/version` للمتصفح، مثل `HeadlessChrome/63.0.3239.0`).

**محرك قديم.** يضم [متصفح Tizen، Chromium 63](../../qualification/tizen-browser-chromium63.md) ملف Dockerfile والغلاف البديل لـ Chrome اللذين شغّلا المجموعة على Chromium 63.0.3239.0. متصفح عام 2017 فيه ثغرات أمنية معروفة: شغّله داخل حاوية بلا شبكة فقط، وعلى التطبيق قيد الاختبار فقط.

**حدود الهدف المتصفح:**

- تُؤهِّل تشغيلات Chrome بلا واجهة وChromium 63 مسار المتصفح وحده، ولا تُؤهِّل أي تلفاز Samsung أبداً. تبقى التلفازات الفعلية `غير مُختبَر على العتاد الفعلي` حتى تُشغَّل مجموعة اختبارات على أحدها وتوضع أدلتها في `qualification/`.
- المتصفح ليس تلفازاً: واجهات Samsung البرمجية بلغة JavaScript (`tizen.*` و`webapis.*` وAVPlay و`tvinputdevice`) غير موجودة، فالتطبيق الذي يحتاجها يلزمه بديل (stub) لتشغيلات المتصفح ([`initScript`](tv-setup.md#سكربت-قبل-تحميل-التطبيق))؛ ولا يُمثَّل فيديو DRM وAVPlay، ولا حدود الذاكرة، ولا أداء التلفاز.
- أحداث المفاتيح أحداث DevTools اصطناعية تُرسَل إلى الصفحة؛ ولا تثبت أن التطبيق سجّل المفتاح بـ`tizen.tvinputdevice.registerKey`.
- يقرّب Chromium 63 على سطح المكتب محرك تلفاز بهذا الإصدار؛ وليس هو بناء متصفح التلفاز.
- غير مدعوم: تطبيقات Tizen الأصلية، وSmart Hub والنوافذ المتراكبة للنظام، و`HOME`، واللمس والسحب، والتقاط الفيديو، وإعادة ضبط التطبيق (`clear_data`)، وتثبيت `.wgt` وتشغيله على هدف متصفح، و`tizen.bat` على Windows. `unicode_input` محدود: يعدّل فاحِص قيمة DOM، لا لوحة مفاتيح التلفاز على الشاشة.
- ما زالت صيغتا `sdb shell 0 debug` و`sdb forward` من وثائق Samsung ومن بيانات اختبار مصطنعة.

### التركيز المعروض بصنف CSS

كثير من تطبيقات ويب التلفاز لا تنقل تركيز المتصفح أبداً: تضع صنفاً على العنصر المضيء. سمِّ ذلك الصنف في `focusClass`، بلا النقطة:

```json
"tv": {
  "platform": "tizen",
  "app": "FahisDemo0.demoweb",
  "devtools": "http://127.0.0.1:9222",
  "page": "demo-web",
  "focusClass": "f"
}
```

عندها يتبع المسند `focused` و`state: {focused: true}` و`get_focused_element` الصنفَ، ويُتجاهل تركيز المتصفح نفسه. ولا تُحتسب العناصر المخفية التي تحتفظ بالصنف. وإذا كان الصنف على صف وعلى بطاقة داخله معاً فالبطاقة هي المُركَّز عليها. للتحقق من بطاقة مضيئة بلا `id`، تحقق من أن عنوانها يقع داخل العنصر المُركَّز عليه:

```yaml
assert: {predicate: {kind: within_bounds, selector: {text: {value: "Movies"}}, other: {resourceIdRegex: ".*", state: {focused: true}}}}
```

### سكربت قبل تحميل التطبيق

التطبيق الذي يحتاج `window.tizen` أو `webapis` لا يجد أياً منهما في المتصفح. ضع بديلاً في ملف وسمِّه في `initScript` (`"initScript": "stubs/tizen-stub.js"`):

```js
// stubs/tizen-stub.js: only what your app calls
window.tizen = {
  application: {
    getCurrentApplication: function () {
      return { appInfo: { id: 'FahisDemo0.demoweb' }, exit: function () {} };
    }
  },
  tvinputdevice: { registerKey: function () {}, unregisterKey: function () {} }
};
```

مع `launch: true` (في YAML ‏`setup.launch`، وفي MCP ‏`start_session`) يعيد فاحِص تحميل الصفحة المفتوحة، ويعمل الملف قبل سكربتات التطبيق نفسه، في كل مستند وإطار تحمّله الصفحة خلال تلك الجلسة. وإعادة التحميل تعيد تشغيل التطبيق، فتضيع حالته في الذاكرة. ومع `launch: false` تُترك الصفحة كما هي ويقول تحذير إن السكربت لم يعمل. الملف المفقود أو الفارغ، أو الأكبر من 1 MiB، أو السكربت الذي لا يستطيع هذا المتصفح تحليله، يفشل بالرمز `INVALID_INPUT` ولا تُمسّ الصفحة؛ فاكتب البديل بلغة JavaScript الخاصة بأقدم محرك تختبر عليه. والخطأ الذي يُرمى أثناء تشغيل البديل لا يظهر إلا في وحدة تحكم المتصفح. وما دام `initScript` مستخدماً تُصرف مربعات حوار `alert` و`confirm` و`prompt`.

## Samsung Tizen

مسار التلفاز عبر `sdb` (هدف يحدد `device`) غير مربوط بعد: يرفضه `fahis run` وMCP بالرمز `UNSUPPORTED_CAPABILITY`. تصف الخطوات أدناه ما سيستخدمه هذا المسار.

1. ثبّت Tizen Studio CLI على المضيف، بحيث يكون الأمران `sdb` و`tizen` متاحين في `PATH`.
2. فعّل وضع المطوّر على التلفاز وفق توثيق Samsung، وصِله بالشبكة نفسها التي يعمل عليها المضيف.
3. اعرف الرقم التسلسلي للتلفاز بالأمر `sdb devices`.
4. ثبّت الحزمة `.wgt`. يشغّل فاحِص الأمر بهذه الصيغة:

   ```text
   tizen install -n <اسم-ملف-الحزمة>.wgt -s <الرقم-التسلسلي> -- <مجلد-ملف-الحزمة>
   ```

   يشترط فاحِص أن يكون ملف الحزمة بامتداد `.wgt`.
5. شغّل التطبيق بوضع التصحيح: `sdb -s <الرقم-التسلسلي> shell 0 debug <appid>`. يقرأ فاحِص منفذ التصحيح من الخرج
   (النمط `port: N`).
6. وجّه منفذاً محلياً إلى منفذ التلفاز: `sdb -s <الرقم-التسلسلي> forward tcp:<محلي> tcp:<منفذ-التلفاز>`.
   يزيل فاحِص هذا التوجيه عند إغلاق الجلسة.
7. زر الرجوع (BACK) في Tizen هو `XF86Back` ورمزه `10009`.

> **تنبيه:** صيغ `sdb shell 0 debug` و`sdb forward` وخرج منفذ التصحيح مبنية على وثائق Samsung العامة وعلى أمثلة
> مصطنعة في الاختبارات، ولم يُتحقق منها مع أداة `sdb` حقيقية (انظر T65 في سجل العمل).

**اختيار صفحة CDP:** يختار فاحِص صفحة CDP من معرّف الحزمة (package id) للتطبيق. إذا لم تطابق أي صفحة، أو طابقت أكثر من
صفحة، يعيد فاحِص خطأً ولا يخمّن صفحة.

**Windows:** أداة `tizen.bat` على Windows غير مُختبَرة للاستخدام مع فاحِص.

## LG webOS

> **الحالة الحالية:** أتمتة webOS غير متاحة الآن. نفق المفتش الأصلي في `ares-inspect` الإصدار `3.2.6` يستمع على جميع
> واجهات الشبكة، لا على الحلقة المحلية وحدها. يرفض فاحِص هذا النفق (`PolicyDenied`) قبل تنفيذ أي أمر، لذلك لا تعمل
> الخطوة 6 أدناه، ولن تعمل أتمتة webOS حتى يُعتمد نقل مربوط بالحلقة المحلية (loopback).

1. ثبّت `@webos-tools/cli` الإصدار `3.2.6` على المضيف. يحتاج فاحِص إلى الأدوات الخمس التالية:
   `ares-install` و`ares-launch` و`ares-inspect` و`ares-setup-device` و`ares-device`.
   لدى فاحِص دوال لفحص إصدار الأدوات الخمس (الإصدار المتوقع `3.2.6`)، لكن الاتصالات والتقارير لا تستدعيها بعد؛ هذا عمل تكامل معلّق.
2. أضف التلفاز بنفسك بالأمر `ares-setup-device`. يعرض فاحِص الأجهزة من `ares-setup-device --list` ولا يضيف أي جهاز.
3. فعّل وضع المطوّر على التلفاز وفق توثيق LG.
4. ثبّت حزمة `.ipk`:

   ```text
   ares-install -d <اسم-الجهاز> <ملف>.ipk
   ```

   قبل استدعاء الأداة يقرأ فاحِص ملف `.ipk` ويتحقق من حقل `Package` في `control`. إذا لم يطابق معرّف الحزمة معرّف
   التطبيق المطلوب، يرفض فاحِص العملية قبل أن ينفّذ أي أمر على الجهاز.
5. شغّل التطبيق بـ `ares-launch -d <اسم-الجهاز> <appid>`، وأغلقه بـ `ares-launch -d <اسم-الجهاز> --close <appid>`.
6. نفق المفتش (inspector tunnel): `ares-inspect -d <اسم-الجهاز> --app <appid>`. تختار الأداة منفذاً محلياً وتطبعه،
   ويقرأ فاحِص العنوان من الخرج، ويقبل فقط `localhost` أو `127.0.0.1`. الإصدار `3.2.6` يحتوي على خيار مخفي لتحديد
   المنفذ هو `--host-port` (أو `-P`)، لكن فاحِص لا يستخدمه، ويترك الأداة تختار المنفذ. هذه الخطوة معطّلة حالياً
   (راجع الحالة أعلاه).
7. زر الرجوع (BACK) في webOS هو `GoBack` ورمزه `461`.

**Windows:** ملفات `.cmd` التي ينشئها npm تُشغَّل عبر Node وملف JavaScript الرئيسي للحزمة، ولم يُجرَّب هذا المسار على
Windows بعد.

## فحوص doctor

يشغّل `fahis doctor` فحوص التلفاز، ولا يفعل ذلك إلا إذا طلبت المنصة (`--platform tizen` أو `--platform webos`)؛
وإلا فتظهر بالحالة `not_applicable`.

- `tizen.devtools.NAME` (مع `--platform tizen`): فحص لكل هدف متصفح. ينجح إذا أجابت نقطة نهاية DevTools (وتذكر الأدلة سلسلة Browser)، ويفشل إذا لم تجب.

- `tizen.tools` (مع `--platform tizen`): يشغّل `sdb version` و`tizen version`. يفشل إذا غابت أداة عن PATH أو لم تطبع
  إصدارًا. وإذا عملت الأداتان يبقى التحذير قائمًا لأن Tizen TV 7.0 غير مُختبَر على العتاد الفعلي (D49). ويظهر `not_applicable` إذا كان كل هدف `tizen` هدف متصفح.
- `webos.tools` (مع `--platform webos`): يشغّل `--version` على أدوات `ares-*` الخمس. يفشل إذا غابت إحداها، ويحذّر إذا
  كان أي إصدار غير 3.2.6 (الإصدار المُختبَر)، وينجح إذا كانت الخمس كلها 3.2.6.
- `webos.inspector_transport` (مع `--platform webos`): يفشل دائمًا في هذا الإصدار. فأداة `ares-inspect` الأصلية تمرّر
  المفتش على جميع واجهات الشبكة، ويرفضها فاحِص حتى يُعتمد نقل مربوط بالحلقة المحلية (loopback).

تثبّت الأدوات بنفسك؛ والمدخلان المقفلان في `drivers.lock.json` هما `tizen-studio-cli` و`webos-tools-cli`.

## تطبيق الاختبار

التطبيق المرجعي `examples/demo-web` صفحة ويب ثابتة بلا أداة بناء. تستخدمه الاختبارات كمثبّت (fixture) لأن سلوكه
معروف. وتغليفه لـ Tizen (`config.xml`) ولـ webOS (`appinfo.json`) موجود في `examples/demo-web/packaging/`.

## اختبار Chrome بلا واجهة

يشغّل اختبار `webtv` متصفح Chrome بوضع `--headless=new`، ويفتح `examples/demo-web/index.html` عبر CDP.
يحتاج الاختبار إلى تحديد ملف Chrome التنفيذي في المتغير `FAHIS_CHROME`؛ إذا لم يُحدَّد يُتخطى الاختبار.

## حدود

- لا تُغطّى النوافذ المتراكبة الأصلية ولا واجهات النظام ومربعات حوار التلفاز.
- زر HOME غير مدعوم على التلفاز، ويرفضه فاحِص بالخطأ `UnsupportedCapability`.
- الفيديو غير مدعوم، ولا تُدعم لمس الشاشة أو الإيماءات.
