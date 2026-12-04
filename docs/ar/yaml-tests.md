---
topic: yaml-tests
title: اختبارات YAML
---

# اختبارات YAML

اختبار فاحِص ملف YAML واحد باسم `*.fahis.yaml` أو `*.fahis.yml`. هو قائمة ثابتة من الخطوات يعيد `fahis run` تشغيلها بحتمية: لا استدعاء لنموذج لغوي، ولا بدائل خفية، ولا استعادة تلقائية للإحداثيات، ولا يُكرَّر أبداً تعديل نتيجته غير مؤكدة. يمكنك كتابة الملف يدوياً، أو ترك وكيل يستكشف عبر [MCP](mcp.md) ثم تصدّره بـ `save_test` أو `fahis save`.

الأوامر الثلاثة:

```sh
fahis validate tests/                      # تحليل وفحص دون لمس أي جهاز
fahis run tests/ --target android-dev      # إعادة تشغيل على جهاز
fahis save SESSION_ID --out tests/login.fahis.yaml
```

يُبحث في المجلد الممرَّر بشكل تكراري عن `*.fahis.yaml` و`*.fahis.yml`.

## مثال كامل

كل كتلة موسومة `yaml fahis` في هذا التوثيق تتحقق منها اختبارات التوثيق بالمحلل نفسه الذي يستخدمه `fahis validate`. يبدأ هذا المثال من تشغيل بارد لتطبيق Flutter التجريبي، ويفتح نموذج الدخول من الصفحة الرئيسية، وتعيد مجموعة الاختبارات الشاملة تشغيله على جهاز.

<!-- fahis:example login -->
```yaml fahis
schemaVersion: 1
name: Arabic login
status: validated
tags: [smoke, arabic]
platforms: [android]

app:
  android: dev.pinsay.fahis.demo

requires: [tree, tap, fill, unicode_input]

variables:
  userName: "مستخدم تجريبي"

secrets:
  password: FAHIS_DEMO_PASSWORD

defaults:
  actionTimeoutMs: 10000
  waitTimeoutMs: 10000
  pollMs: 200
  match: exact

setup:
  reset: none
  launch: true

steps:
  # A cold launch opens Home. The nav and submit buttons reach the UIA2 tree by role and name only
  # (the Flutter Semantics wrapper that carries the identifier is dropped), so they are selected that way.
  - id: open-login
    tap:
      target:
        selector:
          role: button
          name:
            value: "تسجيل الدخول"

  - id: login-visible
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: login-form

  - id: fill-name
    fill:
      target:
        selector:
          accessibilityId: user-name
      text: "${userName}"
      inputMode: auto
      replace: true

  - id: fill-password
    fill:
      target:
        selector:
          accessibilityId: password
      secret: password

  - id: submit
    tap:
      target:
        selector:
          role: button
          name:
            value: "دخول"

  - id: home-ready
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: home-title
      stableForMs: 300

  # Flutter leaves the text of a Semantics label empty: the welcome title is checked by its accessible name.
  - id: verify-welcome
    assert:
      predicate:
        kind: exists
        selector:
          accessibilityId: home-title
          name:
            value: "مرحبًا"
            match: exact

finally:
  - id: stop-app
    terminate:
      appId: "$app"
```


## قواعد الملف

المحلل صارم. يرفض بالرمز `INVALID_INPUT` (رمز الخروج `2`) مع السطر والعمود حيثما أمكن:

- ملفاً يتجاوز 1 MiB، أو ترميزاً غير صالح لـ UTF-8 (يُقبل علامة ترتيب البايت في البداية وتُزال)، أو ملفاً فارغاً، أو أكثر من مستند YAML واحد، أو مستوى أعلى ليس خريطة، أو تداخلاً أعمق من 64، أو أكثر من 2000 خطوة في `steps` و`finally` معاً؛
- المراسي (anchors) والمراجع (aliases) ومفاتيح الدمج (`<<`) والوسوم المخصصة والمفاتيح المكررة والمفاتيح غير النصية البسيطة (ضع القيمة بين علامتي اقتباس مثل `"2025"` أو `"no"` عندما تريد نصاً)؛
- الحقول غير المعروفة في أي مستوى، والأسماء المتشابهة في حالة الأحرف.

