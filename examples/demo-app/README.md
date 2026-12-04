# التطبيق التجريبي لفاحص (Flutter)

تطبيق Flutter تجريبي حتمي (deterministic) مصمم لقياس واختبار فاحص، مع معرّفات دلالية ثابتة (`Semantics.identifier`) على كل عنصر تفاعلي أو قابل للتحقق. تُحوِّل Flutter هذه المعرّفات إلى `resource-id` على أندرويد وإلى `accessibilityIdentifier` على iOS.

معرّف الحزمة: `dev.pinsay.fahis.demo`

## الشاشات

1. **الرئيسية (Home):** تعرض العنوان، زر تبديل اللغة (العربية افتراضيًا مع RTL، أو الإنجليزية مع LTR)، وأزرار التنقل إلى بقية الشاشات.
2. **تسجيل الدخول (Login):** نموذج يحتوي على اسم المستخدم وكلمة المرور وزر الإرسال ورسالة تحقق عند ترك اسم المستخدم فارغًا، ثم العودة للرئيسية بعد النجاح.
3. **القائمة الطويلة (Long List):** قائمة `ListView.builder` من 500 عنصر.
4. **الاستجابة المؤجلة (Delayed):** زر بدء يُغيّر الحالة إلى "جاهز" / "Ready" بعد ثانيتين.
5. **النصوص والترميز (Unicode):** حقل نصي مع مرآة مطابقة للنص، ونص مختلط عربي/إنجليزي، ونص ثنائي الاتجاه يحتوي على الحرف `U+200F`.
6. **البطاقات (Cards / DPAD):** 6 بطاقات قابلة للتركيز باستخدام `FocusableActionDetector` وإطار تركيز واضح ونص يعرض آخر بطاقة مختارة.
7. **الإعدادات (Settings):** تبديل معرّفات تسجيل الدخول لاختبار المعالج التلقائي (healer)، تفعيل خلل RTL مقصود في شاشة تسجيل الدخول، وزر إعادة تعيين الحالة.

## جدول المعرّفات الدلالية

| الشاشة | المعرّف (`Semantics.identifier`) | الوصف |
|---|---|---|
| Home | `home-root` | جسم شاشة الرئيسية |
| Home | `home-title` | عنوان الرئيسية (`header: true`)، يعرض "مرحبًا"/"Welcome" بعد الدخول |
| Home | `lang-toggle` | تبديل اللغة بين العربية والإنجليزية |
| Home | `nav-login` | الانتقال إلى شاشة تسجيل الدخول |
| Home | `nav-list` | الانتقال إلى شاشة القائمة الطويلة |
| Home | `nav-delayed` | الانتقال إلى شاشة الاستجابة المؤجلة |
| Home | `nav-unicode` | الانتقال إلى شاشة النصوص والترميز |
| Home | `nav-cards` | الانتقال إلى شاشة البطاقات |
| Home | `nav-settings` | الانتقال إلى شاشة الإعدادات |
| Login | `login-form` | حاوية نموذج تسجيل الدخول |
| Login | `user-name` | حقل اسم المستخدم (يتغير إلى `username-field` عند تفعيل `toggle-ids`) |
| Login | `password` | حقل كلمة المرور (`obscureText: true`) |
| Login | `login-submit` | زر تسجيل الدخول (يتغير إلى `submit-login` عند تفعيل `toggle-ids`) |
| Login | `login-error` | رسالة الخطأ ("اسم المستخدم مطلوب"/"User name is required") |
| Long List | `long-list` | قائمة 500 عنصر |
| Long List | `item-<n>` | عنصر القائمة رقم `n` (`1..500`) |
| Delayed | `delay-start` | زر بدء المؤقت (ثانيتان) |
| Delayed | `delay-status` | حالة الاستجابة ("جاهز"/"Ready" بعد ثانيتين) |
| Unicode | `unicode-input` | حقل إدخال النص |
| Unicode | `unicode-echo` | نص يطابق محتوى `unicode-input` تمامًا |
| Unicode | `mixed-text` | نص مختلط: `رقم الطلب: ORD-2026-42` |
| Unicode | `bidi-text` | نص يحتوي حرفيًا على `U+200F` مع "مرحبا" |
| Cards | `card-1` .. `card-6` | ست بطاقات قابلة للتركيز والتحديد |
| Cards | `card-selected` | يعرض معرّف آخر بطاقة مختارة |
| Settings | `toggle-ids` | تبديل معرّفات `user-name` و`login-submit` |
| Settings | `toggle-rtl-defect` | فرض `TextDirection.ltr` على نموذج الدخول أثناء اللغة العربية |
| Settings | `reset-data` | إعادة تعيين جميع حالات التطبيق |
| كل الشاشات الفرعية | `back` | زر الرجوع إلى الشاشة الرئيسية |

## البناء والتشغيل والاختبار

```bash
cd examples/demo-app
flutter analyze
flutter test
flutter build apk --debug
adb -s <device-id> install -r build/app/outputs/flutter-apk/app-debug.apk
adb -s <device-id> shell am start -n dev.pinsay.fahis.demo/.MainActivity
```

النسخة الإنجليزية: [README.en.md](README.en.md)
