---
topic: ecr-replay
title: إعادة تشغيل آثار Explore-Compile-Replay
---

# إعادة تشغيل آثار Explore-Compile-Replay

يسجّل [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) (واختصاره ECR) ما فعله وكيل ذكاء اصطناعي داخل تطبيق في ملف `trace.json`: الخطوات التي نفّذها والفحوص التي أجراها. وآثار [mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers) مثلاً هي آثار ECR. يحوّل فاحِص الأثر إلى اختبار فاحِص بالأمر `fahis ecr compile`، ثم يشغّله `fahis ecr replay` على هدف Android أو iOS دون أي نموذج. تدفع تكلفة الاستكشاف مرة واحدة، وكل إعادة تشغيل بعدها تشغيل اختبار عادي قابل للتكرار.

## التحويل (Compile)

```sh
fahis ecr compile traces/anna-first-item-mobile.trace.json --out tests/ecr
```

يقبل `fahis ecr compile TRACE...` ملف أثر واحداً أو أكثر.

| الخيار | المعنى |
|---|---|
| `--out DIR` | مكان الملفين الناتجين. الافتراضي: مجلد الأثر نفسه. |
| `--platform android,ios` | المنصات المطلوب التحويل لها. الافتراضي: قيمة `persona.context.platform` إذا كانت `android` أو `ios`، وإلا المنصتان معاً. |
| `--app-android ID` | معرّف تطبيق Android. الافتراضي: `appId` في خطوة `launchApp` من الأثر. |
| `--app-ios ID` | معرّف حزمة iOS. الافتراضي: `appId` نفسه. |
| `--match PROFILE` | نمط مطابقة النص: `ar` أو `exact` أو `nfc` أو `ar-search` أو `ar-legacy` ([أنماط المطابقة العربية](arabic-profiles.md)). الافتراضي: `ar` إذا كانت شخصية الأثر عربية، وإلا `exact`. |
| `--locale TAG` | لغة التطبيق (مثل `ar-SA`) التي يضبطها الاختبار قبل تشغيل التطبيق. لا يخمّنها فاحِص أبداً: بلا هذا الخيار لا تُضبط لغة. |

يعطي كل أثر ملفين: `<name>.fahis.yaml` وهو الاختبار، و`<name>.fahis.map.json` وهو خريطة المصدر. و`<name>` هو `id` الأثر. الناتج دالة صرفة للأثر والخيارات: المدخلات نفسها تعطي البايتات نفسها، فيمكنك إيداع الملفين ومقارنتهما في المراجعة. ويسجّل ترويس YAML قيمة `id` الأثر وبصمته SHA-256، وهي البصمة نفسها التي يحسبها ECR. وتربط الخريطة كل خطوة مُحوَّلة بخطوة ECR (والفحص) التي جاءت منها، فيُبلَّغ الفشل بلغة الأثر. وإذا كان الملف يحمل البايتات نفسها فلا يُمسّ. ويطبع فاحِص `compiled <trace id> -> <path> (<n> steps, <m> oracles)` لكل أثر، وسطر `note:` لكل تنبيه.

## إعادة التشغيل (Replay)

```sh
fahis ecr replay traces/anna-first-item-mobile.trace.json --target android-dev --params params.json
```

يحوّل `fahis ecr replay TRACE --target NAME` الأثر إلى `.fahis/ecr` ويشغّله على الهدف مرة واحدة: دون إعادة محاولة ودون إصلاح. ويقبل خيارات التحويل أعلاه (والقيمة الافتراضية لـ `--out` هنا `.fahis/ecr`)، وهذه الخيارات:

| الخيار | المعنى |
|---|---|
| `--target NAME` | الهدف من `fahis.config.json` (مطلوب). |
| `--params FILE` | كائن JSON بقيم المعاملات: الاسم ثم النص. |
| `--output DIR` | مجلد التشغيلات. الافتراضي: `.fahis/runs`. |
| `--timeout DURATION` | مهلة الاختبار. الافتراضي: `2m`. |
| `--report FILE` | يكتب النتيجة أيضاً بصيغة JSON في هذا الملف. |

