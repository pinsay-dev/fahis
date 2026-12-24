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

يعطي كل أثر ملفين: `<name>.fahis.yaml` وهو الاختبار، و`<name>.fahis.map.json` وهو خريطة المصدر. و`<name>` هو `id` الأثر. الناتج دالة صرفة للأثر والخيارات: المدخلات نفسها تعطي البايتات نفسها، فيمكنك إيداع الملفين ومقارنتهما في المراجعة. ويسجّل ترويس YAML قيمة `id` الأثر وبصمته SHA-256، وهي البصمة نفسها التي يحسبها ECR. وتربط الخريطة كل خطوة مُحوَّلة بخطوة ECR (والفحص) التي جاءت منها، فيُبلَّغ الفشل بلغة الأثر. وإذا كان الملف يحمل البايتات نفسها فلا يُمسّ. ويطبع فاحِص `compiled <trace id> -> <path> (<n> steps, <m> oracles)` لكل أثر، وسطر `note:` لكل تنبيه. ومع `--json` يطبع فاحِص كائن JSON واحداً بدلاً من ذلك: `{"ok", "compiled": [...], "refused": [{"trace", "code", "message"}]}`.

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

**المعاملات.** قد يعلن الأثر معاملات، مثل عنوان عنصر أو كلمة مرور. يقرأ فاحِص كل قيمة من متغير البيئة `ECR_PARAM_<NAME>` أولاً، ثم من `--params`. وتتغلب قيمة البيئة غير الفارغة؛ أما الفارغة فتُعدّ غير مضبوطة، فتُستعمل قيمة `--params`. المعامل المُعلَن دون قيمة يوقف إعادة التشغيل بالرمز `INVALID_INPUT` (رمز الخروج 2) ويسمّي المعامل. ولا تُطبع القيم أبداً. والمعامل العادي الذي تأتي قيمته من `ECR_PARAM_<NAME>` وهذا المتغير مُدرَج في `allowedSecretEnv` يُرفض بالرمز `POLICY_DENIED`، لأن فاحِص يمرّر تلك القيمة بوصفها سرّاً فقط. وعلى Windows يُطابَق الاسم دون اعتبار لحالة الأحرف، كما يقرؤه Windows. ولا تَرفض هذه القاعدة المعاملَ العادي الذي تأتي قيمته من `--params`. والمعامل المعلَّم `secret` يصل إلى التطبيق عبر متغير البيئة وحده، فيجب إدراجه في `allowedSecretEnv` ضمن `fahis.config.json`، وإلا رفضه فاحِص بالرمز `POLICY_DENIED`:

```json fahis-config
{"schemaVersion": 1, "allowedApps": ["com.example.tinytodo"], "allowedSecretEnv": ["ECR_PARAM_PASSWORD"]}
```

**النتائج.** يقارن فاحِص ما حدث بما رآه الاستكشاف، ويطبع الأسطر نفسها التي يطبعها `ecr replay`، فتعمل الأدوات التي تقرؤها كما هي.

