# إعادة تشغيل آثار mobile-agent-testers بفاحص

[English](README.en.md)

يتيح [mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers) لوكلاء الذكاء الاصطناعي اختبار تطبيق
جوال، ويمكنه حفظ المسار الذي سلكه الوكيل في صورة أثر
[Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) (اختصاره ECR). يأخذ هذا المثال الأثرين
اللذين يحتفظ بهما لتطبيقه التجريبي Tiny Todo، ويحوّلهما بالأمر `fahis ecr compile`، ثم يعيد تشغيلهما على محاكي Android
بالأمر `fahis ecr replay`. ولا يُستخدم أي نموذج.

هذا المثال جزء من فاحص، ولا صلة له بمشروع mobile-agent-testers ولا يحظى بتأييد منه. ولا يُنسخ هنا شيء من
mobile-agent-testers: تنسخه أنت بنفسك، ويجلبه ملف workflow، عند الإيداع
[`9c921cb`](https://github.com/pierridotite/mobile-agent-testers/tree/9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac). وهو
متاح برخصة [MIT](https://github.com/pierridotite/mobile-agent-testers/blob/9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac/LICENSE)،
Copyright (c) 2026 Pierre Raffalli.

| الملف | ما هو |
|---|---|
| `replay.sh` | يثبّت التطبيق، ويحوّل الأثرين ويعيد تشغيلهما، ويتحقق من كل نتيجة. |
| `fahis.config.json` | إعداد فاحص: الهدف `android` (`emulator-5554`) والتطبيق المسموح والمعامل السري. |
| [`example-mobile-agent-testers.yml`](../../.github/workflows/example-mobile-agent-testers.yml) | الخطوات نفسها على GitHub Actions. |

## التشغيل محليًا

تحتاج إلى Node.js 20 وJava 17 وAndroid SDK (مع ضبط `ANDROID_HOME` ووجود `adb` في `PATH`) ومحاكي Android يعمل. استخدم
فاحص 0.1.11 أو أحدث: فالإصدارات الأقدم لا تستطيع دائمًا كتابة كلمة المرور
([إدخال Unicode](../../docs/ar/unicode-input.md)).

```sh
npm install -g @pinsay/fahis

git clone https://github.com/pierridotite/mobile-agent-testers
git -C mobile-agent-testers checkout 9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac
(cd mobile-agent-testers/demo-app && npm ci && npx expo prebuild -p android --no-install && cd android && ./gradlew assembleRelease)

git clone https://github.com/pinsay-dev/fahis
sh fahis/examples/mobile-agent-testers/replay.sh mobile-agent-testers \
  mobile-agent-testers/demo-app/android/app/build/outputs/apk/release/app-release.apk
```

إذا أظهر `adb devices` اسمًا غير `emulator-5554` فغيّر `device` في `fahis.config.json`.

## ما ينبغي أن تراه

| الأثر | النتيجة | السبب |
|---|---|---|
| `tiny-todo-first-task` | `pass` | تنشئ Anna حسابًا وتضيف مهمة، وتنجح كل الفحوص. |
| `tiny-todo-one-tasks` | `bug` | يعرض التطبيق "1 tasks" (الخطأ 8 في [قائمة أخطائه المتعمدة](https://github.com/pierridotite/mobile-agent-testers/blob/9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac/demo-app/BUGS.md)). سجّل الأثر هذا الفشل، وتجده إعادة التشغيل مرة أخرى. |

ينتهي `replay.sh` برمز الخروج 0 فقط حين تكون النتيجتان كما في الجدول. تجد الاختبارات المحوّلة في `.fahis/compiled`،
والتشغيلات في `.fahis/runs`.

## على GitHub Actions

في ملف workflow مهمتان: تبني `app` تطبيق Tiny Todo، وتبدأ `replay` على جهاز جديد فتثبّت فاحص من npm وتشغّل محاكيًا ثم
`replay.sh`. تجد تشغيلاته
[هنا](https://github.com/pinsay-dev/fahis/actions/workflows/example-mobile-agent-testers.yml). ولتشغيله في نسختك (fork):

```sh
gh workflow run example-mobile-agent-testers.yml -f fahis_version=0.1.11
```

## استخدام آثارك

ضع معرّف تطبيقك في `allowedApps` وفي `app` داخل الهدف، واذكر كل معامل سري في `allowedSecretEnv` بالصيغة
`ECR_PARAM_<NAME>`، ثم أعد التشغيل:

```sh
fahis ecr replay my.trace.json --config fahis/examples/mobile-agent-testers/fahis.config.json \
  --platform android --target android --params my.params.json
```

يُرفض الأثر الذي لا يحتوي على أي فحص: فالمسار الخام للوكيل يحتاج أولًا إلى فحص واحد على الأقل. تسرد صفحة
[إعادة تشغيل آثار Explore-Compile-Replay](../../docs/ar/ecr-replay.md) ما تتحول إليه كل خطوة وما يُرفض.

## الحدود

- **Android فقط.** سُجّل الأثران لنظام Android. وعلى محاكي iOS لا يتجاوزان `Continue`: تغطي لوحة المفاتيح الزر وليس فيها
  مفتاح Done أو إخفاء، ولا يضغط فاحص مفتاح Return لأنه قد يرسل النموذج ([صفحة ECR](../../docs/ar/ecr-replay.md)).
- تطبيق تجريبي واحد وأثران ونوع محاكٍ واحد (Android 14، API 34) على GitHub Actions. وقد تختلف النتائج مع تطبيقات وآثار
  أخرى.
- لا يقيس هذا المثال السرعة. الأزمنة في [`bench/ecr-demo-app`](../../bench/ecr-demo-app/README.md) تأتي من workflow منفصل
  يبني فاحص من المصدر، لا من إصدار npm المستخدم هنا.