**المعاملات.** قد يعلن الأثر معاملات، مثل عنوان عنصر أو كلمة مرور. يقرأ فاحِص كل قيمة من متغير البيئة `ECR_PARAM_<NAME>` أولاً، ثم من `--params`. وتتغلب البيئة. المعامل المُعلَن دون قيمة يوقف إعادة التشغيل بالرمز `INVALID_INPUT` (رمز الخروج 2) ويسمّي المعامل. ولا تُطبع القيم أبداً. والمعامل المعلَّم `secret` يصل إلى التطبيق عبر متغير البيئة وحده، فيجب إدراجه في `allowedSecretEnv` ضمن `fahis.config.json`، وإلا رفضه فاحِص بالرمز `POLICY_DENIED`:

```json fahis-config
{"schemaVersion": 1, "allowedApps": ["com.example.tinytodo"], "allowedSecretEnv": ["ECR_PARAM_PASSWORD"]}
```

**النتائج.** يقارن فاحِص ما حدث بما رآه الاستكشاف، ويطبع الأسطر نفسها التي يطبعها `ecr replay`، فتعمل الأدوات التي تقرؤها كما هي.

| السطر | رمز الخروج | المعنى |
|---|---|---|
| `pass  <id> (fahis, <ms> ms)` | 0 | تحققت كل خطوة وكل فحص. |
| `bug   <id> (fahis, <ms> ms)` | 0 | فشل مجدداً فحص مسجَّل على أنه خطأ (`"observed": "failed"`). الخطأ ما زال موجوداً. ولم تُنفَّذ الخطوات التي بعده. |
| `fixed <id> (fahis, <ms> ms)` | 0 | يسجّل الأثر خطأً، ونجح الاختبار الآن. احذف `"observed": "failed"` من الأثر لتبقيه حارساً. |
| `FAIL  <id> (fahis, <ms> ms)` | 1 | أي حالة أخرى: فشل فحص مسجَّل على أنه سليم، أو تعذّر تنفيذ خطوة. |