## حقول المستوى الأعلى

| الحقل | مطلوب | المعنى |
|---|---|---|
| `schemaVersion` | نعم | يجب أن يكون `1`. |
| `name` | نعم | اسم الاختبار، غير فارغ. |
| `status` | نعم | `draft` (مسودة) أو `validated` (مُتحقَّق منه) (انظر أدناه). |
| `tags` | لا | نصوص فريدة غير فارغة؛ ويختار `fahis run --tag` بها. |
| `platforms` | نعم | قائمة غير فارغة من منصات فريدة: `android` و`android-tv` و`ios` و`tvos` و`tizen` و`webos`. |
| `app` | نعم | معرّف تطبيق واحد بالضبط لكل منصة مُعلنة، ولا غيرها. |
| `requires` | لا | القدرات التي يحتاجها الاختبار: `tree` و`tap` و`long_press` و`fill` و`unicode_input` و`physical_swipe` و`logical_navigation` و`dpad` و`focus` و`screenshot` و`video` و`layout_direction` و`dom` و`app_install` و`app_reset`. يفشل التشغيل قبل أي خطوة إن أبلغ الهدف أن إحداها غير مدعومة. |
| `variables` | لا | اسم إلى قيمة نصية. |
| `secrets` | لا | اسم السر إلى اسم متغير البيئة. |
| `defaults` | لا | `actionTimeoutMs` و`waitTimeoutMs` (كل منهما من 0 إلى 120000، الافتراضي 10000)، و`pollMs` (من 50 إلى 5000، الافتراضي 200)، و`match` (الافتراضي `exact`). |
| `setup` | لا | `reset` (`none` الافتراضي، أو `clear_data`) و`launch` (الافتراضي `true`). |
| `steps` | نعم | قائمة خطوات غير فارغة. |
| `finally` | لا | خطوات التنظيف. |
| `fingerprints` | لا | أدلة يسجلها المصدِّر لكل خطوة؛ ويجب أن تكون المفاتيح معرّفات خطوات. |

تعيد هذه النسخة من فاحِص تشغيل أهداف `android` و`android-tv` فقط؛ أسماء المنصات الأخرى صالحة في الملف لكنها تخص مراحل لاحقة (راجع [مصفوفة الدعم](support-matrix.md)).

## المتغيرات والأسرار

- يُستبدل `${name}` في تمريرة واحدة في نص `fill` وقيم `text` و`name` في المحدّد وسلسلة `expected` في الشرط. لا يُعاد فحص النص المستبدَل أبداً، و`$${` تعطي `${` حرفياً، والاسم غير المعلن أو المشوّه خطأ. تطابق أسماء المتغيرات والأسرار النمط `[A-Za-z_][A-Za-z0-9_]*`؛ والاسم `app` محجوز. ولا يجوز أن تتجاوز القيمة بعد التوسيع 65536 بايتاً.
- يمثّل `$app` معرّف تطبيق المنصة. ولا يصح إلا كامل قيمة `appId` في `launch` و`terminate`.
- السر ليس قيمة في الملف أبداً. أعلن `secrets: { password: FAHIS_DEMO_PASSWORD }` واستخدم `secret: password` في `fill`. يجب أن يكون المتغير مضبوطاً عند تشغيل الاختبار (وإلا تفشل تلك المحاولة قبل أن تبدأ بالرمز `INVALID_INPUT`) ويجب أن يكون اسمه ضمن `allowedSecretEnv` في `fahis.config.json` (وإلا `POLICY_DENIED`). وتُزال قيم الأسرار من سجل التشغيل.

## الخطوات

لكل خطوة `id` (بالنمط `[A-Za-z0-9][A-Za-z0-9_.-]{0,63}`، فريد عبر `steps` و`finally`) ومفتاح إجراء واحد بالضبط. الحقول الاختيارية: `description` و`platforms` (مجموعة جزئية غير فارغة من المنصات المعلنة؛ وغيابها يعني الكل) و`optional`.

