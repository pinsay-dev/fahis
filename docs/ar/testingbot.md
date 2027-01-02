---
topic: testingbot
title: التشغيل على أجهزة TestingBot الحقيقية
---

# التشغيل على أجهزة TestingBot الحقيقية

[English](../en/testingbot.md)

## 1. ما هو

يستطيع فاحِص (Fahis) تشغيل هاتف Android فعلي أو iPhone في سحابة TestingBot الأوروبية. يتصل بمحور Appium الخاص بـ TestingBot عبر HTTPS، فلا تحتاج إلى Android SDK محلي ولا `adb` ولا Appium ولا Java. الملف التنفيذي `fahis` هو كل ما تثبّته.

Android وiOS متاحان ومُختبَران على أجهزة TestingBot الفعلية ([حالة التأهيل](#12-حالة-الاختبار-والتأهيل)). ويشغّل iOS (`platform: "ios"`) ملف `.ipa`: إما غير موقَّع (يعيد TestingBot توقيعه) أو موقَّعًا بشهادة Enterprise مع `resigningEnabled: false`؛ انظر [أجهزة iOS الحقيقية](#13-أجهزة-ios-الحقيقية).

## 2. الحساب وبيانات الاعتماد

تحتاج إلى حساب TestingBot:

- تجربة مجانية: <https://testingbot.com/users/sign_up>؛
- خطة المصدر المفتوح (Open Source) المجانية للمشاريع مفتوحة المصدر: <https://testingbot.com/open-source>.

انسخ مفتاح API وسرّه من <https://testingbot.com/members/user/edit> وصدّرهما:

```sh
export TESTINGBOT_KEY=...
export TESTINGBOT_SECRET=...
```

يعمل `TB_KEY` و`TB_SECRET` بديلين. وإذا وُجد متغيّر `TESTINGBOT_*` ومتغيّر `TB_*` معاً فالأولوية لـ `TESTINGBOT_*`.

تبقى بيانات الاعتماد في البيئة (environment) فقط، ولا تُكتب أبداً في `fahis.config.json`. يرفض فاحِص أي تكوين يحاول ذلك (مثل `key` أو `secret` أو `apiKey` أو `username` أو `password` أو `token` داخل `testingbot`، أو عنوان URL فيه بيانات مستخدم):

```text
testingbot.secret: credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment
```

ينقّح فاحِص القيمتين من كل المخرجات: السجلات ونتائج MCP والتقارير و`run.json` ورسائل الأخطاء.

## 3. البدء السريع

أضف الكائن `testingbot` إلى هدف:

```json fahis-config
{
  "schemaVersion": 1,
  "language": "ar",
  "targets": {
    "tb": {
      "platform": "android",
      "app": "dev.pinsay.fahis.demo",
      "testingbot": {
        "appFile": "app/build/outputs/apk/debug/app-debug.apk",
        "device": "Galaxy S2*",
        "version": "13*"
      }
    }
  },
  "artifactsDir": ".fahis/artifacts",
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

ثم:

```sh
fahis doctor --testingbot                      # بيانات الاعتماد ودقائق الحساب ومطابقة الجهاز
fahis devices --testingbot --available         # الأجهزة الحرة الآن
fahis run tests/ --target tb                   # تشغيل الاختبارات على هاتف حقيقي
fahis mcp --target tb                          # وكيل يستكشف التطبيق على هاتف حقيقي
```

الأمران `fahis doctor --testingbot` و`fahis devices --testingbot` لا يبدآن جلسة ولا يستهلكان دقائق. انظر [مرجع سطر الأوامر](cli.md).

## 4. مرجع التكوين

كل الحقول اختيارية ما لم يُذكر غير ذلك، وتقع ضمن `targets.NAME.testingbot` ([التكوين](configuration.md)). حدّد واحداً فقط من `appFile` و`appUrl`، وإما `device` أو `deviceId`.

| الحقل | النوع | الافتراضي | المعنى |
|---|---|---|---|
| `appFile` | نص | لا يوجد | ملف `.apk` محلي (Android) أو `.ipa` (iOS). المسار النسبي يُحلّ بالنسبة إلى مجلد ملف التكوين. |
| `appUrl` | نص | لا يوجد | `tb://<appkey>` من رفع سابق إلى TestingBot، أو عنوان `https://`. |
| `device` | نص | لا يوجد | اسم الجهاز أو نمط فيه `*`، مثل `Pixel 8` أو `Galaxy S2*`. |
| `version` | نص | أي إصدار | إصدار النظام أو نمط فيه `*`، مثل `14` أو `1*`. |
| `deviceId` | عدد صحيح | لا يوجد | المعرّف الدقيق من `fahis devices --testingbot`. يثبّت الطراز والإصدار؛ حدّده وحده. |
| `realDevice` | منطقي | `true` | طلب جهاز فعلي. |
| `phoneOnly` | منطقي | `false` | الهواتف فقط. لا يجتمع مع `tabletOnly`. |
| `tabletOnly` | منطقي | `false` | الأجهزة اللوحية فقط. لا يجتمع مع `phoneOnly`. |
| `appiumVersion` | نص | يختاره TestingBot | إصدار Appium الذي يشغّله TestingBot. اتركه فارغاً إلا إذا احتجت إصداراً بعينه: يختار TestingBot حينها إصداراً يدعمه الجهاز. القيمة `latest` مرفوضة على بعض الهواتف. |
| `locale` | نص | لغة الجهاز | `ar` أو `ar-SA`: يضبط لغة التطبيق (والمنطقة) للجلسة. |
| `tunnelIdentifier` | نص | لا يوجد | نفق (Tunnel) TestingBot للوصول إلى تطبيقات خلف جدار ناري. |
| `resigningEnabled` | منطقي | افتراض TestingBot (إعادة التوقيع) | iOS فقط. `false` لملف `.ipa` موقَّع بتوقيع Enterprise ولا يجب أن يعيد TestingBot توقيعه. يُرفض على Android. |
| `build` | نص | تلقائي | اسم البناء في لوحة TestingBot ([القسم 8](#8-الجلسات-والدقائق-والنتائج)). |
| `name` | نص | تلقائي | اسم الاختبار في اللوحة. |
| `sessionPerTest` | منطقي | `false` | جلسة لكل اختبار بدل جلسة لكل هدف. |
| `allocationTimeoutSec` | عدد صحيح | `300` | مدة انتظار جهاز حر. المدى من 30 إلى 3600. |
| `idleTimeoutSec` | عدد صحيح | `300` | ينهي TestingBot الجلسة التي لا تصلها أوامر بعد هذه المدة. المدى من 60 إلى 7200. |
| `maxDurationSec` | عدد صحيح | `1800` | أطول عمر للجلسة. المدى من 300 إلى 10800. |
| `cloudVideo` | منطقي | `false` | اشتراك اختياري: يسجّل TestingBot الشاشة. |
| `cloudScreenshots` | منطقي | `false` | اشتراك اختياري: يلتقط TestingBot لقطات للخطوات. |
| `cloudLogs` | نص | `off` | `off` أو `strip-parameters` أو `full` ([القسم 7](#7-الخصوصية)). |
| `hubUrl` | نص | `https://hub.testingbot.com/wd/hub` | محور Appium. `https://` فقط (و`http://` للعنوان المحلي loopback فقط). |
| `apiUrl` | نص | `https://api.testingbot.com/v1` | واجهة REST. القاعدة نفسها. |

لا يجوز أن يضبط الهدف الذي فيه `testingbot` أيضاً `device` أو `avd` أو `worker` أو `start` أو `apple` أو `vendorDevice`: اختر الجهاز في `testingbot.device` أو `testingbot.deviceId`.

## 5. اختيار الجهاز

- `device` اسم أو نمط فيه `*`؛ و`version` إصدار أو نمط فيه `*`. كلاهما يطابق كتالوج TestingBot (`fahis devices --testingbot`).
- `deviceId` يثبّت عنصراً واحداً من الكتالوج، أي طرازه وإصداره. حدّده وحده.
- `phoneOnly` أو `tabletOnly` يضيّق المطابقة.

يفحص فاحِص الكتالوج قبل أن يطلب جلسة. وإذا لم يطابق شيء يفشل فوراً برمز الخروج `2` ويسرد حتى 10 أسماء متاحة، بينما يترك TestingBot نفسه الطلب معلّقاً بلا جواب. مع النمط، يطلب Fahis من TestingBot الاسم والإصدار الدقيقين لجهاز مطابق متاح في تلك اللحظة. وإذا طابقت أجهزة لكنها كلها مشغولة (أو استُنفد التوازي المسموح في خطتك) يبقى الطلب في الانتظار حتى `allocationTimeoutSec` ثم يفشل برمز الخروج `4`. ويُحسب وقت الحجز أيضًا ضمن مهلة الاختبار `--timeout` (افتراضيًا دقيقتان): ارفعها حين تكون الأجهزة مشغولة كثيرًا.

## 6. التطبيق

- `appFile`: يقرأ فاحِص اسم الحزمة من ملف APK ويقارنها بـ `app` في الهدف قبل أي رفع، ثم يرفع الملف مرة واحدة في كل تشغيل. وتُرفض الحزمة المختلفة.
- `appUrl`: مفتاح `tb://…` من رفع سابق، أو عنوان `https://` ينزّله TestingBot.

يثبّت TestingBot التطبيق عند بدء الجلسة. ولا توجد عمليات تثبيت أثناء الجلسة، فالأمر `app install` غير متاح على هذه الأهداف، ويُرفض `fahis mcp --read-only` عليها بالرمز `UNSUPPORTED_CAPABILITY`.

## 7. الخصوصية

كل ما يسجّله TestingBot يُخزَّن في سحابته، خارج تنقيح فاحِص. لذلك يرسل فاحِص أكثر الإعدادات خصوصية افتراضياً:

| الإمكانية المُرسَلة | القيمة | السبب |
|---|---|---|
| `public` | `false` | صفحة الجلسة غير عامة. |
| `screenrecorder` | `false` | لا فيديو سحابي، إلا مع `cloudVideo`. |
| `screenshot` | `false` | لا لقطات للخطوات، إلا مع `cloudScreenshots`. |
| `recordLogs` | `false` | لا سجلات Appium، إلا مع `cloudLogs`. |
| `appium:logcatFilterSpecs` (Android) | `ActivityManager:I` و`AndroidRuntime:E` و`DEBUG:F` و`*:S` | يحتفظ Appium من سجل الهاتف بأسطر العمليات التي تبدأ أو تنتهي أو تنهار فقط. يبحث فيها فاحِص حين لا يمكن قراءة التطبيق، ولا يخزنها ولا يعرضها أبداً. ولا تُرسَل مع `cloudLogs`، فتبقى سجلاتك المسجَّلة كاملة. |

القيمة الافتراضية لـ `cloudLogs` هي `off` وليست `strip-parameters`. فـ TestingBot يحتفظ بسجلات Appium حتى مع إزالة المعاملات، وهذه السجلات تحمل النص الذي يكتبه الاختبار. أما `full` فيسجّل كل شيء.

كل اشتراك اختياري (opt-in) مسموح، ويطبع فاحِص تحذيراً له:

```text
TestingBot cloud video is on: what TestingBot records is outside Fahis's redaction
```

(وبالطريقة نفسها `screenshots` و`logs`.) أما لقطات فاحِص نفسه ولقطات الفشل فتتبع `privacy.*` تماماً كما على جهاز محلي ([الخصوصية والتنقيح](privacy.md#testingbot-أجهزة-السحابة)).

## 8. الجلسات والدقائق والنتائج

- **جلسة لكل هدف.** يفتح `fahis run` جلسة عند أول اختبار لهدف ويعيد استعمالها للاختبارات التالية. اضبط `sessionPerTest: true` لجلسة جديدة لكل اختبار (دقائق أكثر وانتظار أجهزة أكثر). والاختبارات على هدف واحد لا تتداخل أبداً.
- **تطبيق لا يبدأ.** يشغّل TestingBot التطبيق قبل أن يعطي الجلسة، ولا يعطيها إذا لم يظهر التطبيق في الواجهة. وجوابه واحد للتطبيق الذي ينهار وللتطبيق الحي الذي يفتح تطبيقاً آخر، فلا يسمّي فاحِص ذلك انهياراً. بل يفتح جلسة ثانية لا تشغّل التطبيق (`appium:autoLaunch: false`)، ويذكر ذلك في تحذير إذا استمر الاختبار، ثم يشغّل التطبيق بنفسه: التطبيق الذي انتهى، بحسب حالته أو (في Android) سجل الهاتف، يُفشل الاختبار بالرسالة `the app under test crashed (…)` ورمز الخروج 1 (وعلى iPhone أيضاً التطبيق الذي يطول بدؤه حتى ينهيه iOS)، وتستعمل الاختبارات التالية في التشغيل الجلسة نفسها. والتطبيق الحي الذي يذهب خلف تطبيق آخر لا يُسمّى منهاراً: يقول الاختبار إن التطبيق ليس في الواجهة (`not in front`، رمز الخروج 1)، أو إنه لم يصل إليها (`did not reach the foreground`، رمز الخروج 4) إذا لم يُرَ فيها قط. والمحاولة الأولى والجلسة الثانية كلتاهما تستهلكان من الدقائق ومن `--timeout` الاختبار: بالقيمة الافتراضية (دقيقتان) ينتهي أول اختبار على iPhone غالباً قبل أن يعرف فاحِص أكثر، فاستعمل `--timeout 5m` هناك. أما ملف التطبيق الذي لا يمكن تثبيته والاسم الخاطئ والجهاز المشغول فلكل منها خطؤه كما كان.
- **التقاعد.** ينهي فاحِص الجلسة قبل أن تتجاوز `maxDurationSec` (يترك هامش 60 ثانية زائد مهلة الاختبار) ويفتح جلسة جديدة للاختبار التالي.
- **التنظيف.** عند انتهاء التشغيل ينهي فاحِص كل جلسة فتحها. وإذا قُتل فاحِص (تعطّل أو `kill -9`) ينهي TestingBot الجلسة بنفسه بعد `idleTimeoutSec`. وتستمر الدقائق في الاحتساب حتى ذلك الحين، فأبقِ هذه القيمة منخفضة. وقد يحصل طلب ألغته `allocationTimeoutSec` على جهاز لاحقاً، ويبقى الجهاز محجوزاً حتى `idleTimeoutSec`.
- **النتيجة (verdict).** في نهاية الجلسة يخبر فاحِص TestingBot بالنتيجة: ناجحة فقط إذا نجحت كل الاختبارات في الجلسة، مع رسالة مثل `3 passed, 1 failed; first failure: tests/login.fahis.yaml`، والمجموعة `fahis`. هذا بأفضل جهد: فشل الإرسال تحذير وليس فشلاً للاختبار. وترسل جلسة MCP اسماً فقط (`fahis mcp <session id>`) والمجموعة.
- **اسم البناء (build).** `testingbot.build`، وإلا `TESTINGBOT_BUILD`، وإلا بناء بيئة CI (في GitHub Actions `$GITHUB_REPOSITORY #$GITHUB_RUN_NUMBER`، وكذلك GitLab CI وCircleCI وJenkins)، وإلا `fahis <yyyy-mm-dd>` بتوقيت UTC.
- **اسم الاختبار.** `testingbot.name`، وإلا مسار الاختبار حين تكون لكل اختبار جلسته، وإلا `fahis run <run id>`.
- **التقارير.** يسجّل `run.json` المزوّد واسم الجهاز ونظامه ومعرّف الجلسة ورابط اللوحة (`https://testingbot.com/members/tests/<id>`). ويعرضها تقريرا HTML وMarkdown وملخص التشغيل ([التقارير](reports.md)).

## 9. الفروق في الإمكانات عن المحاكي المحلي

| الإمكانية | على أجهزة TestingBot الحقيقية |
|---|---|
| إدخال Unicode | `set_text` مع التحقق بالقراءة الراجعة؛ ولا يمكن تثبيت لوحة إدخال فاحِص (IME). يُكتب النص العربي ويُتحقق منه بدقة. يُعرض على أنه محدود (limited). |
| لوحة المفاتيح على الشاشة | تبقى لوحة مفاتيح الجهاز ظاهرة بعد `fill`. يُرفض `tap` أو `long_press` تقع نقطته تحتها بالخطأ `PRECONDITION_FAILED` (ولا يُرسَل شيء). أخفِها أولاً بـ `press_key: {key: back}`. |
| `press_key: backspace` (iPhone) | يحتاج إلى حقل نصّي عليه التركيز: انقر الحقل أو املأه أولاً، أو استعمل `erase_text`. وبدونه تفشل الخطوة بالخطأ `PRECONDITION_FAILED` ولا يُرسَل شيء. ويحذف عند موضع المؤشر، وكذلك في حقل متعدد الأسطر وفي حقول صفحة ويب داخل التطبيق. |
| `press_key: enter` و`tab` (iPhone) | يُرسلان كضغطات مفاتيح. وعمل كلاهما على هواتف iPhone أخرى (iOS من 17.5 إلى 27.2) وعلى iPad بنظام iOS 27.3. أما iPhone Duo (iOS 27.3) في TestingBot فله حدود تخصّه، وليست من فاحِص (2027-01-02، محاولة واحدة لكل حالة: Enter في حقل نصي وحقل كلمة مرور وTab في حقل نصي عبر فاحِص، والبقية عبر Appium مباشرة). يعمل Enter عليه في الحقول النصية وحقول كلمات المرور والحقول متعددة الأسطر (سطر جديد) ونماذج الويب. وينقل Tab التركيز في نموذج الويب، لكنه لا ينقله في التطبيق الأصلي: يكتب محرف جدولة في الحقل النصي أو الحقل متعدد الأسطر، ولا يفعل شيئاً في حقل كلمة المرور، فانقر الحقل التالي أو املأه بدلاً من ذلك. والتطبيق الذي يستمع إلى ضغطات لوحة مفاتيح فعلية لا يصله هناك أي من المفتاحين، ومع ذلك تنجح الخطوة. وعلى كل هاتف iPhone، أضف بعد المفتاح تحققاً مما يجب أن يغيّره. وبدلاً من Enter يمكنك أيضاً [نقر مفتاح اللوحة نفسه](yaml-tests.md#مفتاح-return-في-لوحة-مفاتيح-iphone). |
| الفيديو | لا فيديو محلي. و`cloudVideo` يسجّل في سحابة TestingBot (انظر [القسم 7](#7-الخصوصية)). |
| `app_install` | غير مدعوم: يثبّت TestingBot التطبيق عند بدء الجلسة. |
| `media_push` | غير مدعوم: `adb push` غير متاح. |
| `permissions` | غير مدعوم: `pm grant` و`pm revoke` مرفوضان. ويمنح TestingBot الأذونات التي يطلبها التطبيق عند التثبيت. |
| `setup.locale` | غير متاح. استعمل `testingbot.locale` بدلاً منه. |
| كشف الانهيار | `pidof` و`logcat` مرفوضان، فيسأل فاحِص Appium عن حالة التطبيق ما دام تطبيق آخر في الواجهة. التطبيق الذي كان في الواجهة ولم يعد يعمل يُبلَّغ عنه منهاراً (`its process ended; this device does not let Fahis read its crash log …`)، وكذلك إذا أنهى التطبيق نفسه، لأن سجل الانهيارات لا يُقرأ هناك. أما التطبيق الذي يُعاد تشغيله فوراً، أو انهيار يعيده Android إلى شاشة سابقة من التطبيق، فلا يُرى، إلا التطبيق الذي [ينتهي مرة بعد مرة وهو يبدأ](negative-tests.md#حارس-الواجهة-الأمامية): يُظهره سجل الهاتف المقروء عبر Appium. ويسأل فاحِص كذلك إذا لم يصل التطبيق إلى الواجهة خلال 15 ثانية من تشغيله في `setup`. وقد يُبقي الهاتف عملية التطبيق المنهار وهو يعرض رسالة عنه: عندها يبحث فاحِص، بعد التشغيل في `setup`، عن الانهيار في سجل الهاتف. والتطبيق الذي ينتهي عند كل تشغيل يحصل على [جلسة ثانية](#8-الجلسات-والدقائق-والنتائج) يشغّله فيها فاحِص ويسمّي الانهيار إذا أثبتته حالة التطبيق أو سجل الهاتف. |
| وقت الإجراء | للخطوة `actionTimeoutMs` زائد 5 ثوانٍ لتجيب، وعلى TestingBot 30 ثانية إضافية، لأن خطوة `fill` أو `erase_text` واحدة تحتاج نحو 30 طلباً إلى خادم TestingBot، وقد يتجاوز الاتصال البطيء وحده المهلة (`ACTION_TIMEOUT`، رمز الخروج 4) مع أن النص أُدخل. ولا يعيد فاحِص إرسال الإجراء أبداً. ولهذا استثناءان: تبقى خطوة `launch` على الثواني الخمس وحدها، وتحصل الخطوة التي تعيد ضبط التطبيق على 120 ثانية إضافية كما على الجهاز المحلي. |
| الروابط العميقة (Deep links) | مدعومة عبر Appium. |
| مسح البيانات | مدعوم عبر `pm clear`. |

تذكر القائمة البيضاء المنشورة لدى TestingBot أوامر shell ترفضها أجهزتها الحقيقية. وقد لاحظنا في 2026-12-08 أن `am` و`getprop` و`monkey` و`pidof` و`logcat` و`cmd` و`pm grant` تعيد HTTP 403، بينما يعمل `dumpsys` و`pm clear` و`input`. يحوّل فاحِص ما يحتاجه إلى أوامر Appium (`activateApp` و`terminateApp` و`deepLink` و`deviceInfo`) ويُبلغ عن الباقي بأنه غير مدعوم. وقد يتغير هذا من جهة TestingBot دون إشعار.

## 10. التكامل المستمر

مهمة GitHub Actions. ثبّت فاحِص كما في [التكامل المستمر](ci.md)، واحفظ المفتاح والسر في أسرار المستودع (secrets):

```yaml
name: fahis-testingbot
on: [pull_request]

jobs:
  real-device:
    runs-on: ubuntu-latest
    env:
      TESTINGBOT_KEY: ${{ secrets.TESTINGBOT_KEY }}
      TESTINGBOT_SECRET: ${{ secrets.TESTINGBOT_SECRET }}
    steps:
      - uses: actions/checkout@v4

      - name: Build the app
        run: ./gradlew assembleDebug

      - name: Install Fahis
        run: |
          curl -fsSLO https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh
          sh install.sh --version 0.1.0
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"

      - name: Check the account and the device
        run: fahis doctor --testingbot

      - name: Run the tests on a real device
        run: fahis run tests/ --target tb --report json,junit

      - name: Upload the run folder
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: fahis-runs
          path: .fahis/
```

استبدل `0.1.0` بإصدار فاحِص الذي تثبّته. لا تحصل طلبات الدمج (pull requests) من النسخ المتفرعة (forks) على أسرار المستودع، فتفشل المهمة هناك برمز الخروج `3`؛ شغّلها عند الدفع (push) أو لطلبات الدمج من المستودع نفسه فقط. واسم البناء الافتراضي `<repository> #<run number>`.

## 11. استكشاف الأخطاء

| الرسالة | الخروج | الحل |
|---|---|---|
| `TestingBot credentials are not set: set TESTINGBOT_KEY and TESTINGBOT_SECRET (or TB_KEY and TB_SECRET)` | `3` | صدّر المتغيّر أو المتغيّرات الناقصة من <https://testingbot.com/members/user/edit>. تذكر الرسالة الناقص فقط. |
| `TestingBot rejected the credentials (HTTP 401)` (أو `403`) | `3` | المفتاح أو السر خاطئ أو أُعيد ضبطه. انسخهما من جديد. |
| `the TestingBot account has no minutes left` | `3` | انتظر تجديد الخطة، أو استعمل خطة المصدر المفتوح. ويحذّر `fahis doctor --testingbot` عند أقل من 10 دقائق. |
| `no TestingBot android device matches device=… version=…; available names: …` | `2` | شغّل `fahis devices --testingbot` ثم صحّح `device` أو `version` أو `deviceId`. |
| `no TestingBot device was allocated within <n> s: the matching devices are busy or the account's concurrency limit (<m>) is in use` | `4` | أعد المحاولة لاحقاً، أو وسّع `device` بنمط `*`، أو ارفع `allocationTimeoutSec`، أو أنهِ جلسات أخرى على الحساب. |
| `TestingBot could not start the app <app>, and does not say why. …` | `4` | لم يظهر التطبيق في الواجهة، ولم يمكن فتح الجلسة الثانية أيضاً، أو لم يجرّبها فاحِص لأن وقت الاختبار انتهى (الرسالة تذكر السبب). تأكد أن هذا البناء يفتح ويبقى مفتوحاً على هاتف فعلي بإصدار النظام نفسه، ثم ارفع `--timeout` وأعد التشغيل. |
| `testingbot hub HTTP 404: Session … ended …` | `4` | انتهت الجلسة أثناء التشغيل، غالباً بسبب `idleTimeoutSec` أو `maxDurationSec`. ارفعهما أو اقصر الاختبار. |
| `targets.<t>.testingbot.hubUrl: must be https:// (http only for loopback)` | `2` | استعمل عنوان `https://` (وكذلك `apiUrl`). |
| `testingbot.appFile <path> is package <x>, not the target app <y>` | `5` | وجّه `appFile` إلى APK الخاص بـ `app` في الهدف، أو صحّح `app` و`allowedApps`. |
| `read-only sessions are not available on TestingBot targets: TestingBot installs the app at session start` | `3` | شغّل `fahis mcp --target tb` دون `--read-only`. |

## 12. حالة الاختبار والتأهيل

هواتف Android على TestingBot بمستوى `مُختبَر على أجهزة TestingBot الفعلية`: اجتازت مجموعة اختبارات حية على هاتف Pixel 8 فعلي (Android 17) في 2026-12-08 ([الأدلة](../../qualification/testingbot-real-devices.md)). لم تُشغَّل طرازات أو إصدارات أخرى، ولا يشمل ذلك الهواتف الموصولة محلياً عبر USB. انظر [مصفوفة الدعم](support-matrix.md).

أجهزة iPhone على TestingBot بمستوى `مُختبَر على أجهزة TestingBot الفعلية`: اجتازت مجموعة اختبارات عقد العرض التجريبي لـ iOS على iPhone 16 فعلي (iOS 26.5) في 2026-12-15 ([الأدلة](../../qualification/testingbot-real-devices.md#ios-run-2026-12-15-on-fc7b89f)). لم تُجتَز طرازات أو إصدارات أخرى، ولا يشمل ذلك أجهزة iPhone الموصولة محلياً عبر USB.

## 13. أجهزة iOS الحقيقية

يستطيع فاحِص أيضاً تشغيل جهاز iPhone حقيقي على TestingBot (XCUITest عبر موزّع TestingBot). لا تحتاج إلى حساب Apple Developer، ولا إلى جهاز Mac في التكامل المستمر سوى للبناء.

**بناء ملف `.ipa` غير موقّع.** ابنِ للجهاز دون توقيع، ثم اضغط `.app` داخل مجلد `Payload`:

```sh
xcodebuild -project App.xcodeproj -scheme App -configuration Release -sdk iphoneos \
  -destination 'generic/platform=iOS' -derivedDataPath build CODE_SIGNING_ALLOWED=NO build
mkdir Payload && cp -R build/Build/Products/Release-iphoneos/App.app Payload/ && zip -qr app.ipa Payload
```

**إعادة التوقيع.** يعيد TestingBot توقيع ملف `.ipa` عند رفعه. تتوقف صلاحيات (entitlements) مثل الإشعارات الفورية والنطاقات المرتبطة (الروابط العالمية) ومجموعات التطبيقات وiCloud عن العمل. وتبقى مخططات الروابط المخصصة (custom URL schemes) تعمل. يمكن لبناء موقَّع بتوقيع Enterprise الاحتفاظ بتوقيعه بضبط `"resigningEnabled": false`.

**التكوين.** استعمل `platform: "ios"`، وضع معرّف الحزمة (bundle id) في `app`، ووجّه `testingbot.appFile` إلى ملف `.ipa`:

```json fahis-config
{
  "schemaVersion": 1,
  "language": "ar",
  "targets": {
    "tb-ios": {
      "platform": "ios",
      "app": "dev.pinsay.fahis.demo",
      "testingbot": {
        "appFile": "app.ipa",
        "device": "iPhone*",
        "version": "26*"
      }
    }
  },
  "artifactsDir": ".fahis/artifacts",
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

**الفروق في الإمكانات.** يطابق iOS على TestingBot محاكي iOS إلا في ما يلي:

| الإمكانية | على أجهزة iPhone الحقيقية في TestingBot |
|---|---|
| الروابط العميقة (Deep links) | مدعومة (`mobile: deepLink`). |
| `app_reset` | مدعومة (`removeApp` + `installApp` برابط التطبيق الخاص بالجلسة). |
| `key_press` | محدودة: زر الرئيسية (home) لا يُخرج التطبيق إلى الشاشة الرئيسية على أجهزة iPhone الحقيقية في TestingBot. |
| إدخال Unicode | محدود: `set_value` مع التحقق بالقراءة الراجعة؛ واجتاز النص العربي الاختبار الحي على iPhone 16 (iOS 26.5). |
| `app_install` | غير مدعوم: يثبّت TestingBot التطبيق عند بدء الجلسة؛ ولا تثبيت أثناء الجلسة. |
| `media_push` | غير مدعوم: دفع الملفات غير متاح على أجهزة iPhone الحقيقية في TestingBot. |
| `permissions` | غير مدعوم: تغيير الأذونات يتطلب محاكياً؛ ولا يمنح TestingBot أي إذن أثناء التشغيل على أجهزة iPhone الحقيقية. |
| الفيديو | غير مدعوم: تسجيل الشاشة محلياً غير متاح على TestingBot؛ و`testingbot.cloudVideo` يسجّل في سحابة TestingBot. |

**الأجهزة المشغولة.** إذا كان الجهاز الذي سمّيته بالاسم الدقيق قيد الاستعمال، يستسلم TestingBot بعد نحو 390 ثانية برسالة «device is currently in use». فضّل نمطًا في `device` (`iPhone*`) على اسم واحد محدد: يختار Fahis حينها جهازًا مطابقًا متاحًا. ويُبلغ فاحِص عن الفشل بالخطأ `RESOURCE_LIMIT`.

**الحالة.** دعم iOS على TestingBot بمستوى `مُختبَر على أجهزة TestingBot الفعلية` (iPhone 16، iOS 26.5): انظر [حالة التأهيل](#12-حالة-الاختبار-والتأهيل).
