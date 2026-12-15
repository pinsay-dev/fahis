---
topic: apple-setup
title: إعداد Apple (iOS وtvOS)
---

# إعداد Apple (iOS وtvOS)

> **الحالة (المرحلة 4، قيد التنفيذ):** على macOS تعمل `fahis run` وإعادة التشغيل وجلسات MCP على محاكيات iOS باسم `fahis-*`. أما tvOS فما زال على مستوى المشغّل: لا تصل `fahis run` وMCP إلى أهداف tvOS بعد. تصف هذه الصفحة ما هو مُختبَر اليوم وما لم يُختبَر بعد.

يعمل فاحِص على iOS وtvOS عبر **محاكيات Xcode** على macOS فقط، باستخدام `xcrun simctl` و**WebDriverAgent (WDA)** المقفل. لا يتطلب خادم Appium مبنياً على Node.js.

## ما هو مُختبَر (D49)

| العنصر | الحالة |
|---|---|
| Xcode 27.2 (البناء 27B52) مع محاكي iOS 27.2 | **مُختبَر**: جولة حية ناجحة (إقلاع المحاكي، بناء WDA وتشغيله، إدخال عربي `مرحبا بالعالم 123` بحالة `verified`) |
| tvOS 27.2 على محاكي Apple TV 4K (الجيل الرابع) | **مُختبَر على المحاكي**: جولة WDA حية ناجحة للتركيز واختيار SELECT والرجوع (انظر أدناه) |
| إصدارات Xcode أو iOS أو tvOS الأخرى | غير مُختبَرة؛ قد تعمل، ولا يضمن فاحِص ذلك |
| iPhone وApple TV الفعليان | **غير مُختبَرين على العتاد**: يتطلبان توقيعاً وأداة `iproxy` وجولة اختبار على الجهاز نفسه |

نتيجة جولة tvOS: ضغط `RIGHT` ثم `SELECT` ثم `BACK` عبر برنامج التشغيل على عرض `examples/demo-tvos`. التطبيق العربي من اليمين إلى اليسار، فيبقى التركيز على `card-1` بعد `RIGHT`، وينقله `LEFT` إلى `card-2`؛ بعد `SELECT` صار `selected-label` «المختار: بطاقة 2»، وبعد `BACK` زاد `back-count` من 0 إلى 1. ليس في tvOS لمس، فالنقر غير مدعوم هناك والتحكم بالتركيز والمفاتيح فقط.

## محاكيات `fahis-` فقط

- ينشئ فاحِص محاكيات `fahis-*` فقط ويتحكم بها وحدها. الإنشاء والتشغيل والإيقاف والحذف وتثبيت تطبيق وتشغيل تطبيق وإنهاء تطبيق وتشغيل WDA واستئجار المحاكي كلها تتطلب البادئة `fahis-`، وإلا رُفضت بالرمز `POLICY_DENIED` قبل تشغيل أي شيء.
- المحاكيات الأخرى تظهر في الاكتشاف ولا تتغير أبداً. استخدام محاكٍ موجود لا يبدأ بـ `fahis-` غير مدعوم في هذه النسخة.
- الأسماء المستخدمة في الاختبارات: `fahis-ios-27-2` و`fahis-tvos-27`.
- لا يستخدم فاحِص أوامر جماعية مثل `simctl ... all`.

## الوضع بلا واجهة

افتراضياً يُقلع فاحِص المحاكي دون فتح تطبيق Simulator (`simctl boot` فقط)، فلا تظهر نافذة. يفتح البدء بالخيار `--headed` تطبيق Simulator، أو افتحه بنفسك إن أردت المشاهدة.

## WebDriverAgent

- الإصدار المقفل: `appium-webdriveragent` **16.16.0**، يُنزَّل من أرشيف npm الرسمي `https://registry.npmjs.org/appium-webdriveragent/-/appium-webdriveragent-16.16.0.tgz`.
- بصمة SHA-256 للأرشيف (يتحقق منها فاحِص قبل أي استخدام، ويرفض أي اختلاف في البصمة أو الحجم):

```text
20d874be0e2893c2dc1c5652575d755018c9edb7e074ee49b58c23f34d7f493b
```