| الإجراء | الحقول |
|---|---|
| `tap` | `target` |
| `long_press` | `target` و`durationMs` (من 100 إلى 5000، الافتراضي 600) |
| `fill` | `target`، وواحد بالضبط من `text` أو `secret`، و`replace` (الافتراضي `true`)، و`inputMode` (`auto` الافتراضي، `set_text`، `ime`) |
| `swipe` | `direction` (`left` أو `right` أو `up` أو `down`)، و`target` اختيارياً، و`distance` (من 0.1 إلى 0.9، الافتراضي 0.6)، و`durationMs` (من 50 إلى 5000، الافتراضي 300) |
| `navigate` | `target` و`direction` (`next` أو `back`)، و`forwardSwipe` اختيارياً (`left` أو `right`) |
| `press_dpad` | `key` (`UP` و`DOWN` و`LEFT` و`RIGHT` و`SELECT` و`BACK` و`HOME`)، و`repeat` (من 1 إلى 20، الافتراضي 1) |
| `launch`, `terminate` | `appId` (إحدى قيم `allowedApps`، أو `$app`) |
| `wait` | `predicate` و`timeoutMs` و`pollMs` و`stableForMs` (راجع [الانتظار والتحقق](waits-assertions.md)) |
| `assert` | `predicate` |

الهدف `target` في الملف هو `selector:` فقط (فالمرجع `ref` يخص جلسة واحدة ويُرفض). يحتاج المحدّد إلى واحد على الأقل من `resourceId` أو `accessibilityId` أو `role` أو `text` أو `name`:

```yaml
selector:
  role: button
  text:
    value: "تسجيل الدخول"
    match: ar-search       # exact (الافتراضي) أو nfc أو ar-search أو ar-legacy
  state:
    enabled: true          # checked وenabled وfocused وselected وvisible
  within:
    accessibilityId: login-form
```

قيم `role` الصالحة هي `button` و`input` و`text` و`heading` و`link` و`checkbox` و`radio` و`switch` و`image` و`list` و`list_item` و`scroll_container` و`container`.

تُطبَّق `defaults.match` على كل قيمة `text` و`name` وكل شرط `text` لا يضبط `match`. راجع [ملفات المطابقة العربية](arabic-profiles.md).

### التنظيف (`finally`)

يقبل `finally` الإجراءين `terminate` و`press_dpad` فقط. تُنفَّذ هذه الخطوات بعد كل محاولة مهما حدث، ضمن ميزانية خاصة بها مدتها 15 ثانية، ولا تستبدل فشلاً سابقاً أبداً. وإن فشلت إحداها بينما كانت المحاولة ناجحة تصبح المحاولة `infrastructure_error`.

## المسودة والمُتحقَّق منه

`status: validated` وعد: يجب ألا يجد التحقق الساكن شيئاً وإلا رُفض الملف. القواعد الساكنة:

1. تحتاج كل منصة معلنة إلى تحقق مطلوب واحد على الأقل: خطوة `assert` ليست `optional` وتنطبق على تلك المنصة. ولا يُحتسب الانتظار تحققاً أبداً.
2. `setup.reset: clear_data` غير مدعوم على `ios` أو `tvos`.

`status: draft` يُحلَّل حتى لو وجدت هذه القواعد شيئاً، ليتمكن المصدِّر من تسليمك ملفاً تكمله:

```yaml fahis
schemaVersion: 1
name: Checkout, exported draft
status: draft
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
steps:
  - id: step-001
    tap:
      target:
        selector:
          accessibilityId: add-to-cart
```

`fahis validate` صارم افتراضياً (`--strict=true`): تفشل المسودة برسالة `the test is a draft` ورمز الخروج `2`. ومع `--strict=false` تُذكر المسودة ولا تفشل. ولا يقبل `fahis run` إلا الاختبارات المُتحقَّق منها: تُرفض المسودة أو الملف غير الصالح بالرمز `INVALID_INPUT` (رمز الخروج `2`)، وإن رُفض أي ملف فلا يُنفَّذ شيء.

```sh
fahis validate --strict=false tests/
```

يطبع `fahis validate` الحالة `ok` أو `draft` أو `invalid` لكل ملف مع كل ملاحظة (ويعطي `--json` الكائن `{"files": [...]}` بالحقول `path` و`status` و`valid` و`issues`).

## ما ينتجه التصدير

