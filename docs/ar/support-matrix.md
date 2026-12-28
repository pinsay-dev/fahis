---
topic: support-matrix
title: مصفوفة الدعم
---

# مصفوفة الدعم

يعرض هذا الجدول حالة الاختبار لكل منصة وواجهة. تربط كل خانة `مُختبَر` ملف الأدلة في [`qualification/`](../../qualification/README.md) الذي يسجّل التاريخ والالتزام (commit) والأمر وأسطر النتائج. راجع [سياسة الإصدار](release-policy.md) لمعرفة معنى «غير مُختبَر على العتاد الفعلي».

«مُختبَر» تعني أن مجموعة اختبارات حية ذات معايير موثّقة نجحت على المنصة أو الواجهة المذكورة، وأن لها ملف أدلة في `qualification/` يسجّل تاريخ التشغيل والالتزام والأمر وأسطر النتائج، ولا تعني أن المنصة مناسبة أو كفؤة بوجه عام.

المستويات:

- `مُختبَر (محاكي)`: اجتازت مجموعة اختبارات حية على محاكي Android أو محاكي Apple.
- `مُختبَر (Chrome بلا واجهة)`: اجتاز مسار ويب التلفاز اختبارات حية على تطبيق الويب التجريبي في Chrome بلا واجهة (وفي محرك Chromium قديم داخل حاوية حيث تذكر الملاحظات ذلك). لا يدخل أي تلفاز في ذلك.
- `مُختبَر على أجهزة TestingBot الفعلية`: اجتازت مجموعة اختبارات حية على أجهزة فعلية في سحابة TestingBot؛ لا يشمل ذلك الأجهزة الموصولة محلياً عبر USB.
- `غير مُختبَر على العتاد الفعلي`: لا توجد تجربة على جهاز فعلي من هذه الفئة. لا تغني المحاكيات عن ذلك.
- `لم يُقَس`: لم يُقَس، فلا يدّعي فاحِص شيئاً.
- `غير مدعوم`: مرفوض أو غير متاح في هذا الإصدار.