- يُبنى WDA بواسطة `xcodebuild build-for-testing` بلا توقيع شيفرة، للمحاكي فقط، ويُشغَّل على منفذ محلي ضمن النطاق 8100 إلى 8199. يبدأ بالمتغير `USE_IP=127.0.0.1` فلا يستمع إلا على عنوان الحلقة المحلية؛ ويتحقق فاحِص بالأمر `lsof` أن المستمع الوحيد هو `127.0.0.1:<المنفذ>` وأنه يتبع المحاكي الذي بدأ عليه، وإلا أوقف مجموعة العمليات كلها.
- يُخزَّن المصدر المتحقَّق منه وناتج البناء في ذاكرة التخزين المؤقت لفاحِص ولا يعدّل مشروعك.

## تشغيل الاختبارات على محاكي iOS

على macOS، تعمل `fahis run` وإعادة التشغيل وجلسات MCP على محاكي iOS باسم `fahis-*`. أهداف tvOS غير مشمولة بهذا القسم (انظر [مصفوفة الدعم](support-matrix.md)).

1. أنشئ محاكياً وشغّله: `fahis device start fahis-iphone --platform ios`. يجب أن يبدأ الاسم بـ `fahis-`.
2. ابنِ WebDriverAgent مرة واحدة: `fahis doctor --fix --platform ios --device fahis-iphone`. ينزّل المصدر المقفل لـ WDA (أعلاه) ويبنيه مرة واحدة. يستغرق البناء الأول دقائق؛ ولا تحتاج إعادة التشغيل بعده إلى شبكة.
3. أضف هدفاً تحت `targets` في `fahis.config.json`:

   ```json
   "iphone": { "platform": "ios", "device": "fahis-iphone", "app": "com.example.app" }
   ```

   `device` هو اسم المحاكي أو معرّف UDID الخاص به. ويجب أن يكون `app` مدرجاً في `allowedApps`.

4. ثبّت التطبيق: `fahis app install path/to/App.app --target iphone`. المسار مجلد `.app`، مثل الذي يبنيه `examples/demo-native-ios/build.sh`.
5. شغّل الاختبارات: `fahis run tests/ --target iphone`.
6. MCP: استدعِ `start_session` مع `target: "iphone"`. يصدّر `save_test` اختباراً بصيغة YAML يُعاد تشغيله بـ `fahis run`.

ما يختلف عن Android:

- `setup.reset: clear_data` غير مدعوم على Apple. ولا يحاكيه فاحِص بإنهاء التطبيق وإعادة تشغيله أبداً.
- يبدأ `launch: true` التطبيق من جديد عبر WebDriverAgent (يُعاد تشغيل التطبيق مع كل جلسة).
- لا يلزم محرّك إدخال Unicode: يُضبط النص في الحقل مباشرة.
- يُعاد استخدام WebDriverAgent واحد لكل محاكٍ طوال عملية `fahis run` أو خادم MCP، ويتوقف عند خروج العملية.
- تُوقف الجلسة التالية على المحاكي أي WebDriverAgent تركته عملية قُتلت.

## الروابط العميقة على محاكٍ جديد

يسأل المحاكي الجديد «Open in <app>?» عند فتح رابط بمخطط مخصص بالأمر `simctl openurl`. قبل `open_link` يوافق فاحِص مسبقاً على المخطط في المحاكي إذا أعلنه التطبيق قيد الاختبار في `Info.plist` (`CFBundleURLTypes`)، ولهذا التطبيق وحده. أما مخطط تطبيق آخر فلا يُوافَق عليه: يظهر السؤال، وتسمّي الملاحظة SpringBoard (يرفضه `allowedApps`). ولا يُوافَق أبداً على `http` و`https`. وإن فشلت الموافقة تنجح الخطوة مع تحذير.

## منتقي الصور في النظام

المنتقي الذي يفتحه التطبيق هو PHPicker، أو `UIImagePickerController` (ويستخدمه منتقي الصور في Expo مع `allowsEditing`). يرسمه iOS، لكنه يُبلَّغ عنه داخل شجرة إمكانية الوصول للتطبيق قيد الاختبار نفسه، تحت معرّف حزمة التطبيق. لذلك يعامله فاحِص جزءا من التطبيق. لا يلزم إدخال في `allowedApps` ولا ينبغي إضافة أي إدخال. وإن أبلغ iOS يوما أن تطبيقا آخر في المقدمة (SpringBoard أو Photos) فإن الملاحظة تسمّي ذلك التطبيق ويُطبَّق رفض `allowedApps` المعتاد.

استخدمه كأي شاشة أخرى:

