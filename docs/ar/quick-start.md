---
topic: quick-start
title: البداية السريعة
---

# البداية السريعة

يمرّ هذا الدليل على سير العمل كاملاً مع فاحِص (Fahis) على Android: فحص البيئة، وتشغيل محاكٍ، وتثبيت تطبيق وتشغيله، واستكشافه مع وكيل ذكاء اصطناعي عبر MCP، وحفظ اختبار، وإعادة تشغيله.

> **الحالة:** هذه الأوامر متاحة في فاحِص 0.1.0 (راجع [التثبيت](installation.md)).

## مع وكيل ذكاء اصطناعي

أقصر طريق حين يؤدي وكيل ذكاء اصطناعي (Claude Code أو Cursor أو Copilot) العمل عنك:

1. ثبّت: `npm i -g @pinsay/fahis`، أو داخل مشروع `npm i -D @pinsay/fahis` ثم شغّل `npx fahis` بدل `fahis`.
2. افحص الحاسوب بالأمر `fahis doctor`. وإن كان Android SDK غير موجود فإن `fahis doctor --fix` يثبّت نسخة مُدارة؛ يطبع خطة، ويكتب نص كل ترخيص في ملف تستطيع قراءته قبل أن تقبل (راجع [doctor --fix وتراخيص SDK](doctor-licenses.md)).
3. في مجلد مشروعك شغّل `fahis init`. يكتب `fahis.config.json`؛ ولـ Claude Code الملفات `CLAUDE.md` و`.mcp.json` و`.claude/skills/`؛ ولـ Cursor الملفان `.cursor/mcp.json` و`.cursor/rules/fahis.mdc`؛ ولـ Copilot الملفان `.vscode/mcp.json` و`.github/copilot-instructions.md`. يكتب `--agents claude` لوكيل واحد؛ ويكتب `--agents=` الملف `fahis.config.json` وحده. وافق على خادم MCP المسمّى `fahis` حين يطلب وكيلك ذلك.
4. أضف تطبيقك: `fahis target add <name> --apk <file> --avd <avd-name>` (راجع [مرجع سطر الأوامر](cli.md)). ثم شغّل المحاكي بالأمر `fahis device start <avd-name> --platform android`.
5. اطلب من الوكيل أن يستكشف التطبيق ويكتب الاختبارات. يقرأ المراجع بالأمر `fahis docs yaml-tests` (أداة MCP اسمها `get_docs`).
6. حوّل المسودات إلى اختبارات متحقَّق منها: `fahis validate --promote tests/`.
7. شغّلها: `fahis run tests/ --target <name>`. يطبع التشغيل مسار `report.html`؛ وأضف `--report json,junit,html,md` للحصول على `report.md` قصير يمكنك لصقه في رسالة (راجع [التقارير](reports.md)).

الخطوات المرقمة أدناه تؤدي الشيء نفسه يدوياً.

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

أنشئ التكوين وملفات الوكيل. يكتب `fahis init` `fahis.config.json`؛ ولـ Claude Code الملفات `CLAUDE.md` و`.mcp.json` و`.claude/skills/`؛ ولـ Cursor الملفان `.cursor/mcp.json` و`.cursor/rules/fahis.mdc`؛ ولـ Copilot الملفان `.vscode/mcp.json` و`.github/copilot-instructions.md`؛ ويربط أيضاً خادم MCP لكل وكيل يكتب له. يكتب `--agents claude` لوكيل واحد؛ ويكتب `--agents=` الملف `fahis.config.json` وحده.

```sh
fahis init --platform android
fahis target add android-dev --apk ./app-debug.apk --avd fahis-api-35
```

وافق على خادم MCP المسمّى `fahis` (`fahis mcp`) حين يطلب وكيلك ذلك. ويضيف `fahis target add` التطبيق هدفاً وإلى `allowedApps`. لا تشغّل `fahis mcp --target android-dev` بنفسك إلا لعميل لا يضبطه `fahis init`. راجع [خادم MCP](mcp.md) لإعداد العميل والأدوات وقواعد السلامة.

## 7. حفظ اختبار والتحقق منه وتشغيله

بعد الجلسة صدّرها. تكون النتيجة مسودة حتى يوجد فيها تحقق (راجع [اختبارات YAML](yaml-tests.md)):

```sh
fahis save SESSION_ID --out tests/login.fahis.yaml
fahis validate --promote tests/
fahis run tests/ --target android-dev
```

المسودة التي تجتاز التحقق تصير `status: validated` بالأمر `fahis validate --promote`؛ وراجع التأكيدات المصدَّرة أنت أولاً. يكتب `fahis run` الملفات `run.json` و`junit.xml` و`report.html` تحت `.fahis/runs/<runId>/` ويطبع مسار تقرير HTML (وكذلك `report.md` مع `--report json,junit,html,md`). استخدم الأوامر نفسها في التكامل المستمر (راجع [التكامل المستمر](ci.md)).

## الخطوات التالية

- اضبط الأهداف وإعدادات الخصوصية في [التكوين](configuration.md).
- تعرّف على صيغة [اختبارات YAML](yaml-tests.md) و[الانتظار والتحقق](waits-assertions.md).
- تعرّف على [إدخال Unicode](unicode-input.md) و[ملفات المطابقة العربية](arabic-profiles.md).
