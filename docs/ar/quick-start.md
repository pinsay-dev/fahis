---
topic: quick-start
title: البداية السريعة
---

# البداية السريعة

يمرّ هذا الدليل على سير العمل كاملاً مع فاحِص (Fahis) على Android: فحص البيئة، وتشغيل محاكٍ، وتثبيت تطبيق وتشغيله، واستكشافه مع وكيل ذكاء اصطناعي عبر MCP، وحفظ اختبار، وإعادة تشغيله.

> **الحالة:** هذه الأوامر منفّذة على فرع الدمج. لم يُنشر أي إصدار بعد، فابنِ `fahis` من المصدر حتى أول إصدار (راجع [التثبيت](installation.md)).

## المتطلبات المسبقة

- تثبيت `fahis` (راجع [التثبيت](installation.md)).
- توفر أداة `adb` وجهاز افتراضي Android Virtual Device (AVD) (راجع [إعداد Android](android-setup.md)).
- وجود ملف `fahis.config.json` في مشروعك يحدد الهدف وقائمة `allowedApps` (راجع [التكوين](configuration.md)).

## 1. فحص البيئة

شغّل أمر التشخيص (للقراءة فقط):

```sh
fahis doctor --platform android
```

راجع أي عنصر حالته `fail` واتبع تعليمات `fix` قبل المتابعة. وإن لم يكن لديك Android SDK فيمكن لـ `fahis doctor --fix` تثبيت واحد مُدار بعد أن تراجع خطته وتقبل التراخيص (راجع [doctor --fix وتراخيص SDK](doctor-licenses.md)).

## 2. عرض الأجهزة المتاحة

```sh
fahis devices --platform android
```

يعرض هذا الأمر أجهزة Android المتصلة وأجهزة AVD المتوفرة.

## 3. تشغيل محاكي Android

شغّل جهاز AVD محدداً في الوضع بلا واجهة (أضف `--headed` لإظهار نافذة المحاكي):

```sh
fahis device start fahis-api-35 --platform android
```

## 4. تثبيت تطبيق

ثبّت ملف APK على هدف مهيّأ. يجب أن يكون معرّف الحزمة داخل بيان APK مدرجاً في `allowedApps` ضمن `fahis.config.json`:

```sh
fahis app install ./app-debug.apk --target android-dev --replace
```

## 5. تشغيل التطبيق وإيقافه

```sh
fahis app launch dev.pinsay.fahis.demo --target android-dev
```

وعند الانتهاء:

```sh
fahis app stop dev.pinsay.fahis.demo --target android-dev
fahis device stop emulator-5554
```

## 6. الاستكشاف مع وكيل ذكاء اصطناعي (MCP)

أنشئ التكوين وملفات تعليمات الوكيل، ثم وجّه وكيلك إلى `fahis mcp`:

```sh
fahis init --platform android
fahis mcp --target android-dev
```

يكتب `fahis init` الملف `fahis.config.json` وتعليمات Claude Code وCursor وCopilot؛ عدّل الهدف في `fahis.config.json` ليطابق الخطوة 4. راجع [خادم MCP](mcp.md) لإعداد العميل والأدوات وقواعد السلامة.

## 7. حفظ اختبار والتحقق منه وتشغيله

بعد الجلسة صدّرها. تكون النتيجة مسودة حتى يوجد فيها تحقق (راجع [اختبارات YAML](yaml-tests.md)):

```sh
fahis save SESSION_ID --out tests/login.fahis.yaml
fahis validate tests/
fahis run tests/ --target android-dev
```

يكتب `fahis run` الملفين `run.json` و`junit.xml` تحت `.fahis/runs/<runId>/`. استخدم الأوامر نفسها في التكامل المستمر (راجع [التكامل المستمر](ci.md)).

## الخطوات التالية

- اضبط الأهداف وإعدادات الخصوصية في [التكوين](configuration.md).
- تعرّف على صيغة [اختبارات YAML](yaml-tests.md) و[الانتظار والتحقق](waits-assertions.md).
- تعرّف على [إدخال Unicode](unicode-input.md) و[ملفات المطابقة العربية](arabic-profiles.md).