يذكر سطر بعد النتيجة موضع الاختلاف: `<type>  step <ECR step id>[  oracle <id>]: <error code> (fahis step <compiled id>)`. ولا يطبع نصاً من التطبيق أبداً. والنوع واحد من `oracle_failed` و`target_not_found` و`timeout` و`unexpected_state` و`action_failed`. ويعطي السطر الأخير `run: <path>` مسار `run.json`. والمدخل المرفوض يخرج بالرمز 2، وفشل الجهاز أو البنية التحتية يخرج بالرمز 4 ([مرجع سطر الأوامر](cli.md#رموز-الخروج)).

## كيف يُطابَق الأثر بفاحِص

تصبح كل خطوة ECR خطوة فاحِص واحدة أو أكثر، ثم نقاط تحققها، ثم كل ثابت (invariant)، بهذا الترتيب.

| ECR | فاحِص |
|---|---|
| `launchApp` | `terminate` ثم `launch`. ومع `clearState` يحصل `launch` على `clearState: true`. |
| الهدف `{text: T}` | المحدّد `label: {value: T}`. يطابق `label` نص العنصر أو تسميته في إمكانية الوصول، كما يفعل ECR. |
| الهدف `{id: I}` | Android: `resourceIdRegex` يقبل المعرّف مع بادئة الحزمة أو بدونها. iOS: `accessibilityId`. وعند المنصتين تُكتب الخطوة مرتين، مرة لكل منصة. |
| `tapOn` / `longPressOn` | `tap` / `long_press` |
| `inputText` | `fill` على حقل `tapOn` الذي قبله، مع `replace: false`. والمعامل السري يستخدم `secret:`. |
| `eraseText` | `erase_text`، مع `chars` إذا حدّد الأثر عدداً |
| `pressKey` | `press_key` للمفاتيح Enter وBackspace وHome وBack وTab |
| `swipe` | `swipe` بالاتجاه نفسه. ومع `from` و`to` تُؤخذ المسافة منهما. |
| `scrollUntilVisible` | `swipe` في الاتجاه المعاكس، مع `until` والهدف |
| `hideKeyboard` | `hide_keyboard: {}` |
| الفحص `visible` | `wait` ثم `assert`، كلاهما بـ `kind: exists` و`state: {visible: true}` |
| الفحص `notVisible` | الخطوتان نفسهما مع `kind: absent` |

تحمل كل خطوة مُحوَّلة `description` يسمّي خطوة ECR أو الفحص الذي جاءت منه. وتتبع معرّفات الخطوات ترقيم ECR (`s01` و`s01-c1` و`s01-i1`).

## ما يُرفض ولماذا

يرفض فاحِص أثراً لا يستطيع إعادة تشغيله بأمانة. فلا يكتب شيئاً لذلك الأثر ويخرج بالرمز 2، وتسمّي الرسالة الملف والخطوة. ولا يُسقط خطوة بصمت أبداً.

- **هدف نقطة، أو أي `index`.** لا ينقر فاحِص إحداثيات، ولا يختار العنصر رقم n من عدة تطابقات. امنح العنصر اسماً أو معرّفاً.
- **`tapOn` مع `at`.** لا يستطيع فاحِص النقر على إزاحة داخل عنصر. والاستثناء الوحيد نقرة تأتي مباشرة قبل `eraseText`: ينقر فاحِص العنصر ثم ينتقل `erase_text` بنفسه إلى نهاية الحقل. ويسجّل فاحِص ذلك بالتنبيه `tap_offset_dropped_before_erase`.
- **مفاتيح لا مقابل لها في فاحِص.** `Escape` و`Power` و`Lock` و`Volume Up` و`Volume Down`.
- **`Back` على iOS.** لا يوجد مفتاح رجوع في iOS. حوّل بالخيار `--platform android`.
- **سرّ على الشاشة.** معامل سري في محدّد أو فحص كان سيضع السرّ في الاختبار والتقارير.
- **تطبيق ثانٍ.** يجب أن يسمّي كل `launchApp` التطبيق نفسه الذي سمّته الخطوة الأولى.
- **أثر بلا فحص.** الأثر الذي ليس فيه نقطة تحقق ولا ثابت (مسار خام لوكيل) يُحوَّل إلى `status: draft`، ويرفضه `fahis ecr replay` بالرمز `INVALID_INPUT`. فاحِص لا يعيد تشغيل إلا اختباراً يفحص شيئاً، ولا يخترع فحصاً.

والـ `swipe` الذي فيه `from` و`to` يحتفظ باتجاهه وطوله، لا بنقطة بدايته. ويسجّل فاحِص ذلك بالتنبيه `swipe_start_not_kept`.

## العربية واتجاه RTL

إذا كانت `persona.locale` في الأثر `ar` أو تبدأ بـ `ar-`، صار `--match` افتراضياً `ar`، فتتجاهل الفحوص التشكيل والتطويل وتعدّ الأرقام الهندية والأرقام اللاتينية متساوية. مرّر `--locale ar-SA` إذا أردت أن يبدأ التطبيق بالعربية. ويكتب فاحِص النص العربي عبر لوحة مفاتيحه الخاصة ([إدخال Unicode](unicode-input.md))، ولا يستخدم أبداً `adb shell input text` الذي لا يستطيع كتابة العربية.

## مثال لاختبار مُحوَّل

هذا هو الاختبار الذي يكتبه `fahis ecr compile` للأثر `anna-first-item-mobile` من أمثلة ECR نفسها. وهو ناتج تحويل حقيقي منسوخ دون تغيير. والمتغير `${ITEM_TITLE}` معامل من معاملات الأثر، و`ACCOUNT_PASSWORD` سرّ.

```yaml fahis
# Compiled by Fahis from an Explore-Compile-Replay trace: https://github.com/pierridotite/explore-compile-replay
# Trace: anna-first-item-mobile
# Trace hash: sha256:fba3d6dd9cad86745d143810879e070472f838020ab38c614c25dd0b0891e77c
# Do not edit by hand. Change the trace and compile again.
# Replay: fahis ecr replay <trace file> --target <target>
schemaVersion: 1
name: "anna: Add her first item without help."
status: validated
tags: ["ecr"]
platforms: ["android"]
app:
  android: "com.example.todo"
variables:
  ITEM_TITLE: ""
secrets:
  ACCOUNT_PASSWORD: "ECR_PARAM_ACCOUNT_PASSWORD"
defaults:
  match: "exact"
setup:
  reset: "none"
  launch: false
steps:
  # ECR step s1: She opens the app for the first time.
  - id: "s01-terminate"
    description: "ECR step s1"
    terminate:
      appId: "$app"
  - id: "s01"
    description: "ECR step s1"
    launch:
      appId: "$app"
      clearState: true
  # ECR oracle sign-in-shown
  - id: "s01-c1-wait"
    description: "ECR oracle sign-in-shown"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Sign in"
          state:
            visible: true
  - id: "s01-c1"
    description: "ECR oracle sign-in-shown"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Sign in"
          state:
            visible: true
  # ECR oracle no-crash-dialog
  - id: "s01-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s01-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s2: She taps the password field. It has no label, only an id.
  - id: "s02"
    description: "ECR step s2"
    tap:
      target:
        selector:
          resourceIdRegex: "(?:[A-Za-z0-9._]+:id/)?password_field"
  # ECR oracle no-crash-dialog
  - id: "s02-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s02-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s3
  - id: "s03"
    description: "ECR step s3"
    fill:
      target:
        selector:
          resourceIdRegex: "(?:[A-Za-z0-9._]+:id/)?password_field"
      secret: "ACCOUNT_PASSWORD"
      replace: false
  # ECR oracle no-crash-dialog
  - id: "s03-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s03-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s4
  - id: "s04"
    description: "ECR step s4"
    tap:
      target:
        selector:
          label:
            value: "Sign in"
  # ECR oracle list-empty
  - id: "s04-c1-wait"
    description: "ECR oracle list-empty"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  - id: "s04-c1"
    description: "ECR oracle list-empty"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  # ECR oracle no-crash-dialog
  - id: "s04-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s04-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s5: The list is empty, so she looks for a way to add something.
  - id: "s05"
    description: "ECR step s5"
    tap:
      target:
        selector:
          label:
            value: "Add item"
  # ECR oracle no-crash-dialog
  - id: "s05-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s05-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s6
  - id: "s06"
    description: "ECR step s6"
    fill:
      target:
        selector:
          label:
            value: "Add item"
      text: "${ITEM_TITLE}"
      replace: false
  # ECR oracle no-crash-dialog
  - id: "s06-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s06-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s7: The keyboard hides the Save button, so she closes it.
  - id: "s07"
    description: "ECR step s7"
    hide_keyboard: {}
  # ECR oracle no-crash-dialog
  - id: "s07-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s07-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s8
  - id: "s08"
    description: "ECR step s8"
    tap:
      target:
        selector:
          label:
            value: "Save"
  # ECR oracle item-listed
  - id: "s08-c1-wait"
    description: "ECR oracle item-listed"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "${ITEM_TITLE}"
          state:
            visible: true
  - id: "s08-c1"
    description: "ECR oracle item-listed"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "${ITEM_TITLE}"
          state:
            visible: true
  # ECR oracle empty-message-gone
  - id: "s08-c2-wait"
    description: "ECR oracle empty-message-gone"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  - id: "s08-c2"
    description: "ECR oracle empty-message-gone"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  # ECR oracle no-crash-dialog
  - id: "s08-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s08-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
```

## الحدود

- لا يوجد بعدُ هدف ECR بلغة TypeScript. وأدوات Python التي تقرأ ناتج `ecr replay` تقرأ ناتج `fahis ecr replay` كما هو.
- لا يدّعي فاحِص قانونَي ECR المسمّيين L5 وL6.
- على محاكي iOS يعيد `clear_state` تثبيت التطبيق المثبَّت. وتبقى عناصر سلسلة المفاتيح (keychain) كما تبقى بعد إلغاء تثبيت حقيقي.
