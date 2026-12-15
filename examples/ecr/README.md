# أمثلة Explore-Compile-Replay

يحتوي هذا المجلد على أثر [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) (اختصاره ECR)
مكتوب يدويًا لتطبيقَي فاحص الأصيلين التجريبيين، وقيمة معاملاته للاختبار، وإعداد فاحص يسمح به. تشرح صفحة
[إعادة تشغيل آثار Explore-Compile-Replay](../../docs/ar/ecr-replay.md) الصيغة والأوامر.

| الملف | ما هو |
|---|---|
| `traces/native-login-ar.trace.json` | أثر `ecr.trace/0`: تسجّل ليلى الدخول باسم عربي من اليمين إلى اليسار. |
| `traces/native-login-ar.params.json` | قيمة الاختبار للمعامل السري `PASSWORD`. بيانات اختبار عامة: التطبيق يقبل أي كلمة مرور غير فارغة. |
| `fahis.config.json` | إعداد فاحص بهدفين: `android` (`emulator-5580`) و`ios` (استبدل `SIMULATOR-UUID` بمعرّف محاكي `fahis-*`). |
| `EVIDENCE.md` | التشغيل الحي لهذه الآثار على المحاكي (يُكتب بعد التشغيل الحي). |

## الأثر

يعمل `native-login-ar` على المنصتين (لا يحدد `context.platform`) مع التطبيقين التوأمين
[`demo-native-android`](../demo-native-android/README.md) و[`demo-native-ios`](../demo-native-ios/README.md):

1. `open`: فتح `dev.pinsay.fahis.demo.nativeapp` بحالة نظيفة، ويظهر العنوان العربي `تسجيل الدخول`.
2. `user-field` و`user`: النقر على الحقل `user` وكتابة `مستخدم تجريبي`؛ يعكسه النص `echo`.
3. `password-field` و`password`: النقر على الحقل `password` وكتابة المعامل السري `PASSWORD`؛ ثم `keyboard` يغلق لوحة المفاتيح.
4. `login`: النقر على الزر `login`.

تُوجد الحقول والأزرار بالمعرّف (`user` و`password` و`login`)، وتستخدم الفحوص نصًا عربيًا. للتطبيقين المعرّفات والنصوص
العربية نفسها، فيكفي أثر واحد لهما. معرّف تطبيق iOS يُعطى عند التحويل أو الإعادة (`--app-ios`).

لا يُظهر التطبيقان شيئًا جديدًا بعد الدخول باسم مستخدم غير فارغ: نص `error` يظهر فقط حين يكون الاسم فارغًا. لذلك
نقطة الفحص الأخيرة `no-error` من نوع `notVisible` على رسالة الاسم الفارغ `اسم المستخدم مطلوب`.

## الأوامر الثلاثة

شغّلها من هذا المجلد. الأول يحوّل الأثر إلى اختبار فاحص، والآخران يعيدان تشغيله:

```sh
fahis ecr compile traces/native-login-ar.trace.json --out compiled --app-ios dev.pinsay.fahis.demo.nativeios
fahis ecr replay traces/native-login-ar.trace.json --params traces/native-login-ar.params.json --target android
fahis ecr replay traces/native-login-ar.trace.json --params traces/native-login-ar.params.json --target ios --app-ios dev.pinsay.fahis.demo.nativeios
```

يُكتشف `fahis.config.json` في هذا المجلد تلقائيًا. ابنِ التطبيقين وثبّتهما أولًا (انظر README كل منهما). يأتي السر من ملف المعاملات،
أو من متغير البيئة `ECR_PARAM_PASSWORD` الذي يتقدّم عليه. ولا يمرّره فاحص إلى التطبيق إلا عبر هذا المتغير (المذكور في
`allowedSecretEnv`)، ولا يحتوي الاختبار المترجم ولا خريطته على القيمة.

## آثار Tiny Todo من mobile-agent-testers

يضم [mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers) آثار ECR لتطبيقه Tiny Todo في
[`traces/demo-app/malik/`](https://github.com/pierridotite/mobile-agent-testers/tree/main/traces/demo-app/malik).
التطبيق ليس في هذا المستودع: انسخ mobile-agent-testers، وابنِ `demo-app` بنفسك، وثبّته على المحاكي. ثم أعد تشغيل
أثر من نسختك من ذلك المستودع (قيم معاملاته في ملفات params الخاصة به):

```sh
fahis ecr replay <مسار الأثر> --params <params.json> --target android
```

`com.example.tinytodo` موجود أصلًا في `allowedApps` ضمن `fahis.config.json`.
