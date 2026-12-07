---
topic: troubleshooting
title: استكشاف الأخطاء وإصلاحها
---

# استكشاف الأخطاء وإصلاحها

ابدأ كل تشخيص بالأمر `fahis doctor --platform android` لفحص متطلبات المضيف وحالة `adb` وسلامة ملف القفل.

## ظهور جهاز `adb` بحالة `unauthorized`

1. افتح شاشة الجهاز أو المحاكي واقبل مطالبة تفويض تصحيح USB.
2. إذا لم تظهر المطالبة، نفّذ `adb kill-server && adb start-server` ثم أعد الاتصال.
3. تأكد من التفويض عبر `adb devices` ثم `fahis devices --platform android`.

## `device … is no longer connected`

تعني `device emulator-5554 is no longer connected (the emulator may have closed or crashed)` أن المحاكي أو الهاتف الذي كانت الجلسة تستخدمه اختفى. شغّله من جديد (`fahis device start AVD --platform android`؛ وللهاتف أعد توصيله)، ثم ابدأ جلسة جديدة أو شغّل من جديد. وجلسة MCP على ذلك الجهاز ينهيها فاحِص؛ فافتح جديدة. والهدف ذو `avd` يجد المحاكي المُعاد تشغيله حتى لو تغيّر رقمه التسلسلي؛ أما الهدف ذو `device` فيجب أن يسمّي الرقم الجديد.

## فشل تسريع عتاد المحاكي

لا يعطّل فاحِص تسريع العتاد بصمت أبداً.

- **Linux:** تأكد من وجود `/dev/kvm` ومن انتماء المستخدم إلى مجموعة `kvm` (`ls -l /dev/kvm`)، وتفعيل المحاكاة الافتراضية (VT-x / AMD-V) في BIOS/UEFI.
- **Windows:** فعّل Windows Hypervisor Platform (WHPX) أو Android Emulator Hypervisor Driver (AEHD) في ميزات Windows، وتأكد من تفعيل المحاكاة الافتراضية في BIOS/UEFI.
- **macOS:** تأكد من استخدام صورة محاكٍ مطابقة لمعمارية المضيف (`arm64` على Apple Silicon، و`x86_64` على Intel).

## فشل تثبيت خادم UIA2

يثبّت فاحِص ملفات APK المقفلة لخادم `appium-uiautomator2-server` و`androidTest` على الجهاز المستهدف. إذا فشل التثبيت:

- تحقق من المساحة التخزينية المتاحة على المحاكي أو الجهاز.
- إذا كان على الجهاز إصدار آخر من المساعد (أحدث أو أقدم، أو موقّع بمفتاح آخر، كأن يتركه Appium) يستبدله فاحِص بنفسه: يزيل تثبيت `io.appium.uiautomator2.server` و`io.appium.uiautomator2.server.test`، ويثبّت الإصدار المثبَّت في القفل، ويطبع `fahis run` السطر `setup warning: replaced the automation helper …` (ويُكتب أيضاً في `run.json` ضمن `warnings` للمحاولة). لا تُزل الحزمتين يدوياً إلا إذا فشلت تلك الإزالة، ثم أعد المحاولة. أما المساعد المضمَّن في صورة نظام الجهاز فلا يمكن إزالته: استخدم جهازاً أو صورة نظام أخرى.
- تحقق من مطابقة ملفات APK المخزّنة مؤقتاً في `$FAHIS_HOME/cache/uia2/` لملف `drivers.lock.json` (شغّل `fahis doctor --platform android`).

## قائمة التحرير على iOS لا تُفتح

استخدم `long_press` على الحقل. النقرة الثانية `tap` لا تفتح قائمة التحرير إلا إذا وقعت على المؤشر، وفاحِص ينقر مركز العنصر.

## التشغيل من Windows أو Linux عبر خادم `adb` مشترك

عند تشغيل فاحِص داخل حاوية Linux أو آلة Windows افتراضية مقابل محاكٍ يعمل على مضيف macOS:

1. على المضيف، تأكد من تشغيل `adb` بالخيار `-a` (`adb -a nodaemon server`) وإلا فلن يستمع إلا على `127.0.0.1`.
2. داخل الحاوية أو الآلة الافتراضية، تحقق من ضبط `ADB_SERVER_SOCKET` (`tcp:host.docker.internal:5037` في Docker، أو `tcp:<host-gateway-ip>:5037` في الآلة الافتراضية).
3. تأكد من سماح جدار الحماية على المضيف بالاتصال على المنفذ TCP `5037` من الشبكة الافتراضية للحاوية أو الآلة.
4. تحقق عبر `fahis devices --platform android`.

## iOS: عناصر قليلة أو حاويات فقط (`sparse_tree`)

قبل هذا الإصدار كان WebDriverAgent يقطع الشجرة عند العمق 50. فقد تظهر شاشات React Native وExpo، والمنتقي الذي يفتح فوقها، بحاويات قليلة فقط. حدّث فاحِص: فهو يضبط العمق الآن على 62. وما كان أعمق من 62 لا يستطيع XCTest قراءته. امنح العنصر معرّف إمكانية وصول في موضع أعلى من شجرة عرض التطبيق.
