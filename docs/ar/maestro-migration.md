---
topic: maestro-migration
title: الانتقال من Maestro
---

# الانتقال من Maestro

تربط هذه الصفحة كل تركيب في [Maestro](https://maestro.mobile.dev) بما يقابله في فاحِص. كُتبت من نقل حقيقي: نُقلت أربع رحلات لتطبيق عربي (تسجيل الدخول، والتهيئة، والرئيسية، والدولاب) من Maestro إلى فاحِص، وكل تركيب تعذّر نقله أو اضطُرّ إلى تضييقه أو بقي خارج الاختبار مغطّى هنا. وحيث لا مقابل في فاحِص يقول الجدول ذلك ويعطي البديل.

## فروق تغيّر طريقة النقل

- **النصوص والمعرّفات.** يعامل Maestro قيم `text` و`id` تعابيرَ نمطية. وفي فاحِص القيمة العادية مقارنة حرفية (مُطبَّعة وفق ملف المطابقة): اكتب `text: {value: "…"}` لنص عادي، و`regex` أو `contains` أو `resourceIdRegex` أو `accessibilityIdRegex` لنمط. الأنماط من نوع [RE2](https://github.com/google/re2/wiki/Syntax)، مثبَّتة كمطابقة كاملة، بلا نظر أمامي (lookahead) ولا مراجع خلفية؛ ويعمل `(?i)`.
- **المطابقة العربية مفعّلة افتراضياً.** يتجاهل الملف الافتراضي `ar` التشكيل والتطويل، ويوحّد صور الألف والياء والتاء المربوطة، ويعدّ الأرقام العربية الهندية واللاتينية متساوية في المقارنات العادية، فالتعبير النمطي المكتوب في Maestro ليتحمل هذه الصور يصبح غالباً `value` عادية ([ملفات المطابقة العربية](arabic-profiles.md)).
- **التحقق يراقب مرة واحدة.** تواصل تحققات Maestro البحث وقتاً قصيراً؛ أما `assert` في فاحِص فمراقبة جديدة واحدة. ضع `wait` (مزامنة) قبل `assert` (إثبات). والانتظار لا يُحتسب تحققاً أبداً.
- **لا إحداثيات ولا سكربتات ولا `index`.** يعمل فاحِص على عناصر يستطيع تسميتها بشكل فريد. والمحدّد الذي يطابق عنصرين هو `AMBIGUOUS_SELECTOR`، لا «أولهما» أبداً.
- **كل تكرار محدود**، وكل حلقة وشرط والتقاط ظاهر في الملف وفي النتائج.

## Maestro ← فاحِص

| Maestro | فاحِص | ملاحظات |
|---|---|---|
| `assertVisible: "text"` | `assert` مع `kind: visible` (أو `exists`) و`selector.text.value` | مع الملف الافتراضي `ar` تتطابق صور الكتابة. أضف `wait` أولاً إن كانت الشاشة تستقر بعد. |
| `assertVisible: {id: "a\|b\|c"}` (بدائل) | `selector: {resourceIdRegex: "a\|b\|c"}` | خطوة `exists` واحدة تحل محل قائمة فحوص حرفية. و`accessibilityIdRegex` لمعرّفات إمكانية الوصول. |
| `assertVisible: {id: "x", text: ".*فقرة.*"}` | `selector: {resourceId: x, text: {contains: "فقرة"}}` | يُجمع `id` و`text` بـ AND في محدّد واحد. ويبقى التعبير النمطي `regex: ".*فقرة.*"`. |
| `assertVisible: {id: x, enabled: false}` | `selector: {resourceId: x, state: {enabled: false}}` | لـ `state` أيضاً `checked` و`selected` و`focused` و`visible`. |
| `assertVisible: {id: a, rightOf: {id: b}}` | `assert` مع `kind: relation` و`relation: right_of` و`selector: a` و`other: b` | يجب أن يكون المحدّدان فريدين. و`below` و`above` و`leftOf` تقابلها `below` و`above` و`left_of`. |
| `assertVisible: {id: "tile-.*", index: 0}` | لا مقابل | لا يختار فاحِص العنصر رقم n من عدة مطابقات. أعطِ كل عنصر محدّداً فريداً (`resourceId: "tile-${ITEM}"`) ثم استخدم `relation`. |
| `assertNotVisible: "text"` / `{id: x}` | `assert` مع `kind: absent` والمحدّد نفسه | الغياب عدّ بصفر. أما `kind: text` مع `negate` فليس مثله: فهو يحتاج وجود العنصر. |
| `assertNotVisible: "(?i).*(guest\|skip).*"` (نمط، بلا حساسية للحالة) | `kind: absent` و`selector: {text: {regex: "(?i).*(guest\|skip).*"}}` | خطوة واحدة بدل غياب حرفي لكل بديل. |
| `assertNotVisible: {id: ".*(email\|password).*"}` | `kind: absent` و`selector: {resourceIdRegex: ".*(email\|password).*"}` | |
| `extendedWaitUntil: {visible: X, timeout: 10000}` | `wait` مع `kind: visible` و`timeoutMs: 10000` | يصبح `notVisible` هو `kind: absent`. والانتظار على نمط نصي ممكن: `selector: {text: {regex: "الرياض · [٠-٩]+° .+"}}`. |
| `waitForAnimationToEnd` | `wait` بالشرط الذي تحتاجه تالياً مع `stableForMs: 500` | يجب أن يبقى الشرط متحققاً دون تغيّر طوال تلك المدة. ولا يوجد شرط «استقرت الشاشة» بالتصميم. |
| `scrollUntilVisible: {element: X, direction: DOWN}` | `swipe` مع `until: {selector: X}` و`maxSwipes` | يتوقف حين يظهر العنصر كاملاً، أو عند نهاية القائمة، أو بعد `maxSwipes`. انظر أدناه. |
| `swipe: {start: "90%,50%", end: "10%,50%"}` | `swipe` مع `direction` وعنصر `target` | لا إحداثيات ولا نسب: السحب على حاوية التمرير لعنصر. انظر المثال أدناه. |
| `swipe: {direction: UP}` | `swipe: {direction: up}` | بدون هدف يكون السحب على نافذة العرض. و`distance` من 0.1 إلى 0.9، و`durationMs` من 50 إلى 5000. |
| `tapOn: "text"` / `{id: x}` | `tap` مع `target.selector` | يجب أن يكون الهدف عنصراً واحداً؛ وينتظر فاحِص استقراره ثم ينقر مرة واحدة. يطابق `selector.label` النص أو تسمية الإتاحة، كما يفعل `text` في Maestro. |
| `tapOn: {point: "50%,50%"}` | لا مقابل | لا نقر بالإحداثيات. اختر عنصراً. |
| `tapOn: {text: "Cancel\|إلغاء", optional: true}` | `tap` مع `selector.text.regex: "Cancel\|إلغاء"` و`skipIfAbsent: true` | يتحمل **الغياب وحده** (بعد `absentTimeoutMs`، الافتراضي 3000). والهدف الملتبس أو المعطّل يفشل أيضاً. أما `optional` في فاحِص فله معنى آخر (قدرة غير مدعومة). |
| `repeat: {times: 5, commands: […]}` | `repeat: {times: 5, steps: […]}` | `times` مطلوب (من 1 إلى 100). |
| `repeat: {while: {notVisible: X}, commands: […]}` | `repeat: {times: N, while: {kind: absent, selector: X}, steps: […]}` | الحلقة تحتاج حداً دائماً. و`while` بلا `times` في Maestro لا مقابل له. تحقق من النتيجة بـ `assert` بعدها. |
| `runFlow: sub.yaml` | `run_flow: {file: flows/sub.fahis-flow.yaml}` | لملفات التدفق `kind: flow` و`params` و`steps`؛ وتبقى داخل المشروع. |
| `runFlow: {file: sub.yaml, env: {A: 1}}` | `run_flow: {file: …, params: {A: "1"}}` | تُعلن في `params` التدفق (مطلوبة، أو بقيمة `default`)؛ وتُستخدم `${A}` في داخله. و`fahis run --var A=1` يستبدل متغيرات الاختبار. |
| `runFlow: {when: {visible: X}, file: …}` | `run_flow: {when: {visible: X}, file: …}` | يأخذ `when` واحداً من `visible` أو `absent` أو `platform`. |
| `runFlow: {when: {notVisible: X}, …}` | `run_flow: {when: {absent: X}, …}` | |
| `runFlow: {when: {platform: Android}, …}` | `run_flow: {when: {platform: [android]}, …}` | |
| `runFlow: {when: {true: "${js}"}, …}` | لا مقابل | لا تعابير. استخدم `visible` أو `absent` أو `platform`. |
| `runFlow: {commands: […]}` | `run_flow: {steps: […]}` | |
| `launchApp: {clearState: true, permissions: {location: allow}}` | `launch: {appId: "$app", clearState: true, permissions: {location: allow}}` | أذونات مسمّاة فقط (`location` و`camera` و`microphone` و`photos` و`notifications` و`contacts` و`calendar`)؛ ولا يوجد `all`. و`clearState` لـ Android فقط. و`permissions: {camera: unset}` تعمل كما في Maestro (العودة إلى «لم يُسأل»). |
| `launchApp: {arguments: {key: value}}` | `launch: {appId: "$app", arguments: {key: value}}` | نصوص وأعداد صحيحة وقيم منطقية؛ والسر هو `{secret: name}`. في Android: إضافات Intent على نشاط الإطلاق؛ وفي محاكيات iOS: وسائط تشغيل. يُوقَف التطبيق أولاً كما في Maestro. ولا يستطيع فاحِص تسمية نشاط آخر. وليست متاحة في `setup`: استخدم `setup.launch: false` وخطوة `launch` أولى. |
| `clearState` | `clear_state: {}` (أو `appId`) | Android فقط. و`setup.reset: clear_data` يفعل الأمر نفسه قبل الاختبار. |
| `stopApp` | `terminate: {appId: "$app"}` | |
| `openLink: "scheme://path"` | `open_link: {url: "…"}` | يفتح في `appId` (الافتراضي `$app`). والمخططات `file` و`content` و`javascript` و`intent` و`data` مرفوضة. |
| `pressKey: Home` / `Enter` / `Back` | `press_key: {key: home}` / `enter` / `back` | وأيضاً `backspace` و`tab` و`search`. مفاتيح الصوت والطاقة والريموت غير متاحة. وعلى محاكيات iOS `back` و`search` غير مدعومين. |
| `hideKeyboard` | `hide_keyboard: {}` | لا يضغط رجوع أبدًا دون لوحة مفاتيح ظاهرة. |
| `back` | `press_key: {key: back}` | Android فقط. |
| `eraseText: 5` | `erase_text: {target: …, chars: 5}` | يحتاج فاحِص حقلاً هدفاً. وبدون `chars` يُمسح الحقل. |
| `inputText: "..."` | `fill: {target: …, text: "..."}` | يمر النص العربي عبر لوحة مفاتيح فاحِص (`inputMode: auto`)، انظر [إدخال Unicode](unicode-input.md). |
| `copyTextFrom: {id: x}` ثم `${maestro.copiedText}` | `copy_text: {target: …, from: text, into: name}` ثم `${name}` | أعلن `captures: [name]`. ولا يُقرأ عنصر حساس أبداً. وتُسجَّل القيمة في `run.json`. |
| `assertTrue: ${output.a != output.b}` | `copy_text` إلى التقاط، ثم `assert` من النوع `kind: text` مع `expected: "${a}"` و`negate: true` | «مختلف عمّا رأيته سابقاً». انظر المثال. |
| `assertTrue: ${js}` (تعابير أخرى) | لا مقابل | انظر «السكربتات» أدناه. |
| `evalScript` / `runScript` | لا مقابل | انظر «السكربتات» أدناه. |
| `addMedia: [photo.jpg]` | `add_media: {files: [fixtures/photo.jpg]}` | المسارات داخل مجلد الاختبار؛ ويجب أن تكون الملفات موجودة عند التحقق من الاختبار. |
| `takeScreenshot: name` | لا خطوة | تأخذ الخطوة الفاشلة لقطة مخفية تلقائياً ([الاختبارات السلبية](negative-tests.md#لقطة-الفشل))؛ و`visual_match` يقارن بخطوط أساسية ([الخطوط الأساسية البصرية](baselines.md))؛ و`capture_screenshot` في MCP يتبع `privacy.screenshots`. |
| تدفق يجب أن يفشل | `expect: {result: failed, step: …, errorCode: …}` | لا خيار في Maestro؛ انظر [الاختبارات السلبية](negative-tests.md#الكتلة-expect). |
| انهيار التطبيق يُرى مهلةً للأمر التالي | `PRECONDITION_FAILED` بعد 3 ثوانٍ | حارس الواجهة الأمامية `defaults.foregroundGuardMs` ([الاختبارات السلبية](negative-tests.md#حارس-الواجهة-الأمامية)). |
| بيئة `${ID}` في المحدّدات | `${name}` في `resourceId` و`accessibilityId` وتعابير المعرّفات النمطية و`contains` و`regex` و`value` | تُعلن المتغيرات تحت `variables` ويستبدلها `--var`. |

## السكربتات: لماذا لا `evalScript` ولا `runScript`

السكربت يجعل إعادة التشغيل تعتمد على شيفرة لا يمكن فحصها قبل تشغيلها. يتحقق فاحِص من الاختبار ساكناً، ولا يستدعي نموذجاً أثناء إعادة التشغيل أبداً، ولا يشغّل أبداً JavaScript أو أوامر شل أو روابط مشغّل عشوائية ([SPEC §2.2](../../SPEC.md)). وأغلب السكربتات في التدفقات الحقيقية تحسب واحداً من أربعة أشياء، ولكل منها صيغة في فاحِص:

| ما كان يفعله السكربت | استخدم |
|---|---|
| فحص نص مقابل نمط أو قائمة | `kind: text` مع `regex` أو `contains` أو `expected`، و`negate: true` لـ «لا يطابق» |
| تذكّر قيمة ومقارنتها لاحقاً | `copy_text` إلى اسم في `captures`، ثم `${name}` في فحص `text` لاحق |
| فحص نظام الأرقام المعروض | `kind: digits` |
| اختيار فرع | `run_flow` مع `when`، أو `repeat` مع `while` |

وإن كان سكربتك يفعل شيئاً آخر، كحساب على رقم ملتقط أو استدعاء واجهة برمجية، فأبقِ تلك الخطوة في الأداة التي تشغّل `fahis run` ومرّر النتيجة بـ `--var`.

## تدفق «لا أرقام لاتينية» قبل وبعد

يتحقق تدفق Maestro الفرعي من أن لا نص على الشاشة يحوي رقماً لاتينياً. ويمنعه من الفشل على نصوص النظام نظرٌ أمامي سالب مع قائمة نصوص يدوية تخص النظام (ساعة شريط الحالة ونص البطارية وأعمدة Wi-Fi):

```yaml
appId: ${APP_ID}
---
- assertNotVisible:
    text: "^(?![01]$)(?!.*(${typeof EXCEPT === 'undefined' ? 'NO_EXCEPTION' : EXCEPT}|[0-9].?[AP]M|Wi-Fi bars|battery power|^[0-9][0-9]?:[0-9][0-9]|Battery [0-9]+ percent|^[2-5]G$|Android System notification)).*[0-9].*$"
```

وفي فاحِص هو خطوة واحدة:

```yaml fahis
schemaVersion: 1
name: Onboarding shows Arabic-Indic digits only
status: validated
platforms: [android]
app:
  android: com.example.closet
steps:
  - id: step-one-visible
    wait:
      predicate:
        kind: visible
        selector:
          text:
            contains: "١ من ٣"

  - id: no-latin-digits
    assert:
      predicate:
        kind: digits
        expected: arabic_indic
        except:
          - regex: "CC BY 4\\.0"
            match: exact
```

- يفشل `kind: digits` مع `expected: arabic_indic` حين يحوي أي نص أو اسم مفحوص `U+0030`–`U+0039` أو `U+06F0`–`U+06F9`؛ و`expected: latin` عكس ذلك.
- ينظر فقط في عناصر التطبيقات المسموح بها. على Android يتبع شريط الحالة والساعة والبطارية وظلة الإشعارات حزماً أخرى، فـ**لا قائمة نصوص نظام لصيانتها** ولا فشل كاذب من الساعة. وعلى محاكيات iOS، حيث لا يُبلَّغ عن حزمة، اسرد نصوص النظام في `except` أو أعطِ الفحص `selector`.
- `except` قائمة مطابقات نصية (`value` أو `contains` أو `regex`) لنص مسموح، كسطر ترخيص. ويُتخطّى العنصر المطابق.
- يسرد الفشل حتى خمسة عناصر مخالفة مع الرقم وموضعه، مثل `U+0031 DIGIT ONE`.
- وعند استخدامه ملف تدفق يمكن أن يكون الاستثناء معاملاً: `params: {except: {default: "NO_EXCEPTION"}}` و`except: [{regex: "${except}"}]`، ويُستدعى بـ `run_flow` من كل شاشة.

## السحب حتى الظهور (على عنصر)

تعتمد سحبات Maestro بالإحداثيات على الشاشة: شريط حالة بارتفاع آخر، أو كثافة مختلفة، تجعل النسب نفسها تقع في مكان آخر، والعنصر الذي بلغ نهاية قائمته يُسحب أعمى. أما فاحِص فيسحب حاوية التمرير الخاصة بالعنصر ويتوقف بالنظر:

```yaml fahis
schemaVersion: 1
name: Occasion chips scroll to the end
status: validated
platforms: [android]
app:
  android: com.example.closet
steps:
  - id: chips-to-sport
    swipe:
      direction: left
      distance: 0.9
      durationMs: 400
      target:
        selector:
          resourceId: occ-work
      until:
        selector:
          resourceId: occ-sport
        fully: true
      maxSwipes: 6

  - id: sport-in-view
    assert:
      predicate:
        kind: visible
        selector:
          resourceId: occ-sport
```

- السطح هو أقرب `scroll_container` فوق `occ-work`؛ أي صف الرقائق هنا، لا الشاشة كلها. وبدون `target` تكون نافذة العرض هي المسحوبة.
- بعد كل سحبة تُراقَب الشاشة. وتنجح الخطوة بمجرد أن يصبح `occ-sport` عنصراً واحداً ظاهراً كاملاً داخل نافذة العرض (`fully: true`، وهو الافتراضي).
- إن لم تغيّر السحبة شيئاً فقد انتهت القائمة: تفشل الخطوة بـ `reached the end after N swipes; … not found` مع أقرب العناصر، بدل المتابعة. وبعد `maxSwipes` (الافتراضي 10، حتى 50) تفشل بـ `not visible after N swipes`.
- `direction` هو الاتجاه الفيزيائي للإصبع.

وللسحب العادي `scrollUntilVisible` إلى عنصر قائمة، استخدم `target` للقائمة (أو احذفه للصفحة) وضع العنصر في `until`. انظر [الانتظار والتحقق](waits-assertions.md#السحب-حتى-الظهور).

## ما لا يفعله فاحِص (ولماذا)

- **السكربتات والتعابير.** يجب أن تكون إعادة التشغيل قابلة للفحص قبل تشغيلها ([أعلاه](#السكربتات-لماذا-لا-evalscript-ولا-runscript)).
- **النقر والسحب بالإحداثيات، و`index`.** تنكسر على حجم شاشة آخر؛ ويحتاج فاحِص عنصراً فريداً.
- **الحلقات غير المحدودة.** `repeat.times` من 1 إلى 100، وينفّذ التشغيل 10 000 خطوة كحد أقصى.
- **النظر الأمامي والمراجع الخلفية في الأنماط.** لا وجود لها في RE2؛ أعد الكتابة بـ `absent` أو `negate` أو `digits`.
- **إعادات المحاولة الخفية.** يُرسل الإجراء مرة واحدة. والخطوة المجهولة النتيجة لا تُعاد أبداً؛ استخدم `repeat` بشرط ظاهر حين يكون التكرار هو المطلوب.

## مغطّى بـ: كل تركيب لم يستطع النقل حمله

وسم نقل الرحلات الأربع كل سطر في Maestro بـ `same` أو `narrowed` أو `not portable` أو `harness` أو `retry dropped` أو `fixed scroll` أو `dropped`. وكل وسم غير `same` له الآن صيغة في فاحِص:

- [x] **not portable**، `assertNotVisible` لنمط نص أو معرّف (`guest|skip` و`birth|عمرك كام` و`email|password` و`يفتح لك|…` و`(gap|mult|view)-.*` وأنماط الأعداد): `kind: absent` مع `text.regex` أو `resourceIdRegex`.
- [x] **not portable**، `assertVisible` لنمط نص (`.*١ من ٣.*` و`.*كلاسيك رايق.*` و`.*الرياض.*`): `kind: exists` مع `text.contains` أو `text.regex`.
- [x] **not portable**، `assert-no-latin-digits` (ثلاث مرات في رحلة التهيئة): `kind: digits`، خطوة واحدة، بلا قائمة نصوص نظام.
- [x] **not portable**، `assertTrue ${output.reasoningOk}` (الجملة تتغير بين التشغيلات): `kind: text` مع `regex` مثل `.*\p{Arabic}.*`؛ والسكربت الذي يفحص ما لا يقوله نمط يبقى في الأداة المشغِّلة.
- [x] **not portable**، `assertTrue ${output.a != output.b}` (طقم الرياضة يختلف عن طقم العمل): `copy_text` و`kind: text` مع `negate: true`.
- [x] **not portable**، `assertVisible` لنمط معرّف مع `index` و`rightOf` (`tile-.*` يمين `tile-.*`، الفهرس 0): جزء النمط هو `resourceIdRegex`؛ أما `index` فلا مقابل له، فاستخدم محدّدات فريدة و`kind: relation`.
- [x] **not portable**، معرّف لا تكشفه شجرة إمكانية الوصول (`reasoning`): قيد منصة لا قيد فاحِص؛ تحقق من النص الظاهر بدلاً منه ([حدود إمكانية الوصول](accessibility-limits.md)).
- [x] **narrowed**، `assertVisible` مع قائمة بدائل معرّف (`sign-in-apple|weather-pill|…` و`piece-base|piece-top`): `resourceIdRegex` بالقائمة كلها، لا بديل واحد مختار.
- [x] **narrowed**، `assertNotVisible` لـ `a|b|c` مجزّأً إلى غياب حرفي لكل بديل: `absent` واحد مع `text.regex`.
- [x] **narrowed**، نقرة اختيارية (`tapOn … optional`: Cancel وAllow ومسح): `skipIfAbsent: true`.
- [x] **narrowed**، معرّف مع نمط نص (`id: x, text: .*y.*`) أُسقط نمطه: محدّد واحد فيه `resourceId` و`text.contains` أو `text.regex`.
- [x] **narrowed**، انتظار على نمط نص (`الرياض · [٠-٩]+° .+`): `wait` مع `text.regex`.
- [x] **narrowed**، `occ-.*` و`mood-.*` اختُصرا إلى معرّف واحد: `resourceIdRegex`.
- [x] **narrowed**، معرّف ليس في شجرة Android استُبدل بنصه (`combos-empty`): القيد نفسه للمنصة؛ تحقق من النص الظاهر.
- [x] **narrowed**، فروع `when visible` / `when notVisible` في `runFlow` التي نُقلت على أنها الفرع الذي يسلكه التشغيل: `run_flow` مع `when: {visible: …}` أو `{absent: …}`، فيُختار الفرع وقت التشغيل.
- [x] **narrowed**، `${ITEM_…}` و`${CITY_KEY}` في معرّف (`tile-${ITEM}` و`like-${ITEM}` و`city-${CITY_KEY}`) نُقلت اسماً ظاهراً أو معرّفاً حرفياً: `${name}` يعمل الآن في `resourceId` و`accessibilityId` وتعابير المعرّفات النمطية و`contains` و`regex`.
- [x] **narrowed**، تمريرات لم تكن لازمة وفروع لم تعمل وأجوبة نمطية أسقطت النص: تغطيها `swipe … until` و`run_flow when` و`text.regex`؛ والفرع الذي لا يعمل في بناء معين يُتخطّى ببساطة مع سببه في النتائج.
- [x] **harness**، `clearState` و`stopApp` و`openLink` و`pressKey Home` / `Enter` و`launchApp` مع `clearState` والأذونات و`arguments`: `clear_state` و`terminate` و`open_link` و`press_key` و`launch` مع `clearState` و`permissions` و`arguments`. (`addMedia`: `add_media`.)
- [x] **retry dropped**، `repeat while notVisible` حول نقرات التبويبات والبلاط (والساعة التي «تظهر فوراً»): `repeat` مع `while: {kind: absent, …}`.
- [x] **fixed scroll**، `scrollUntilVisible` نُقل ثلاث سحبات ثابتة أو أربعاً لأن السحبات العادية تجاوزت أو قصّرت: `swipe` مع `until`، يتوقف حين يظهر العنصر أو تنتهي القائمة.
- [x] **dropped**، `takeScreenshot`: لا خطوة؛ لقطات الفشل و`visual_match` و`capture_screenshot` في MCP (انظر الجدول).
- [x] **`${}` في النص والاسم فقط** (سبب تعذّر استخدام معرّف بلاطة): `${}` في المعرّفات والتعابير النمطية، و`--var` في سطر الأوامر.