تحوّل `save_test` و`fahis save` سجل الجلسة إلى YAML. السجل منقَّح: لا يُسجَّل أبداً النص المكتوب في عنصر حساس.

- تُسمّى الخطوات `step-001` و`step-002` وهكذا بحسب ترتيب تنفيذها.
- لا يضيف المصدِّر أي تحقق أبداً. إن لم تتضمن الجلسة تحققاً فالنتيجة مسودة مع التحذير `no assertion step survived; add one before validating`.
- الاستدعاءات التي لم تبدأ، والانتظارات أو التحققات التي فشلت، تُترك مع تحذير. أما التعديل الذي فشل أو كانت نتيجته غير مؤكدة فيبقى ويجعل الملف مسودة.
- الانتظارات المتتالية التي تختلف في مهلتها فقط تُدمج في واحد بأطول مهلة.
- يأخذ الهدف أول محدّد ثابت طابق عنصراً واحداً: `accessibilityId` ثم `resourceId` ثم `role` مع `name` أو `text`. وإذا لم يوجد محدّد فريد يصبح الملف مسودة.
- يصبح `fill` الذي استخدم `secretEnv` مدخلاً في `secret` باسم المتغير بأحرف صغيرة؛ والمتغير خارج `allowedSecretEnv` أو `fill` تعذّر حل سره يجعل الملف مسودة. ويُهرَّب النص الحرفي الذي يحوي `${` إلى `$${`.
- إن كان التصدير سيفشل في التحقق الساكن فإنه يُكتب مسودة مع السبب في التحذيرات.

يجب أن ينتهي ملف الخرج بـ `.fahis.yaml` أو `.fahis.yml` (أو بـ `.fahis.ts` مع `--format typescript`) وأن يكون داخل المشروع. يُكتب كاملاً أو لا يُكتب. ويُرفض الملف الموجود ما لم يُمرَّر `--overwrite`. و`--format typescript` يكتب ملف `.fahis.ts` بدلاً من ذلك ([حزمة TypeScript SDK](typescript.md)). يطبع الأمر المسار والحالة والتحذيرات.

## تشغيل الاختبارات

```sh
fahis run tests/ --target android-dev --retries 1 --report json,junit
```

تُحلَّل كل الملفات وتُفحص قبل لمس أي جهاز. يعمل الاختبار على كل هدف مختار تعلن منصته. بدون `--target` يُستخدم الهدف الوحيد المهيّأ من نوع `android` أو `android-tv`؛ ومع عدة أهداف يلزم `--target` (`INVALID_INPUT`). والاختبار الذي لا يستطيع أي هدف مختار تشغيله فشل (رمز الخروج `3`) وليس تخطياً.

| الخيار | الافتراضي | المعنى |
|---|---|---|
| `--target NAME` | الهدف الوحيد المتوافق | قابل للتكرار. |
| `--timeout DURATION` | `2m` | مهلة محاولة واحدة. |
| `--retries N` | `0` | إعادات بعد محاولة فاشلة، من 0 إلى 5. |
| `--tag TAG` | الكل | قابل للتكرار؛ يعمل الاختبار الذي له أي وسم منها. |
| `--fail-fast` | `false` | لا يُقبل أي اختبار جديد بعد أول اختبار غير ناجح. |
| `--allow-optional` | `false` | تخطّي خطوات `optional` التي قدرتها غير مدعومة. |
| `--report FORMAT` | `json,junit` | `json` أو `junit` أو `html` ([التقارير](reports.md)). |
| `--output DIR` | `.fahis/runs` | تذهب سجلات التشغيل إلى `DIR/<runId>/`. |

الخيار `--headed` يعيد `UNAVAILABLE_FEATURE` (رمز الخروج `3`)؛ وسيصل في مرحلة لاحقة. والخيارات `--workers` و`--record-baselines` و`--healing` و`--report html` موصوفة في [الجدولة والموارد](scheduling.md) و[الخطوط الأساسية البصرية](baselines.md) و[إصلاح المحدّدات](repair.md) و[التقارير](reports.md).

### كيف تُنفَّذ الخطوة