| المنصة | الواجهة | المستوى | الأدلة | ملاحظات |
|---|---|---|---|---|
| هاتف Android (محاكي) | واجهات أصلية | مُختبَر (محاكي) | [محاكي Android](../../qualification/android-emulator.md) | قِيس على صورة محاكي API 37 فقط؛ الإصدارات الأخرى غير مُختبَرة |
| هاتف Android (محاكي) | Flutter | مُختبَر (محاكي) | [محاكي Android](../../qualification/android-emulator.md) | تطبيق Flutter التجريبي؛ دلالات UIA2 مع محرّك فاحِص لـ Unicode (لوحة مفاتيح فاحِص بُنيت من المصدر لهذا القياس؛ وليست في 0.1.9 وما قبله) |
| هاتف Android (محاكي) | WebView | مُختبَر (محاكي) | [محاكي Android](../../qualification/android-emulator.md) | شاشة WebView في التطبيق الأصلي التجريبي |
| هاتف Android (محاكي) | React Native | لم يُقَس | [اختبارات الأداء](../../qualification/benchmarks.md) | لم يُقَس أي تطبيق React Native |
| هاتف Android (فعلي، سحابة TestingBot) | واجهات أصلية | مُختبَر على أجهزة TestingBot الفعلية | [أجهزة TestingBot الفعلية](../../qualification/testingbot-real-devices.md) | Pixel 8 بنظام Android 17 عبر أهداف `testingbot` ([TestingBot](testingbot.md))؛ الطرازات والإصدارات الأخرى غير مُختبَرة |
| هاتف Android (فعلي، USB محلي) | كل الواجهات | غير مُختبَر على العتاد الفعلي | لا يوجد | يتطلب اجتياز اختبارات العتاد الفعلي قبل إعلان الاستقرار؛ أدلة TestingBot لا تشمل الهواتف الموصولة محلياً عبر USB |
| Android TV (محاكي) | أصلي، DPAD والتركيز | مُختبَر (محاكي) | [محاكي Android](../../qualification/android-emulator.md) | صورة التلفاز API 34 (`fahis-tv-34`)؛ شُغّل في 2026-12-03 ولم يُعَد على الالتزام الأخير ([Android TV](android-tv.md)) |
| Android TV (فعلي) | كل الواجهات | غير مُختبَر على العتاد الفعلي | لا يوجد | يتطلب الاختبار على تلفاز Android TV فعلي |
| iOS (محاكي) | أصلي | مُختبَر (محاكي) | [محاكي Apple](../../qualification/apple-simulator.md) | `fahis run` وإعادة التشغيل وجلسات MCP على محاكيات `fahis-*` (macOS فقط)؛ جهّزها مرة واحدة بـ `fahis doctor --fix --platform ios` ([إعداد Apple](apple-setup.md)) |
| iOS (iPhone فعلي، سحابة TestingBot) | أصلي | مُختبَر على أجهزة TestingBot الفعلية | [أجهزة TestingBot الفعلية](../../qualification/testingbot-real-devices.md) | iPhone 16 بنظام iOS 26.5 عبر أهداف `testingbot` بملف `.ipa` غير موقَّع ([TestingBot](testingbot.md))؛ الطرازات والإصدارات الأخرى غير مُختبَرة |
| iOS (iPhone فعلي، USB محلي) | كل الواجهات | غير مُختبَر على العتاد الفعلي | لا يوجد | يتطلب التوقيع و`iproxy` واختبارات الجهاز الفعلي؛ أدلة TestingBot لا تشمل أجهزة iPhone الموصولة محلياً عبر USB |
| tvOS (محاكي) | أصلي، التركيز والمفاتيح | مُختبَر (محاكي) | [محاكي Apple](../../qualification/apple-simulator.md) | على مستوى المشغّل: لم يُربط `fahis run` وMCP بأهداف tvOS بعد؛ نجح التركيز وSELECT وBACK على محاكي tvOS 27.2 |
| tvOS (Apple TV فعلي) | كل الواجهات | غير مُختبَر على العتاد الفعلي | لا يوجد | يتطلب مسار شبكة تطوير مُختبَر واختبارات العتاد |
| Samsung Tizen (متصفح / منفذ DevTools) | تطبيق ويب عبر `fahis run` وMCP | مُختبَر (Chrome بلا واجهة) | [متصفح Tizen، Chrome بلا واجهة](../../qualification/tizen-browser-headless.md)، [متصفح Tizen، Chromium 63](../../qualification/tizen-browser-chromium63.md)، [حد زمن الاستجابة، Chrome 159 وChromium 63](../../qualification/tv-speed.md)، [الكونسول في تقرير تشغيل فاشل، Chrome 159 وChromium 63](../../qualification/tv-evidence.md) | هدف `tizen` يحدد `devtools` (منفذ DevTools محلي) يُشغَّل عبر الملف التنفيذي `fahis` على `examples/demo-web`: Chrome 159 بلا واجهة على macOS arm64، وChromium 63.0.3239.0 (Linux x86_64 داخل حاوية) فحصًا للمحرك القديم. لم يُشغَّل أي تلفاز؛ واجهات Samsung البرمجية للتلفاز (`tizen.*` و`webapis.*`) غير موجودة في المتصفح ([توافق التلفاز](tv-compatibility.md)) |
| Samsung Tizen (تلفاز فعلي) | كل الواجهات | غير مُختبَر على العتاد الفعلي | لا يوجد | مسار `sdb` غير مربوط بعد: يرفض `fahis run` وMCP أهداف التلفاز التي تحدد `device` (`UNSUPPORTED_CAPABILITY`)؛ Tizen Studio CLI مثبّت على المضيف؛ لم يُجرَّب على تلفاز |
| LG webOS | مشغّل تطبيقات الويب | غير مدعوم | [ويب التلفاز بلا واجهة](../../qualification/tv-web-headless.md) | الأتمتة مرفوضة حتى يقتصر نفق المفتّش على الحلقة المحلية |
| LG webOS (تلفاز فعلي) | كل الواجهات | غير مُختبَر على العتاد الفعلي | لا يوجد | `@webos-tools/cli` مثبّت على المضيف؛ لم يُجرَّب على تلفاز |
| مضيف العامل: macOS | محاكي Android عبر `fahis worker serve` | مُختبَر (محاكي) | [العمّال](../../qualification/workers.md) | انظر [العمّال عن بُعد](workers.md)؛ محاكيات Apple غير متاحة عبر العامل بعد |
| مضيف العامل: Linux | `fahis worker serve` | لم يُقَس | لا يوجد | موثّق كمضيف؛ لم يُشغَّل عامل على Linux |
| مضيف العامل: Windows | `fahis worker serve` | غير مدعوم | لا يوجد | العامل مضيف macOS أو Linux |
| متحكّم العامل: macOS وLinux وWindows | `fahis run --target` إلى عامل | مُختبَر (محاكي) | [العمّال](../../qualification/workers.md) | Linux داخل حاوية وWindows في آلة افتراضية ARM64 |
| العامل (أي مضيف) | أجهزة فعلية | غير مُختبَر على العتاد الفعلي | لا يوجد | يتطلب مجموعة اختبارات العتاد الفعلي، كما في الأجهزة المحلية |