| السطر | رمز الخروج | المعنى |
|---|---|---|
| `pass  <id> (fahis, <ms> ms)` | 0 | تحققت كل خطوة وكل فحص. |
| `bug   <id> (fahis, <ms> ms)` | 0 | فشل مجدداً فحص مسجَّل على أنه خطأ (`"observed": "failed"`) (انتهت مهلة انتظاره أو فشل تأكيده) ونجح التنظيف. الخطأ ما زال موجوداً. ولم تُنفَّذ الخطوات التي بعده. أي فشل آخر في تلك الخطوة، أو فشل التنظيف، يعطي `FAIL`. |
| `fixed <id> (fahis, <ms> ms)` | 0 | يسجّل الأثر خطأً، ونجح الاختبار الآن. احذف `"observed": "failed"` من الأثر لتبقيه حارساً. |
| `FAIL  <id> (fahis, <ms> ms)` | 1 (فشل اختبار)، 3 (شرط مسبق مفقود أو قدرة غير مدعومة)، 4 (الجهاز أو البنية التحتية) | أي حالة أخرى: فشل فحص مسجَّل على أنه سليم، أو تعذّر تنفيذ خطوة. انظر [رموز الخروج](cli.md#رموز-الخروج). |

يذكر سطر بعد النتيجة موضع الاختلاف: `<type>  step <ECR step id>[  oracle <id>]: <error code> (fahis step <compiled id>)`. ولا يطبع نصاً من التطبيق أبداً. والنوع واحد من `oracle_failed` و`target_not_found` و`timeout` و`unexpected_state` و`action_failed`. وانهيار التطبيق بعد الخطوة الأخيرة هو `unexpected_state` على آخر خطوة في ECR، ويظهر `(after the last step)` بدل معرّف خطوة Fahis (و`timeout` إذا انتهى وقت الاختبار قبل أن يمكن فحص التطبيق). وإذا تعذّر على فاحِص فحص التطبيق مرة أخيرة بعد آخر خطوة، يظهر سطر `warning:` بعد `pass` أو `fixed`، ويرد التحذير في ناتج JSON ضمن `result.warnings`؛ ولا تتغير النتيجة ولا رمز الخروج. ويعطي السطر الأخير `run: <path>` مسار `run.json`. والمدخل المرفوض يخرج بالرمز 2 ([مرجع سطر الأوامر](cli.md#رموز-الخروج)).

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
- **`tapOn` مع `at`.** لا يستطيع فاحِص النقر على إزاحة داخل عنصر. والاستثناء الوحيد نقرة تأتي مباشرة قبل `eraseText` وقيمة `x` فيها 90% أو أكثر (نهاية الحقل): ينقر فاحِص العنصر ثم يحذف `erase_text` من نهاية الحقل. ويسجّل فاحِص ذلك بالتنبيه `tap_offset_dropped_before_erase`. أما أي إزاحة أخرى قبل `eraseText` فيرفضها، لأن مؤشراً موضوعاً داخل النص لا يمكن إعادة تشغيله.
- **حقل يُعثر عليه بنصه ويُحرَّر مرتين.** إذا جاءت `inputText` أو `eraseText` بعد تحرير سابق للحقل نفسه، وكانت `tapOn` التي اختارت الحقل تجده بـ`text`، يرفض فاحِص ذلك: فالتحرير الأول غيّر النص، وقد لا تجد التسمية الحقل بعده. أعطِ الحقل معرّفاً (resource id أو accessibility id) في الأثر.
- **مفاتيح لا مقابل لها في فاحِص.** `Escape` و`Power` و`Lock` و`Volume Up` و`Volume Down`.
- **`Back` على iOS.** لا يوجد مفتاح رجوع في iOS. حوّل بالخيار `--platform android`.
- **سرّ على الشاشة.** معامل سري في محدّد أو فحص كان سيضع السرّ في الاختبار والتقارير.
- **تطبيق ثانٍ.** يجب أن يسمّي كل `launchApp` التطبيق نفسه الذي سمّته الخطوة الأولى.
- **أثر بلا فحص.** الأثر الذي ليس فيه نقطة تحقق ولا ثابت (مسار خام لوكيل) يُحوَّل إلى `status: draft`، ويرفضه `fahis ecr replay` بالرمز `INVALID_INPUT` ولا يكتب شيئاً. فاحِص لا يعيد تشغيل إلا اختباراً يفحص شيئاً، ولا يخترع فحصاً.

والـ `swipe` الذي فيه `from` و`to` يحتفظ باتجاهه وطوله، لا بنقطة بدايته. ويسجّل فاحِص ذلك بالتنبيه `swipe_start_not_kept`.

## العربية واتجاه RTL

إذا كانت `persona.locale` في الأثر `ar` أو تبدأ بـ `ar-`، صار `--match` افتراضياً `ar`، فتتجاهل الفحوص التشكيل والتطويل وتعدّ الأرقام الهندية والأرقام اللاتينية متساوية. مرّر `--locale ar-SA` إذا أردت أن يبدأ التطبيق بالعربية. ويكتب فاحِص النص العربي عبر لوحة مفاتيحه الخاصة ([إدخال Unicode](unicode-input.md))، ولا يستخدم أبداً `adb shell input text` الذي لا يستطيع كتابة العربية.

## مثال لاختبار مُحوَّل

هذا أثر قصير كُتب لهذه الصفحة: يشغّل التطبيق وينقر حقلاً ويكتب وينقر «Add» ثم يجري فحصين.

```json
{
  "schema": "ecr.trace/0",
  "id": "first-task-short",
  "adapter": {
    "id": "mobile-maestro"
  },
  "persona": {
    "id": "anna",
    "profile": "First-time user of a to-do app.",
    "goal": "Add her first task."
  },
  "steps": [
    {
      "id": "open",
      "action": {
        "kind": "launchApp",
        "appId": "com.example.tinytodo",
        "clearState": true
      },
      "checkpoints": [
        {
          "id": "empty-list",
          "check": {
            "kind": "visible",
            "target": {
              "text": "No tasks yet"
            }
          },
          "observed": "held"
        }
      ]
    },
    {
      "id": "field",
      "action": {
        "kind": "tapOn",
        "target": {
          "text": "New task"
        }
      }
    },
    {
      "id": "type",
      "action": {
        "kind": "inputText",
        "text": "Buy milk"
      }
    },
    {
      "id": "add",
      "action": {
        "kind": "tapOn",
        "target": {
          "text": "Add"
        }
      },
      "checkpoints": [
        {
          "id": "task-listed",
          "check": {
            "kind": "visible",
            "target": {
              "text": "Buy milk"
            }
          },
          "observed": "held"
        }
      ]
    }
  ],
  "provenance": {
    "exploredAt": "2026-12-15T00:00:00.000Z",
    "agent": "written by hand for the docs"
  }
}
```

الأمر `fahis ecr compile first-task-short.trace.json --platform android` يكتب هذا الاختبار، وهو منسوخ هنا دون تغيير:

```yaml fahis
# Compiled by Fahis from an Explore-Compile-Replay trace: https://github.com/pierridotite/explore-compile-replay
# Trace: first-task-short
# Trace hash: sha256:891ad215ee5ad63ab69afff207094c6ed4514c67bff5b1781a43478195865684
# Do not edit by hand. Change the trace and compile again.
# Replay: fahis ecr replay <trace file> --target <target>
schemaVersion: 1
name: "anna: Add her first task."
status: validated
tags: ["ecr"]
platforms: ["android"]
app:
  android: "com.example.tinytodo"
defaults:
  match: "exact"
setup:
  reset: "none"
  launch: false
steps:
  # ECR step open
  - id: "s01-terminate"
    description: "ECR step open"
    terminate:
      appId: "$app"
  - id: "s01"
    description: "ECR step open"
    launch:
      appId: "$app"
      clearState: true
  # ECR oracle empty-list
  - id: "s01-c1-wait"
    description: "ECR oracle empty-list"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "No tasks yet"
          state:
            visible: true
  - id: "s01-c1"
    description: "ECR oracle empty-list"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "No tasks yet"
          state:
            visible: true
  # ECR step field
  - id: "s02"
    description: "ECR step field"
    tap:
      target:
        selector:
          label:
            value: "New task"
  # ECR step type
  - id: "s03"
    description: "ECR step type"
    fill:
      target:
        selector:
          label:
            value: "New task"
      text: "Buy milk"
      replace: false
  # ECR step add
  - id: "s04"
    description: "ECR step add"
    tap:
      target:
        selector:
          label:
            value: "Add"
  # ECR oracle task-listed
  - id: "s04-c1-wait"
    description: "ECR oracle task-listed"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Buy milk"
          state:
            visible: true
  - id: "s04-c1"
    description: "ECR oracle task-listed"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Buy milk"
          state:
            visible: true
```

## الحدود

- لا يوجد بعدُ هدف ECR بلغة TypeScript. وأدوات Python التي تقرأ ناتج `ecr replay` تقرأ ناتج `fahis ecr replay` كما هو.
- لا يدّعي فاحِص قانونَي ECR المسمّيين L5 وL6.
- على محاكي iOS يعيد `clear_state` تثبيت التطبيق المثبَّت. وتبقى عناصر سلسلة المفاتيح (keychain) كما تبقى بعد إلغاء تثبيت حقيقي.
- في iOS تبقى لوحة المفاتيح التي ليس فيها ولا في الشريط الذي فوقها مفتاح Done أو Hide ظاهرة بعد `hideKeyboard`، لأن فاحِص لا يضغط Return أبدًا (قد يرسل نموذجًا). والزر الذي تحت تلك اللوحة لا يظهر في شجرة إمكانية الوصول، فتفشل الخطوة التالية عليه (`tap` أو `long_press` أو `fill` أو `erase_text`) بالخطأ `ELEMENT_NOT_FOUND`، وتقول الرسالة إن اللوحة قد تغطي الهدف. وشاشة التسجيل في تطبيق Tiny Todo من mobile-agent-testers مثال على ذلك (زر `Continue` فيها تحت اللوحة): تُعاد آثارها على Android لا على iOS.
- تجميع أو إعادة تشغيل واحد لكل مجلد `--out` في الوقت نفسه: فالتشغيلان اللذان يتشاركانه قد يستبدل أحدهما الاختبار المجمَّع للآخر.
- على Android تُكتب المعاملة السرية عبر لوحة مفاتيح فاحِص Unicode (فالحقل المحمي لا يُقرأ أبداً)؛ ومن دونها تفشل الخطوة بـ`UNSUPPORTED_CAPABILITY`. الإصدار 0.1.9 وما قبله لا يحتوي على هذه اللوحة ([إدخال Unicode](unicode-input.md)).
