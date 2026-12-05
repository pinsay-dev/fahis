---
topic: negative-tests
title: الاختبارات السلبية وأدلة الفشل
---

# الاختبارات السلبية وأدلة الفشل

المجموعة الجيدة من الاختبارات تثبت أمرين: أن التطبيق يفعل الصواب، وأن الاختبارات تلاحظ حين لا يفعل. تغطي هذه الصفحة النصف الثاني: فحص مسار الخطأ، وإعلان اختبار يجب أن يفشل، وما يحويه تقرير الفشل، وما يحدث عند انهيار التطبيق، وكيف يواصل `fahis run` الواحد بعد اختبار فاشل.

## طريقتان لاختبار الفشل

| ما تريد إثباته | اكتب | معنى نجاح الاختبار |
|---|---|---|
| أن التطبيق يعرض الخطأ الصحيح (كلمة مرور خاطئة، حقل فارغ، شريط انقطاع الاتصال) | اختباراً عادياً بخطوات `assert` إيجابية على نص الخطأ | كان الخطأ على الشاشة |
| أن المجموعة تلتقط العلة (عطل مزروع، بناء سيئ معروف، حارس انحدار) | اختباراً فيه كتلة [`expect`](#الكتلة-expect) | فشل الاختبار تماماً في الموضع وللسبب اللذين أعلنهما |

**فحص مسار الخطأ الإيجابي** لا يحتاج صياغة جديدة. رسالة الخطأ عنصر كأي عنصر: تحقق من نصها. مع الملف الافتراضي `ar` تتجاهل المقارنة صور الكتابة العربية ونظام الأرقام؛ استخدم `match: exact` حين تهم المحارف بدقة؛ واستخدم `contains` لمقطع منها؛ واستخدم `digits` للتحقق من نظام الأرقام. وينجح الاختبار حين يظهر الخطأ.

```yaml fahis
schemaVersion: 1
name: Wrong password shows an error
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
steps:
  - id: fill-password
    fill:
      target:
        selector:
          accessibilityId: password
      text: "not-the-password"

  - id: submit
    tap:
      target:
        selector:
          role: button
          name:
            value: "دخول"

  - id: error-exact
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-error
        expected: "كلمة المرور غير صحيحة"
        match: exact

  - id: error-fragment
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-error
        contains: "غير صحيحة"

  - id: error-has-arabic-digits
    assert:
      predicate:
        kind: digits
        expected: arabic_indic
```

**اختبار `expect`** يعكس الحكم: يُكتب الجسم كأنه يجب أن ينجح، وينجح الاختبار فقط حين يفشل بالطريقة المعلنة. استخدمه لبناء كسرته عمداً، لإثبات أن المجموعة ترى الكسر. وهو الجواب عن «الاختبار الذي ينجح ليس إثباتاً إن كان لا يستطيع أن يفشل».

## الكتلة `expect`

`expect` حقل في المستوى الأعلى من ملف الاختبار (YAML فقط):

```yaml fahis
schemaVersion: 1
name: Seeded break, the total must be caught
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
expect:
  result: failed
  step: total-is-ten
  errorCode: ASSERTION_FAILED
  messageContains: "mismatch"
steps:
  - id: open-cart
    tap:
      target:
        selector:
          accessibilityId: cart-tab

  - id: total-is-ten
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: cart-total
        expected: "10"
```

| الحقل | مطلوب | المعنى |
|---|---|---|
| `result` | نعم | دائماً `failed`. |
| `step` | لا | معرّف الخطوة التي يجب أن تفشل. داخل كتلة يكون المعرّف الكامل (`parent/child` أو `loop[2]/child`)؛ ومعرّف الكتلة نفسها يطابق حين يفشل ابنها. عند الحذف: أي خطوة. |
| `errorCode` | لا | `ELEMENT_NOT_FOUND` أو `AMBIGUOUS_SELECTOR` أو `ASSERTION_FAILED` أو `WAIT_TIMEOUT` أو `PRECONDITION_FAILED` أو `ACTION_TIMEOUT` أو `STALE_REFERENCE`. عند الحذف: أي منها. |
| `messageContains` | لا | مقطع من رسالة الخطوة الفاشلة الخام (1024 بايتاً كحد أقصى)، يُقارَن وفق الملف `ar`. |

كيف يصدر الحكم بعد المحاولة:

- تُجرَّب المحاولة **مرة واحدة**، مهما قال `--retries`: الفشل المتوقع لا يُعاد أبداً.
- فشلت المحاولة عند خطوة تطابق `step` و`errorCode` و`messageContains` ← الاختبار `passed`، ويحتفظ سجله بـ `expectation` فيه ما أُعلن وما حدث فعلاً (`actualStep` و`actualCode` و`actualMessage`). وتطبع الطرفية `passed (expected failure at STEP: CODE)`، ويضيف JUnit الخصائص `fahis.expected.*` و`fahis.actual.*`، ويعرض تقرير HTML شارة «فشل متوقع».
- نجحت المحاولة ← الاختبار `failed` بالرمز `ASSERTION_FAILED` وخطوة إضافية `expect`: `expected the test to fail at step total-is-ten with ASSERTION_FAILED, but every step passed (false-pass guard)`.
- فشلت المحاولة في موضع آخر، أو برمز أو رسالة أخرى ← الاختبار `failed`، وتقول الخطوة الإضافية `expect`: `expected failure at step total-is-ten (ASSERTION_FAILED); it failed at step open-cart (ELEMENT_NOT_FOUND): …`.

**ما لا يُعدّ فشلاً متوقعاً أبداً**، كي لا تمرّ بيئة معطوبة على أنها علة التُقطت:

- فشل في `preflight` أو `requires` أو `setup` أو `pass-rule`، أو في فحص `expect` نفسه.
- الرموز `INVALID_INPUT` و`POLICY_DENIED` و`UNSUPPORTED_CAPABILITY`، وكل رموز البنية التحتية (الجهاز والمشغّل والنقل). تحتفظ هذه بنتيجتها ورمز خروجها.
- `infrastructure_error` والتشغيل الملغى يبقيان كما هما؛ ولا يتحولان إلى نجاح أبداً.

يعمل التنظيف (`finally`) كالمعتاد. و`expect` غير متاح عبر MCP: فهو يصف ملفاً كاملاً يشغّله `fahis run`. ويسري التحقق الساكن كالمعتاد: الاختبار `validated` الذي فيه `expect` ما زال يحتاج تحققاً مطلوباً.

## أدلة الفشل

كل خطوة فاشلة (ليست خطوة تنظيف ولا ملغاة) تحمل ثلاثة أشياء، في الطرفية وسجل JSON وتقرير HTML وJUnit:

| السطر | المعنى |
|---|---|
| `expected:` | ما احتاجته الخطوة: نوع الشرط، والمحدّد بصيغة مقروءة ثابتة، والقيمة المتوقعة وملف مطابقتها، أو `one actionable element …` لهدف إجراء. |
| `actual:` | ما رُصد: النص الذي وُجد، أو `no element matches`، أو `N elements match`، أو الخطأ. |
| أسطر التفاصيل | لعدم تطابق نص: المقارنة المُطبَّعة وأول محرف مختلف؛ ولعنصر مفقود: حتى ثلاثة مرشحين `nearest`؛ ولـ `digits`: العناصر المخالفة. انظر [رسائل الفشل](arabic-profiles.md#رسائل-الفشل). |

في `run.json` هي الحقول `expected` و`actual` و`detail` للخطوة. ولا تُقتبس العناصر الحساسة أبداً: نصها الملاحَظ `[REDACTED]` ولا تُسرد مرشحة أبداً.

فشل كما يطبعه `fahis run`:

```
failed               tests/closet.fahis.yaml [android-dev]
  step add-button: ELEMENT_NOT_FOUND selector matched 0 elements
    expected: one actionable element text~"إضافة قطعة"(ar)
    actual: selector matched 0 elements
    nearest: match ar: expected "إضافة قطعة" → "اضافه قطعه"
    match ar: observed "اضافة قطع" → "اضافه قطع"
    first difference at character 10: expected U+0647 ARABIC LETTER HEH, observed end of text
    screenshot: .fahis/runs/RUN_ID/failures/ARTIFACT_ID.png
```

### لقطة الفشل

عند فشل خطوة يلتقط `fahis run` لقطة واحدة للشاشة الفاشلة، مهما قال `privacy.screenshots` (فذلك الإعداد يحكم اللقطات التي يطلبها اختبار أو وكيل). الإعداد `privacy.failureScreenshots` في `fahis.config.json` ([التكوين](configuration.md)):

| القيمة | السلوك |
|---|---|
| `masked` (الافتراضي) | تُطلى العناصر الحساسة بالأسود. وإن تعذّر تحديد المناطق الحساسة فلا تُلتقط لقطة، وتقول خطوة `failure-screenshot` المتخطّاة السبب. |
| `off` | لا لقطة فشل. |
| `explicit` | اللقطة كما التُقطت. ولا تصح إلا مع `privacy.screenshots: "explicit"`؛ وإلا فالتكوين `INVALID_INPUT`. |

يُخزَّن الملف في مجلد التشغيل (`failures/<id>.png`، بصلاحية `0600`) ملفاً ناتجاً من النوع `failure_screenshot` مرتبطاً بالخطوة، وتشير إليه الطرفية وسجلا HTML وJSON. وتُلتقط بميزانية خاصة مدتها 5 ثوانٍ، فتعمل بعد انتهاء المهلة؛ ولا تغيّر نتيجة الاختبار أبداً؛ وتُتخطّى مع ملاحظة على هدف عامل بعيد (`failure screenshots are not available on worker targets`). والاختبار الذي فشل كما هو متوقع يحصل على لقطة أيضاً: دليلاً على شكل الكسر.

الإخفاء ليس ضماناً ضد البيانات الشخصية المجهولة. فهو يطلي العناصر التي يعرف فاحِص أنها حساسة (`sensitiveIds` و`sensitiveLabels` وحقول كلمات المرور)؛ أما اسم أو عنوان مرسوم في تسمية عادية فليس منها. أبقِ مجلدات التشغيل بخصوصية بيانات التطبيق، واضبط `"failureScreenshots": "off"` للتدفقات التي تعرض مثل هذه البيانات، وانظر [الخصوصية والتنقيح](privacy.md).

## حارس الواجهة الأمامية

إذا انهار التطبيق، أو قفزت خطوة إلى تطبيق آخر، فسيستنفد الانتظار التالي مهلته كلها. حارس الواجهة الأمامية ينهيه مبكراً. في كل موضع يراقب فيه المشغّل الشاشة (الانتظارات، والتثبيت قبل الإجراء، والسحب حتى الظهور)، حين يكون التطبيق الأمامي معلوماً وليس التطبيق قيد الاختبار وليس ضمن `allowedApps`، طوال `defaults.foregroundGuardMs` دون انقطاع، تفشل الخطوة بالرمز `PRECONDITION_FAILED`:

```
the app under test is not in front for 3.0 s (in front: com.android.launcher3); it may have crashed or opened another app. Set defaults.foregroundGuardMs: 0 if that is expected
```

وعلى أندرويد يُفشل الحارس الخطوة فوراً أيضاً إذا انتهت عملية التطبيق أو استُبدلت (انهيار أعاده أندرويد إلى شاشة سابقة فيبقى التطبيق في الواجهة): تذكر الرسالة اسم صنف الاستثناء (دون رسالته)، والقيمة `0` تعطّل هذا أيضاً.

| القيمة | المعنى |
|---|---|
| محذوفة | 3000 مللي ثانية |
| `0` | الحارس معطّل |
| من `1000` إلى `60000` | مدة السماح بالمللي ثانية |

الشرط المتحقق يفوز دائماً: فانتظار زر في نافذة نظام ينجح ما دامت تلك النافذة في الواجهة. اضبط `0` لاختبار يغادر التطبيق عمداً مدة أطول من مدة السماح (تسجيل دخول في متصفح، أو ورقة مشاركة تنتظرها بشرط مختلف)، أو أضف التطبيق الآخر إلى `allowedApps`.

في أندرويد، النافذة المنبثقة التي يفتحها التطبيق نفسه هي التطبيق لا تطبيق آخر: ينسب فاحص النافذة المنبثقة ذات التركيز (مثل اقتراحات المدقق الإملائي التي يفتحها النقر على حقل نص مركَّز عليه) إلى التطبيق الذي ترتبط بنافذته، متى صرّحت بذلك التطبيق وعملت بمعرّف مستخدمه. أما الطبقة العائمة ونافذة النظام ونافذة تطبيق آخر فتبقى تطبيقاً آخر عند الحارس وعند `allowedApps`. وعلى جهاز بأكثر من شاشة لا تُعرف النافذة المنبثقة وتُعدّ تطبيقاً آخر كما كانت.

```yaml
defaults:
  foregroundGuardMs: 0
```

## حين يفشل اختبار

الاختبار الفاشل لا يوقف `fahis run`. لكل اختبار محاولته ونتيجته، وينظَّف الجهاز (تعمل خطوات التنظيف وتُستعاد لوحة مفاتيح فاحِص)، ويبدأ الاختبار التالي من `setup` المعلن له. تُعرض النتائج بالترتيب، ورمز الخروج هو التجميع (`1` لاختبار فاشل و`4` للبنية التحتية؛ انظر [مرجع سطر الأوامر](cli.md#رموز-الخروج))، ويحتفظ كل فشل بخطوته وما توقعه وما رُصد ولقطته. وحده `--fail-fast` يوقف قبول اختبارات جديدة بعد أول اختبار غير ناجح، ويُعرض الباقي `skipped` ولا يُعرض ناجحاً أبداً. فالاختبار الذي يُسقط التطبيق إذن صف `failed` واحد، وتبقى الاختبارات بعده تعمل.

## هدف مغطّى

لا تنجح النقرة أو الضغطة المطوّلة على عنصر يغطّيه عنصر آخر. فإذا رُسم فوق نقطة النقر عنصر قابل للنقر (طبقة تحميل أو شريط إشعار أو مربع حوار) تواصل فاحِص المراقبة حتى `defaults.actionTimeoutMs`، فيُنتظر الغطاء الذي يزول؛ وإن بقي فشلت الخطوة بـ `PRECONDITION_FAILED` («target stayed covered by …») ولا يُرسل شيء. أما Maestro فكان سينقر الغطاء وينجح. الغطاء هو أي عنصر ظاهر يستقبل اللمس (قابل للنقر أو للنقر المطوّل). هذا الفحص لأندرويد فقط حالياً: ضمن النافذة المرصودة يعتمد على ترتيب رسم العناصر الذي يبلغ عنه الجهاز (بما فيه الارتفاع Z) لا على ترتيب إمكانية الوصول، وإن لم يبلغ الجهاز عنه فلا يُرفض شيء.

## بالمقارنة مع Maestro

| | Maestro | فاحِص |
|---|---|---|
| تدفق يجب أن يفشل | لا خيار لإعلانه؛ والحل البديل خارج Maestro (عكس رمز الخروج في سكربت)، وهذا لا يقول أين فشل التدفق ولماذا | `expect`: الخطوة ورمز الخطأ والرسالة جزء من الاختبار، والنجاح غير المتوقع أو الفشل في موضع آخر يُفشله |
| التحقق من الغياب | `assertNotVisible` | `assert` مع `absent` (و`text` مع `negate` لـ «هذا العنصر يعرض شيئاً آخر»)؛ انظر [الانتظار والتحقق](waits-assertions.md) |
| الأدلة عند الفشل | لقطة شاشة وتفريغ لهرمية العرض، والأمر الفاشل | `expected` و`actual` وفرق النص المُطبَّع وأقرب المرشحين ولقطة مخفية، في الطرفية وHTML وJUnit |
| انهيار التطبيق | يُرى غالباً مهلةً للأمر التالي فقط | `PRECONDITION_FAILED` بعد 3 ثوانٍ (حارس الواجهة الأمامية) |
| بعد تدفق فاشل | يواصل `maestro test <folder>` بالتدفق التالي | الأمر نفسه: كل اختبار نتيجة مستقلة؛ و`--fail-fast` اختياري |

انظر [الانتقال من Maestro](maestro-migration.md) للجدول الكامل.
