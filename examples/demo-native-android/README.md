# Fahis Native Demo (Android)

تطبيق أندرويد أصيل مكتوب بلغة Java لاختبار أداة فاحص (Fahis) دون الاعتماد على Gradle.

## محتويات التطبيق

- شاشة تسجيل دخول باللغتين العربية والإنجليزية مع تبديل فوري للغة واتجاه الواجهة (RTL / LTR).
- حقل اسم مستخدم يعكس قيمته فورياً في عنصر نصي (`echo`) لاختبار سلامة نصوص Unicode والعربية.
- حقل كلمة مرور محمي (`password="true"`).
- رسالة خطأ تظهر عند محاولة الدخول مع حقل اسم مستخدم فارغ.
- نص مختلط عربي وإنجليزي (`رقم الطلب: ORD-2026-42`).
- مؤقت متأخر يعرض عبارة `جاهز` / `Ready` بعد 2000 مللي ثانية من النقر على زر البدء.
- شاشة قائمة طويلة (`ListActivity`) تضم 200 عنصر (`عنصر 1..200` أو `Item 1..200`).
- شاشة ويب (`WebActivity`) تعرض صفحة محلية من الأصول (`assets/webview.html`) تحتوي على حقل إدخال وصدى نصي وزر دون الحاجة إلى إذن `INTERNET`.
- `UnsafeInputActivity`: حقل `unsafe_input` لا يعطي نصه الكامل للوحة المفاتيح، لاختبار رفض الاستبدال غير الآمن.

## البناء

المتطلبات:
- Android SDK مع `build-tools/36.0.0` و `platforms/android-37.0` (يُقرأ المسار من `ANDROID_HOME` والافتراضي `$HOME/Library/Android/sdk`).
- حزمة JDK 11 أو أحدث (`javac` و `keytool`) وأداة `zip`.

أمر البناء من جذر المستودع:

```sh
sh examples/demo-native-android/build.sh
```

يطبع السكربت مسار ملف الحزمة الناتج `examples/demo-native-android/build/fahis-native-demo.apk`.

للتثبيت والتشغيل على المحاكي:

```sh
adb -s emulator-5554 install -r examples/demo-native-android/build/fahis-native-demo.apk
adb -s emulator-5554 shell am start -n dev.pinsay.fahis.demo.nativeapp/.MainActivity
```

## قائمة المعرّفات (IDs)

معرّفات أندرويد (`dev.pinsay.fahis.demo.nativeapp:id/<name>`):

| المعرّف | الشاشة | النوع | الوصف |
|---|---|---|---|
| `title` | `MainActivity` | `TextView` | العنوان ("تسجيل الدخول" / "Sign in") مع تفعيل `accessibilityHeading` |
| `lang_toggle` | `MainActivity` | `Button` | زر تبديل اللغة ("English" / "العربية") |
| `user` | `MainActivity` | `EditText` | حقل اسم المستخدم |
| `password` | `MainActivity` | `EditText` | حقل كلمة المرور (نص مخفي) |
| `login` | `MainActivity` | `Button` | زر الدخول ("دخول" / "Log in") |
| `echo` | `MainActivity` | `TextView` | يعرض نص حقل `user` لحظياً عند كل تغيير |
| `error` | `MainActivity` | `TextView` | يعرض رسالة الخطأ عند الدخول باسم مستخدم فارغ |
| `mixed` | `MainActivity` | `TextView` | النص المختلط (`رقم الطلب: ORD-2026-42`) |
| `delay_start` | `MainActivity` | `Button` | زر بدء التأخير (2000 مللي ثانية) |
| `delayed` | `MainActivity` | `TextView` | يعرض "انتظار" / "Waiting" بعد `delay_start`، ثم "جاهز" / "Ready" بعد 2000 مللي ثانية |
| `launch_args` | `MainActivity` | `TextView` | إضافات التشغيل `fahis_text` و`fahis_count` و`fahis_big` و`fahis.flag` و`fahis_token` (تظهر فقط عند التشغيل بإحداها؛ والرمز السري يظهر فقط كـ `set` أو `none`) |
| `open_list` | `MainActivity` | `Button` | يفتح شاشة القائمة (`ListActivity`) |
| `open_web` | `MainActivity` | `Button` | يفتح شاشة الويب (`WebActivity`) |
| `items` | `ListActivity` | `ListView` | قائمة من 200 صف |
| `web` | `WebActivity` | `WebView` | عارض الويب المحلي |

معرّفات عناصر HTML داخل `assets/webview.html`:

| المعرّف | العنصر | الوصف |
|---|---|---|
| `web_input` | `<input>` | حقل إدخال نصي بوسم `aria-label="حقل الويب"` |
| `web_echo` | `<p>` | يعكس قيمة `web_input` فورياً مع `aria-live="polite"` |
| `web_button` | `<button>` | زر "إرسال" |
