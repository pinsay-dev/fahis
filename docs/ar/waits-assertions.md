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

للشرط `kind` و`selector` (المحدّد نفسه المستخدم في [اختبارات YAML](yaml-tests.md#الخطوات)) إضافة إلى الحقول الإضافية لنوعه.

| النوع | حقول إضافية | يتحقق عندما |
|---|---|---|
| `exists` | لا شيء | يطابق عنصر واحد على الأقل. |
| `absent` | لا شيء | لا يطابق أي عنصر. |
| `count` | `expected` (عدد صحيح، 0 أو أكثر) | يساوي عدد المطابقات `expected`. |
| `visible` | لا شيء | العنصر المطابق الوحيد ظاهر. |
| `enabled` | لا شيء | العنصر المطابق الوحيد مفعّل. |
| `focused` | لا شيء | العنصر المطابق الوحيد عليه التركيز. وإن لم تبلّغ المنصة عن التركيز له: `UNSUPPORTED_CAPABILITY`. |
| `text` | `expected` (نص)، `match` | يساوي نص العنصر `expected` وفق ملف المطابقة (`exact` ما لم يُضبط غيره). |
| `layout_direction` | `expected` (`ltr` أو `rtl`) | يساوي اتجاه تخطيط العنصر `expected`. وإن كان مجهولاً: `UNSUPPORTED_CAPABILITY`. |
| `within_bounds` | `other` و`tolerancePx` | تقع حدود العنصر داخل حدود العنصر `other` موسّعة بالتسامح. |
| `relation` | `other` و`relation` و`tolerancePx` و`direction` | انظر أدناه. |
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

مجموعة الحقول مغلقة لكل نوع. الحقل الذي لا ينتمي إلى النوع هو `INVALID_INPUT` (مثل `predicate count: match is not allowed`)، وكذلك الحقل المطلوب المفقود والأعضاء `null` والأعضاء غير المعروفة.

| الحقل | مسموح لـ | القاعدة |
|---|---|---|
| `expected` | `count` و`text` و`layout_direction` | مطلوب لهذه الأنواع. |
| `match` | `text` | `exact` (الافتراضي) أو `nfc` أو `ar-search` أو `ar-legacy`. |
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

يستمر الانتظار في الاستطلاع عبر هذه الأسباب حتى انتهاء المهلة. ويستمر كذلك عبر الملاحظة الفاشلة (`DRIVER_ERROR`، مثلاً حين تكون واجهة التطبيق مشغولة فلا تُرجع شاشتها)؛ وإن بقي آخر استطلاع فاشلاً عند انتهاء المهلة انتهى الانتظار بذلك الخطأ. أما التحقق فيفشل فوراً.

يبلّغ الفحص عن `kind` و`satisfied` و`snapshotId` و`count` و`otherCount` و`subject` و`other` (مراجع العناصر) و`reason` و`observed`. وفي MCP تحمل النتيجة الناجحة `check` فيه `passed` و`kind` و`message` وكذلك `observed` عند وجوده؛ أما الفشل فيحمل رمز الخطأ ورسالة بلا نص من التطبيق ولا يحمل `check`. والقيمة `observed` هي النص أو الاتجاه الذي رُصد؛ وللعنصر الحساس تكون دائماً `[REDACTED]`، ويقارن فحص `text` على عنصر حساس النص المنقّح.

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

في `execute_batch` يأخذ إجراء `wait` أو `assert` الجسم نفسه (`predicate`، وحقول التوقيت للانتظار) بجانب `"op"`. والتحقق غير المتحقق يوقف الدفعة بالرمز `ASSERTION_FAILED` مع `failedIndex`.

لاختيار ملف المطابقة راجع [ملفات المطابقة العربية](arabic-profiles.md).
