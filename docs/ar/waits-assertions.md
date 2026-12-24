---
topic: waits-assertions
title: الانتظار والتحقق
---

# الانتظار والتحقق

كلاهما يستخدم الشيء نفسه وهو **الشرط (predicate)**: فحص على الشاشة. ويختلفان فيما يحدث حين لا يتحقق.

| | `wait` (انتظار) | `assert` (تحقق) |
|---|---|---|
| الغرض | المزامنة: تابع حين تصبح الشاشة جاهزة. | الإثبات: الشاشة كما هو متوقع. |
| المراقبات | مراقبة جديدة في كل استطلاع حتى انتهاء المهلة. | مراقبة جديدة واحدة. |
| عند عدم التحقق | `WAIT_TIMEOUT` بعد المهلة. | `ASSERTION_FAILED` فوراً. |
| يُحتسب في قاعدة النجاح | لا | نعم، إن كان مطلوباً |
| أداة MCP | `wait_for` | `assert_state` |
| خطوة YAML | `wait` | `assert` |

لا ينجح الاختبار إلا إذا نفّذ تحققاً مطلوباً واحداً على الأقل (راجع [اختبارات YAML](yaml-tests.md#قاعدة-النجاح)). والانتظار لا يُحتسب أبداً مهما كثرت خطواته.

تعمل الشروط دائماً على المراقبة الكاملة، لا على صفحة منها.

## أنواع الشروط

للشرط `kind` و`selector` (المحدّد نفسه المستخدم في [اختبارات YAML](yaml-tests.md#الخطوات)) إضافة إلى الحقول الإضافية لنوعه. وحده `digits` يجوز أن يحذف المحدّد.

| النوع | حقول إضافية | يتحقق عندما |
|---|---|---|
| `exists` | لا شيء | يطابق عنصر واحد على الأقل. |
| `absent` | لا شيء | لا يطابق أي عنصر. |
| `count` | `expected` (عدد صحيح، 0 أو أكثر) | يساوي عدد المطابقات `expected`. |
| `visible` | لا شيء | العنصر المطابق الوحيد ظاهر. |
| `enabled` | لا شيء | العنصر المطابق الوحيد مفعّل. |
| `focused` | لا شيء | العنصر المطابق الوحيد عليه التركيز. وهو يخص العنصر المطابق نفسه: فالعنوان داخل بطاقة مُركَّز عليها ليس مُركَّزاً عليه، ويقول الفشل ذلك. وللتحقق من عنوان داخل العنصر المُركَّز عليه استخدم `within_bounds` مع العنصر المُركَّز عليه في `other` ([إعداد التلفاز](tv-setup.md#التركيز-المعروض-بصنف-css)). وإن لم تبلّغ المنصة عن التركيز له: `UNSUPPORTED_CAPABILITY`. |
| `text` | واحد بالضبط من `expected` أو `contains` أو `regex`؛ و`match`؛ و`negate` | يساوي نص العنصر `expected`، أو يحوي `contains`، أو يطابق `regex` كاملاً، وفق ملف المطابقة (`ar` ما لم يُضبط غيره). ومع `negate: true` يتحقق حين **لا** يطابق النص. انظر [`text`](#text). |
| `layout_direction` | `expected` (`ltr` أو `rtl`) | يساوي اتجاه تخطيط العنصر `expected`. وإن كان مجهولاً: `UNSUPPORTED_CAPABILITY`. |
| `within_bounds` | `other` و`tolerancePx` | تقع حدود العنصر داخل حدود العنصر `other` موسّعة بالتسامح. |
| `relation` | `other` و`relation` و`tolerancePx` و`direction` | انظر أدناه. |
| `digits` | `expected` (`arabic_indic` أو `latin`) و`except` و`selector` اختياري | لا يحوي أي نص أو اسم غير حساس في النطاق رقماً من نظام الأرقام الآخر. انظر [`digits`](#digits). |
| `no_bidi_controls` | لا شيء | لا يحتوي اسم العنصر ولا نصه على محارف تحكم ثنائية الاتجاه في Unicode. غير متاح للعناصر الحساسة. |
| `no_overflow` | `tolerancePx` | لا يتجاوز محتوى العنصر صندوقه. يحتاج إلى مقاييس DOM؛ وعلى Android الأصلي يعيد `UNSUPPORTED_CAPABILITY`. |
| `visual_match` | `baseline` و`maxDiffRatio` | تطابق بكسلات العنصر الخط الأساسي المعتمد ضمن `maxDiffRatio`. يعمل في `fahis run` فقط ([الخطوط الأساسية البصرية](baselines.md)). |

قيم `relation`، على حدود `[left, top, right, bottom]` للعنصر و`other`، مع إضافة التسامح في الاتجاه الذي يخدم الشرط:

- `left_of`: الحافة اليمنى للعنصر عند الحافة اليسرى للآخر أو قبلها.
- `right_of`: الحافة اليسرى للعنصر عند الحافة اليمنى للآخر أو بعدها.
- `above`: الحافة السفلية للعنصر عند الحافة العلوية للآخر أو قبلها.
- `below`: الحافة العلوية للعنصر عند الحافة السفلية للآخر أو بعدها.
- `aligned_start`: تتفق حافتا البداية ضمن التسامح. ويحتاج `direction`: مع `ltr` تُقارَن الحافتان اليسريان، ومع `rtl` الحافتان اليمنيان.

القيم `left_of` و`right_of` و`above` و`below` فيزيائية: لا تعتمد أبداً على اللغة أو اتجاه التخطيط. و`aligned_start` وحدها تعتمد، وأنت من يحدد الاتجاه.

### الحقول المسموحة

مجموعة الحقول مغلقة لكل نوع. الحقل الذي لا ينتمي إلى النوع هو `INVALID_INPUT` (مثل `predicate count: match is not allowed`، أو `negate` على نوع غير `text`)، وكذلك الحقل المطلوب المفقود والأعضاء `null` والأعضاء غير المعروفة.

| الحقل | مسموح لـ | القاعدة |
|---|---|---|
| `expected` | `count` و`text` و`layout_direction` و`digits` | مطلوب لـ `count` و`layout_direction` و`digits`؛ ولـ `text` يلزم واحد بالضبط من `expected` أو `contains` أو `regex`. |
| `contains`, `regex` | `text` | `contains` نص غير فارغ؛ و`regex` من 1 إلى 1024 بايتاً من RE2 ومثبَّت كمطابقة كاملة. |
| `negate` | `text` | القيمة `true` تجعل الفحص ينجح حين لا يطابق النص. |
| `except` | `digits` | حتى 20 مطابقة نصية (`value` أو `contains` أو `regex` مع `match`)؛ يُتخطّى العنصر الذي يطابق نصه أو اسمه إحداها. |
| `match` | `text` | `ar` (الافتراضي) أو `exact` أو `nfc` أو `ar-search` أو `ar-legacy`. |
| `other` | `within_bounds` و`relation` | مطلوب؛ وهو محدّد. |
| `relation` | `relation` | مطلوب. |
| `direction` | `relation` مع `aligned_start` فقط | مطلوب هناك، وبالقيمة `ltr` أو `rtl`. |
| `tolerancePx` | `within_bounds` و`relation` و`no_overflow` | من 0 إلى 100، الافتراضي 0. |
| `baseline`, `maxDiffRatio` | `visual_match` | `baseline` من 1 إلى 256 حرفاً؛ و`maxDiffRatio` من 0 إلى 1. |

### أي عنصر يُفحص

تنظر `exists` و`absent` و`count` إلى عدد المطابقات. وكل نوع آخر يحتاج عنصراً مطابقاً واحداً بالضبط. إن لم يجد أي عنصر أو وجد عدة عناصر فالفحص غير متحقق مع `reason`، وليس خطأً:

| `reason` | المعنى |
|---|---|
| `not_found` | لم يطابق المحدّد شيئاً. |
| `ambiguous` | طابق المحدّد أكثر من عنصر؛ اجعله فريداً. |
| `other_not_found`, `other_ambiguous` | الأمر نفسه للمحدّد `other`. |
| `mismatch` | وُجد عنصر واحد والشرط لا يتحقق. |

#### عنصران عليهما التركيز

إذا فُتح مربع حوار فوق بطاقة مضيئة وبقي صنف التركيز على البطاقة ([إعداد التلفاز](tv-setup.md#التركيز-المعروض-بصنف-css)) صار التركيز على عنصرين. فينتهي الفحص الذي يحتاج العنصر الوحيد المُركَّز عليه بالقيمة `ambiguous` أو `other_ambiguous`، وتفشل `get_focused_element` بالرسالة `multiple focused elements`. ولا يختار فاحِص العنصر الأعلى، لأن التخمين الخطأ ينجّح الفحص على العنصر الخطأ. حدّد الحاوية بالحقل `within` في المحدّدين معاً:

```yaml
- id: yes-is-lit
  assert:
    predicate:
      kind: within_bounds
      selector: {text: {value: "نعم"}, within: {resourceId: exit-dialog}}
      other: {resourceIdRegex: ".*", state: {focused: true}, within: {resourceId: exit-dialog}}
```

يطابق `within` أي عنصر يحيط بالعنصر المضيء: بالحقل `resourceId` أو `accessibilityId` أو `role` أو بنص. ويقارن `within_bounds` المواضع فقط، فبدون `within` على العنوان أيضاً قد ينجح الفحص بعنوان على البطاقة التي خلف مربع الحوار إذا وقع في المكان نفسه.

**فحص الغياب ينجح على شاشة فارغة أو قيد التحميل.** معنى `absent` (و`count` مع `expected: 0`) أن لا عنصر يطابق في هذه اللحظة فقط. فعلى شاشة للتطبيق لم ترسم شيئاً بعد، أو ما زالت تعرض مؤشر تحميل، لا يطابق شيء، فينجح الفحص. ولا يستطيع فاحِص أن يعرف متى انتهى التطبيق من التحميل. انتظر أولاً بـ`wait` شيئاً تعرضه الشاشة المحمّلة دائماً، ثم افحص الغياب:

```yaml
- id: loaded
  wait: {predicate: {kind: visible, selector: {text: {value: "Checkout"}}}}
- id: no-error
  assert: {predicate: {kind: absent, selector: {text: {value: "Payment failed"}}}}
```

ولا تحقق شاشة تطبيق آخر (كالشاشة الرئيسية بعد انهيار) فحص الغياب أبداً ما دام [حارس الواجهة الأمامية](negative-tests.md#حارس-الواجهة-الأمامية) يعمل. ولذلك استثناءان: تطبيق مدرج في `allowedApps` (جزء من المسار، فيُحكم عليه كالتطبيق)، وشاشة لا يستطيع فاحِص قراءة تطبيقها (التطبيق في الواجهة مجهول، فيُحكم على الفحص كما كان).

يستمر الانتظار في الاستطلاع عبر هذه الأسباب حتى انتهاء المهلة. ويستمر كذلك عبر الملاحظة الفاشلة (`DRIVER_ERROR`، مثلاً حين تكون واجهة التطبيق مشغولة فلا تُرجع شاشتها)؛ وإن بقي آخر استطلاع فاشلاً عند انتهاء المهلة انتهى الانتظار بذلك الخطأ. أما التحقق فيفشل فوراً.

يبلّغ الفحص عن `kind` و`satisfied` و`snapshotId` و`count` و`otherCount` و`subject` و`other` (مراجع العناصر) و`reason` و`observed` و`match` (ملف المطابقة المستخدم) و`detail` (شرح فشل فحص النص أو `digits`، أو أقرب المرشحين لعنصر مفقود). وفي MCP تحمل النتيجة الناجحة `check` فيه `passed` و`kind` و`message` و`match` و`detail` عند وجودهما، وكذلك `observed`؛ أما الفشل في MCP فيحمل رمز الخطأ ورسالة بلا نص من التطبيق ولا يحمل `check`. والقيمة `observed` هي النص أو الاتجاه الذي رُصد؛ وللعنصر الحساس تكون دائماً `[REDACTED]`، ويقارن فحص `text` على عنصر حساس النص المنقّح.

### `text`

يقارن `text` نص عنصر واحد. بنمط واحد بالضبط من ثلاثة:

| الحقل | يتحقق عندما |
|---|---|
| `expected` | يساوي النص كله القيمة وفق الملف. |
| `contains` | يحوي النص القيمة وفق الملف. |
| `regex` | يطابق النص كله نمط RE2 (مثبَّت؛ ولا تُوحَّد الأرقام، انظر [ملفات المطابقة العربية](arabic-profiles.md#أنماط-المطابقة)). |

`negate: true` يعكس النتيجة: ينجح الفحص حين **لا** يطابق النص. ولا يزال يحتاج عنصراً واحداً بالضبط: العنصر المفقود أو الملتبس هو `not_found` أو `ambiguous`، وليس نجاحاً أبداً. وللتحقق من أنه لا يعرض أي عنصر نصاً ما (مثل `assertNotVisible` في Maestro) استخدم `absent` مع محدّد `text`:

```yaml
predicate:
  kind: absent
  selector:
    text:
      regex: ".*(guest|skip).*"
```

يحمل فحص `text` الفاشل `detail` يعرض النصين بعد التطبيع وأول اختلاف؛ ومع `negate` يذكر النمط الذي طابق.

### `digits`

يتحقق `digits` من أن الشاشة لا تعرض رقماً من نظام الأرقام الآخر:

| `expected` | الممنوع في أي نص أو اسم مفحوص |
|---|---|
| `arabic_indic` | `U+0030`–`U+0039` (اللاتينية `0-9`) و`U+06F0`–`U+06F9` |
| `latin` | `U+0660`–`U+0669` (العربية الهندية) و`U+06F0`–`U+06F9` |

النطاق:

- بدون `selector` تكون المراقبة كلها. ومع `selector` (يجب أن يطابق عنصراً واحداً بالضبط) يكون ذلك العنصر وكل ما بداخله.
- لا تُحتسب إلا عناصر التطبيقات المسموح بها (`allowedApps`). على Android تتبع شريط الحالة والساعة والبطارية وغيرها من واجهة النظام حزماً أخرى ولا تُفحص أبداً، فلا يمكن للساعة `1:23` أن تُفشل الفحص. وحيث لا تبلّغ المنصة عن حزمة (محاكيات iOS) يُحتسب كل عنصر: اسرد نصوص النظام في `except`، أو حصر الفحص بـ `selector`.
- تُتخطّى العناصر الحساسة.
- يسرد `except` مطابقات نصية لاستثناءات مسموحة، كسطر الترخيص: يُتخطّى العنصر الذي يطابق نصه أو اسمه إحداها.

عند الفشل يسرد `detail` حتى خمسة عناصر مخالفة (معرّف المورد أو الدور، والنص، والرقم بالشكل `U+0031 DIGIT ONE` مع موضعه) وعدد الباقي. تُفحص الأرقام في النص الكامل للعنصر واسمه كما كُتبا: لا ينطبق هنا توحيد `ar`.

## تطبيقات Flutter

تظهر تسميات `Semantics` في Flutter في اللقطة باسم `name` وليس `text`. استخدم محددات `name` مع `exists` أو `visible`، ولا تستخدم مسندات `text` إلا على عناصر تُظهر لقطتها `text`. ويذكر فشل فحص `text` على عنصر له اسم بلا نص ذلك في رسالته.

## توقيت الانتظار

| الحقل | الافتراضي | المدى | المعنى |
|---|---|---|---|
| `timeoutMs` | `10000` | من 0 إلى 120000 | الزمن الكلي. القيمة `0` تعني تقييماً واحداً بالضبط. |
| `pollMs` | `200` | من 50 إلى 5000 | الزمن بين المراقبات. |
| `stableForMs` | `0` | من 0 إلى 30000، وبحد أقصى `timeoutMs` | المدة التي يجب أن يصمد فيها الشرط دون انقطاع. |

مع `stableForMs: 0` تنهي أول مراقبة متحققة الانتظار. ومع قيمة أخرى يجب أن يبقى الشرط متحققاً طوال تلك المدة؛ وإذا كانت مراقبة غير متحققة تبدأ النافذة من جديد. استخدمها للشاشات التي تستقر بعد انتقال. وإذا انتهى الوقت فالخطأ `WAIT_TIMEOUT` مع آخر حالة (`satisfied-but-not-stable` إن تحقق الشرط ولم يدم كفاية). القيم خارج المدى `INVALID_INPUT`.

في ملف YAML تأخذ خطوة `wait` التي تحذف `timeoutMs` أو `pollMs` القيمتين `defaults.waitTimeoutMs` و`defaults.pollMs`. ولكل محاولة أيضاً المهلة الكلية `--timeout` في `fahis run`.

### بعد زر يمرر الشاشة

لا تنتظر ضغطة الزر حتى تتوقف الشاشة عن الحركة. و`assert` ينظر مرة واحدة، فبعد زر يمرر الشاشة أو يحركها مباشرةً قد يرى العنصر في طريقه فيفشل. استخدم هنا `wait`، ومعه `stableForMs` إن كنت تفحص موضعاً، ثم تحقق بـ`assert` مما يجب أن يثبته الاختبار (الانتظار لا يُحتسب في قاعدة النجاح):

```yaml
- id: down
  press_dpad: {key: DOWN}
- id: news-in-view
  wait: {predicate: {kind: within_bounds, selector: {resourceId: news-card}, other: {resourceId: list}}, stableForMs: 300}
- id: news-is-lit
  assert: {predicate: {kind: focused, selector: {resourceId: news-card}}}
```

### تخطّي انتظار لا يجد شيئاً

تنتهي خطوة `wait` التي فيها `skipIfAbsent: true` بالحالة `skipped` (السبب `absent`) عندما تمرّ المهلة ولم يطابق محدّدها أي عنصر قط. وتبقى تفشل إن طابق المحدّد لكن الشرط لم يتحقق (`mismatch`)، أو طابق عدة عناصر (`ambiguous`). استخدمها لشاشة تظهر أحياناً فقط، كنافذة إذن أو ورقة ترويج. والحقل `absentTimeoutMs` غير مسموح في `wait`: مهلتها `timeoutMs` هي مدة انتظارها. انظر [اختبارات YAML](yaml-tests.md#skipifabsent-تحمل-عنصر-غائب).

## السحب حتى الظهور

لعبارة «الإجراءات تُرسل مرة واحدة» استثناء صريح واحد: `swipe` مع `until`. هو تكرار محدود كل سحبة فيه إجراء مُرسل مستقل، ويتوقف من تلقاء نفسه:

```yaml
swipe:
  direction: up
  distance: 0.4
  target:
    selector:
      resourceId: closet-grid
  until:
    selector:
      text:
        value: "قميصي الأزرق"
    fully: true
  maxSwipes: 8
```

- قبل أول سحبة وبعد كل سحبة يراقب فاحِص الشاشة ويفحص محدّد `until`: يجب أن يطابق عنصراً واحداً بالضبط ظاهراً، ومع `fully` (الافتراضي) حدوده داخل نافذة العرض. عندها تنجح الخطوة، وتذكر نتيجتها عدد السحبات.
- السطح الذي يُسحب هو أقرب سلف للهدف `target` دوره `scroll_container`، أو `target` نفسه إن لم يوجد؛ وبدون `target` تكون نافذة العرض. يُحدَّد مرة واحدة ويُعثر عليه ثانية بمفتاحه قبل كل سحبة؛ وإن غادر الشاشة تفشل الخطوة بـ `ELEMENT_NOT_FOUND` (`swipe surface left the screen`).
- بعد السحبة، إن كانت المراقبة كلها (مفتاح كل عنصر وحدوده) مطابقة تماماً لما قبلها فالقائمة انتهت: تفشل الخطوة بـ `ELEMENT_NOT_FOUND` (`reached the end after N swipes`) مع أقرب العناصر إلى محدّد `until`. ولا تستمر في السحب.
- بعد `maxSwipes` (الافتراضي 10، من 1 إلى 50) تفشل بـ `ELEMENT_NOT_FOUND` (`not visible after N swipes`).
- لا يُسمح بـ `maxSwipes` إلا مع `until`. و`until` يعمل في اختبارات YAML فقط، والسحب بدونه يُرسل مرة واحدة كما كان. وتبقى `direction` و`distance` و`durationMs` الخاصة بالسحب سارية في كل تمريرة.

لا شيء هنا يعتمد على ارتفاع شريط الحالة ولا على نسب الشاشة: الفحص على العنصر لا على إحداثية.

## مثال YAML

يفحص هذا المثال شاشة عربية: النص وفق ملف `ar-search`، والاتجاه من اليمين إلى اليسار، ومحاذاة بداية التسمية وحقلها، وأن لا شيء يتجاوز بطاقته.

```yaml fahis
schemaVersion: 1
name: Profile screen layout
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
defaults:
  match: ar-search
steps:
  - id: open-profile
    tap:
      target:
        selector:
          accessibilityId: profile-tab

  - id: profile-ready
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: profile-title
      timeoutMs: 15000
      stableForMs: 300

  - id: title-text
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: profile-title
        expected: "الملف الشخصي"

  - id: screen-is-rtl
    assert:
      predicate:
        kind: layout_direction
        selector:
          accessibilityId: profile-root
        expected: rtl

  - id: label-aligned
    assert:
      predicate:
        kind: relation
        selector:
          accessibilityId: name-label
        other:
          accessibilityId: name-field
        relation: aligned_start
        direction: rtl
        tolerancePx: 2

  - id: field-above-button
    assert:
      predicate:
        kind: relation
        selector:
          accessibilityId: name-field
        other:
          accessibilityId: save-button
        relation: above

  - id: field-inside-card
    assert:
      predicate:
        kind: within_bounds
        selector:
          accessibilityId: name-field
        other:
          accessibilityId: profile-card

  - id: no-hidden-bidi
    assert:
      predicate:
        kind: no_bidi_controls
        selector:
          accessibilityId: profile-title

  - id: three-items
    assert:
      predicate:
        kind: count
        selector:
          role: list_item
        expected: 3
```

## مثال YAML: contains والأرقام والسحب حتى الظهور

يسحب هذا الاختبار شبكة الدولاب حتى تظهر قطعة، ويتحقق من أن الشاشة تعرض أرقاماً عربية هندية فقط (عدا سطر ترخيص)، ويتحقق من رسالة خطأ بمقطع منها، ويتحقق من أن تلميحاً لا يذكر guest أو skip.

```yaml fahis
schemaVersion: 1
name: Arabic app checks
status: validated
platforms: [android]
app:
  android: com.example.closet
steps:
  - id: scroll-to-blue-shirt
    swipe:
      direction: up
      distance: 0.4
      target:
        selector:
          resourceId: closet-grid
      until:
        selector:
          text:
            value: "قميصي الأزرق"
        fully: true
      maxSwipes: 8

  - id: no-latin-digits
    assert:
      predicate:
        kind: digits
        expected: arabic_indic
        except:
          - value: "CC BY 4.0"
            match: exact

  - id: error-is-shown
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-error
        contains: "غير صحيحة"

  - id: no-guest-button
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-hint
        regex: ".*(guest|skip).*"
        negate: true
```

## مثال MCP

`wait_for` بحقول التوقيت نفسها:

```json
{
  "sessionId": "sess_0123456789abcdef",
  "predicate": {
    "kind": "visible",
    "selector": { "accessibilityId": "profile-title" }
  },
  "timeoutMs": 15000,
  "pollMs": 200,
  "stableForMs": 300
}
```

تعمل أنماط `text` (`contains` و`regex` و`negate`) وكذلك `digits` في MCP أيضاً؛ أما `swipe` مع `until` فلا ([خادم MCP](mcp.md#الإجراءات-الجديدة)). في `execute_batch` يأخذ إجراء `wait` أو `assert` الجسم نفسه (`predicate`، وحقول التوقيت للانتظار) بجانب `"op"`. والتحقق غير المتحقق يوقف الدفعة بالرمز `ASSERTION_FAILED` مع `failedIndex`.

لاختيار ملف المطابقة راجع [ملفات المطابقة العربية](arabic-profiles.md).