```yaml
- id: picker-shown
  wait:
    predicate:
      kind: visible
      selector: {role: button, name: {value: "Cancel"}}

- id: tap-photo
  tap:
    target:
      selector: {name: {regex: "Photo, [^,]* 2018, [^,]*"}}

# المنتقي القديم فقط: شاشة القص بعد اختيار صورة
- id: choose
  tap:
    target:
      selector: {role: button, name: {value: "Choose"}}

# أو أغلق المنتقي بلا صورة
- id: cancel-picker
  tap:
    target:
      selector: {role: button, name: {value: "Cancel"}}
```

- لخلايا الصور الدور `image` واسم مثل `Photo, 30 March 2018, 10:14 PM`. اختَرها بـ `name` مع `regex` (مطابقة كاملة).
- لا يحتاج النقر إلا عنصرًا ظاهرًا ومُفعَّلًا، فتُنقر خلية الصورة كما يُنقر الزر مع أن دورها `image`.
- لا يوجد مفتاح رجوع في iOS. أغلق المنتقي بزر `Cancel`.

### الأشجار العميقة

يضبط فاحِص قيمة `snapshotMaxDepth` في WebDriverAgent على 62. الافتراضي في WDA هو 50، وكان يقطع شاشات React Native وExpo، فيظهر المنتقي فوقها بشريط أدوات فقط. و62 هو أعمق ما يعيده XCTest. العناصر الأعمق من ذلك لا تراها أي أداة تعتمد على XCTest.

### الأذونات

يعيد `launch` مع `permissions: {camera: unset}` الإذن إلى «لم يُسأل» (`simctl privacy reset`)، فتظهر من جديد شاشة التطبيق التي تسبق طلب الإذن ثم مربع حوار النظام. أما `allow` و`deny` فيمنحان الإذن ويسحبانه. لبدء الاختبار بهذه الطريقة اضبط `setup: {launch: false}` واجعل أول خطوة `launch` مع `permissions`:

```yaml
setup:
  reset: none
  launch: false

steps:
  - id: launch-unset
    launch:
      appId: $app
      permissions:
        camera: unset
```

## اتفاقيات Apple

لا يقبل فاحِص أي اتفاقية من Apple نيابة عنك: لا ترخيص Xcode ولا اتفاقيات برنامج المطورين. إن طلب Xcode قبول الترخيص، فافعل ذلك بنفسك (`sudo xcodebuild -license`) قبل تشغيل فاحِص. لا يحتاج العمل على المحاكي إلى حساب مطوّر مدفوع.

## فحوص doctor

تعمل هذه الفحوص الخمسة فقط مع `--platform ios` أو `--platform tvos`، وهي للقراءة فقط: لا تُقلع محاكياً ولا تثبّت شيئاً. بدونهما تظهر كلها `not_applicable`.

- `apple.xcode_select`: يشغّل `xcode-select -p`؛ يفشل إن لم يكن Xcode مختاراً.
- `apple.xcodebuild`: يشغّل `xcodebuild -version`؛ ينجح مع Xcode 27.2 (27B52)، ويحذّر مع إصدار آخر غير مُختبَر، ويفشل إن تعذّر التشغيل.
- `apple.simctl_runtimes`: يقرأ `simctl list -j runtimes`؛ ينجح مع بيئة مُختبَرة، ويحذّر إن كانت المثبّتة غير مُختبَرة، ويفشل إن لم توجد بيئة iOS أو tvOS.
- `apple.wda_source`: يقارن مدخل `appium-webdriveragent` في ملف القفل (الإصدار والبصمة والحجم) بما بُني عليه فاحِص؛ يفشل إن اختلف.
- `apple.physical_signing`: يحذّر دائماً على macOS لأن الأجهزة الفعلية غير مُختبَرة.

على غير macOS تظهر الفحوص الخمسة `not_applicable`.

## المتطلبات

- macOS مع Xcode 27.2 ومنصتا iOS Simulator وtvOS Simulator المطلوبتان (`xcodebuild -downloadPlatform tvOS` تنزيل من Apple، وفاحِص لا ينزّلهما).
- مساحة قرص كافية لبناء WDA (مئات الميغابايت).

انظر أيضاً: [مصفوفة الدعم](support-matrix.md) و[استكشاف الأخطاء](troubleshooting.md).

## مسح بيانات التطبيق

على المحاكي، يعيد `clear_state` و`launch` مع `clearState: true` تثبيت التطبيق من نسخة من حزمته المثبتة. فتبدأ بيانات التطبيق وإعداداته وأجوبة الأذونات من جديد، وتبقى عناصر سلسلة المفاتيح كما بعد إلغاء التثبيت الفعلي. ويجب أن يكون التطبيق مثبتًا مسبقًا.