- تراقب خطوة `wait` أو `assert` الشاشة وتقيّم الشرط؛ ولا تغيّر التطبيق أبداً.
- الخطوة المعدِّلة ذات المحدّد تنتظر أولاً حتى يحدّد المحدّد عنصراً واحداً بالضبط حدوده متطابقة في مراقبتين متتاليتين (ضمن `defaults.actionTimeoutMs`)، ثم ترسل الإجراء مرة واحدة بالضبط.
- تُوقف الخطوة الفاشلة المحاولة؛ وتُسجَّل بقية الخطوات `not_run`. ويبقى التنظيف يعمل.
- الخطوة التي لا يدعم الهدف قدرتها تُفشل المحاولة قبل تنفيذ أي خطوة، إلا إن كانت `optional` ومُرِّر `--allow-optional`: عندها تُتخطّى.

### قاعدة النجاح

تنجح المحاولة فقط إذا نجحت كل الخطوات ونُفِّذ تحقق مطلوب واحد على الأقل (خطوة `assert` ليست `optional` وليست في `finally`). الاختبار الذي لم ينفّذ أي تحقق يفشل بالرمز `ASSERTION_FAILED` وخطوة `pass-rule`. الانتظار مزامنة وليس إثباتاً.

### النتائج

| النتيجة | المعنى | رمز الخروج |
|---|---|---|
| `passed` | نجحت المحاولة الأولى. | `0` |
| `flaky` | فشلت محاولة سابقة ونجحت لاحقة. لا تُعرض أبداً كنجاح عادي. | `1` |
| `failed` | فشل الاختبار أو التطبيق: تحقق أو انتهاء مهلة انتظار أو عنصر غير موجود أو محدّد ملتبس أو سياسة أو قدرة غير مدعومة ونحوها. | `1` |
| `infrastructure_error` | فشل الجهاز أو المشغّل أو الجلسة، أو نتيجة تعديل غير معروفة. | `4` |
| `skipped` | لم يُشغَّل، لأن `--fail-fast` أوقف القبول أو أُلغي التشغيل. التخطي ليس تغطية أبداً. | `0` |

الفشل الذي خطؤه مدخل غير صالح أو متطلب مفقود أو رفض أمني يحتفظ برمز خروج فئته (`2` و`3` و`5`). والاختبار الذي نتيجة تعديله `unknown` لا يُعاد أبداً. رمز خروج التشغيل هو التجميع الموصوف في [مرجع سطر الأوامر](cli.md#رموز-الخروج). وإلغاء التشغيل بـ Ctrl+C يعطي `130`.

## التقارير

يكتب `fahis run` دائماً `run.json` وهو سجل التشغيل القانوني، ويضيف `junit.xml` ما لم تمرّر `--report json`. يُنشأ المجلد `DIR/<runId>/` بصلاحية `0700` والملفات بصلاحية `0600`؛ وسجل التشغيل غير قابل للتعديل ولا يُستبدل ملف موجود أبداً. وتُزال قيم الأسرار من كل نص.

يحوي `run.json` الحقول `schemaVersion` و`runId` و`fahisVersion` و`startedAt` و`durationMs` و`exitCode` و`privacy`، وملخصاً `summary` (`total` و`passed` و`failed` و`flaky` و`skipped` و`infrastructureError`)، و`tests` وفي كل منها الهدف والجهاز والتطبيق والنتيجة ورمز الخروج و`requiredAssertionsExecuted` والقدرات والمحاولات مع كل خطوة (`status` و`errorCode` و`outcome` و`check`) والملفات الناتجة.

يحوي `junit.xml` مجموعة `testsuite` واحدة لكل هدف. الاختبار المتقلب `failure` من النوع `FLAKY`، وخطأ البنية التحتية `error`، والاختبار المتخطّى يبقى `skipped`؛ وتحمل كل حالة الخصائص `fahis.result` و`fahis.attempts` و`fahis.requiredAssertionsExecuted`.

لإعادة توليد تقرير من تشغيل منتهٍ:

```sh
fahis report RUN_ID --format junit --out report.xml
```

قيمة `--format` هي `html` (الافتراضية) أو `json` أو `junit`، و`--out` مطلوب ولا يُستبدل. أما `--open` فغير متاح بعد (`UNAVAILABLE_FEATURE`). انظر [التقارير](reports.md).
