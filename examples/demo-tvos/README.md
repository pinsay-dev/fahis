# عرض فاحص لتلفاز Apple (demo-tvos)

تطبيق tvOS صغير بواجهة SwiftUI يُستخدم نموذج اختبار لفاحص على Apple TV: حركة التركيز بأزرار الاتجاهات في جهاز التحكم،
وزر الاختيار (SELECT)، وزر القائمة/الرجوع (MENU/BACK)، وتبديل بين العربية والإنجليزية مع اتجاه من اليمين إلى
اليسار، وحقل نص لاختبار الإدخال بحروف يونيكود. لا يستخدم أي اعتماديات (لا SwiftPM ولا CocoaPods) ولا يحمّل شيئا من الشبكة.

**الحالة: مُختبَر للتركيز والاختيار والرجوع.** مرّت جولة عبر WebDriverAgent على محاكي tvOS 27.2 في حركة التركيز وSELECT وBACK (2026-12-03). الإدخال النصي بحروف يونيكود على tvOS غير مُختبَر.

## عقد المعرّفات

يقرأ WebDriverAgent هذه المعرّفات (accessibility identifiers). أبقها كما هي تماما.

| المعرّف | العنصر | السلوك |
|---|---|---|
| `home-title` | نص | «فاحص تلفاز» (عربي) / «Fahis TV» (إنجليزي) |
| `lang-toggle` | زر | يبدّل بين العربية والإنجليزية؛ العربية الافتراضية وتضبط الاتجاه من اليمين إلى اليسار |
| `card-1` ... `card-6` | أزرار قابلة للتركيز | شبكة 3×2، التركيز الافتراضي على `card-1`؛ النصوص «بطاقة N» / «Card N» |
| `selected-label` | نص | «المختار: لا شيء» / «Selected: none»، ثم «المختار: بطاقة N» / «Selected: Card N» بعد SELECT على البطاقة N |
| `search-field` | حقل نص | النص البديل «ابحث» / «Search» |
| `back-count` | نص | «رجوع: N» / «Back: N»، يزيد عند MENU/BACK على الواجهة الجذرية ما دام N < 3؛ عند N >= 3 يعمل الزر بسلوكه الافتراضي (الخروج من التطبيق) |

النصوص في جدول بلغتين داخل `DemoTVOS/Strings.swift`.

## البناء

من جذر المستودع (يلزم Xcode مع منصة محاكي tvOS):

```sh
xcodebuild -project examples/demo-tvos/DemoTVOS.xcodeproj -scheme DemoTVOS \
  -destination 'generic/platform=tvOS Simulator' -derivedDataPath /tmp/fahis-demotvos-dd build
```

الهدف: tvOS 18.0 وSwift 6 ومعرّف الحزمة `dev.pinsay.fahis.demotvos`. التوقيع معطّل (للمحاكي فقط).
