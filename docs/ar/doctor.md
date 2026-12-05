---
topic: doctor
title: أداة التشخيص Doctor
---

# أداة التشخيص Doctor

يفحص الأمر `fahis doctor` بيئة الجهاز المضيف وملف التكوين ومتطلبات المنصات، ويقدم نتائج عملية قابلة للتنفيذ.

## سلوك القراءة فقط

بدون `--fix` يعمل `fahis doctor` في وضع القراءة فقط بصرامة:

- **لا** يثبّت حزم SDK أو ملفات APK.
- **لا** يشغّل أدوات UIA2 ولا يفعّل محرّك IME ولا يقلع المحاكيات.
- قد تستدعي الاستعلامات أدوات المضيف مثل `adb`، والتي قد تشغّل خدمة `adb` المحلية الخاصة بها؛ وهذا يختلف عن تعديل حالة أي جهاز.

التثبيت التلقائي عبر `fahis doctor --fix` (مثبّت Android SDK بلغة Go مع القبول الصريح للتراخيص عبر `--accept-license ID=SHA256`) موصوف في [doctor --fix وتراخيص SDK](doctor-licenses.md).

## ما يفحصه Doctor

- على macOS: هل يحمل الملف الثنائي fahis علامة الحجر الخاصة بالتنزيل (`host.gatekeeper`؛ راجع [التثبيت](installation.md)).
- نظام التشغيل والمعمارية والذاكرة RAM وعدد أنوية المعالج والمساحة المتاحة على القرص.
- أذونات مجلدات الذاكرة المؤقتة والتكوين.
- سلامة البناء وملف `drivers.lock.json`.
- اكتشاف Android SDK وإصدار `adb` وحالة التفويض وإقلاع الجهاز.
- الملف الثنائي للمحاكي، وأجهزة AVD، وصور النظام، وتسريع العتاد.
- إصدار وتوقيع ملفات APK لخادم UIA2.
- توفر محرّك فاحِص لإدخال Unicode وحالة الاسترداد.
- تعارضات المنافذ وملكية العمليات.
- الفحوصات لميزات غير مستعملة هنا (Xcode و`iproxy` وأدوات Tizen/webOS وTLS/سياسات العامل البعيد) تعيد الحالة `not_applicable`؛ وعند عدم تهيئة عامل بعيد يقول فحص العامل إنه لا شيء يُفحص.

## مضيفات بلا محاكي Android

لا يعمل محاكي Android على كل حاسوب؛ فمثلاً لا يوجد بناء للمحاكي على Windows على معالج ARM. هناك لا يوجّهك `fahis doctor` إلى `--fix` (الذي سيفشل): يقول فحص محاكي Android فيه `The Android emulator does not run on this computer (windows/arm64). Connect an Android phone with USB debugging on, or test on a Mac or a Windows or Linux x64 PC.`، ويرفض `fahis doctor --fix` بالرسالة نفسها قبل أن ينزّل شيئاً. استخدم هاتفاً: فعّل تصحيح USB ووصّله واقبل المطالبة على الهاتف وتحقق بـ `fahis devices --platform android` وأضف التطبيق بـ `fahis target add NAME --apk FILE --device SERIAL`.

## حقول النتائج والحالات

مع الخيار `--json`، يعيد كل فحص كائناً يحتوي على الحقول:

`id`, `status`, `summary`, `evidence`, `fix`, `automatic`, `estimatedDownloadBytes`.

الحالات الممكنة:

| الحالة | المعنى |
|---|---|
| `pass` | المتطلب مستوفى. |
| `warn` | ملاحظة غير مانعة؛ لا تفشل `doctor` ما لم يكن التوافق المطلوب مجهولاً. |
| `fail` | متطلب مفقود أو معطّل؛ راجع حقل `fix` لخطوات المعالجة. |
| `not_applicable` | الفحص لا ينطبق على نظام التشغيل الحالي أو المنصة المحددة أو المرحلة الحالية. |

## مثال

```sh
fahis doctor --platform android
fahis doctor --platform android --json
```
