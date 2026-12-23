<p align="center">
  <img src="https://raw.githubusercontent.com/pinsay-dev/fahis/main/docs/brand/fahis-lockup-gold.png#gh-light-mode-only" alt="فاحِص (Fahis): اختبار تطبيقات الجوال والتلفاز، بالعربية" width="320">
  <img src="https://raw.githubusercontent.com/pinsay-dev/fahis/main/docs/brand/fahis-lockup-gold-white.png#gh-dark-mode-only" alt="فاحِص (Fahis): اختبار تطبيقات الجوال والتلفاز، بالعربية" width="320">
</p>

# فاحِص (Fahis)

[English](README.en.md)

فاحِص (Fahis) إطار مفتوح المصدر لأتمتة اختبارات تطبيقات الجوال والتلفاز الذكي، عربي أولاً ومبني بلغة Go في ملف ثنائي واحد، مع دعم دقيق للنصوص العربية وإدخال Unicode والاتجاه من اليمين إلى اليسار (RTL). يستكشف وكيل الذكاء الاصطناعي التطبيق عبر MCP، وتُعاد الاختبارات التي يصدّرها بحتمية من YAML دون استدعاء أي نموذج لغوي. ويعمل مع الشيفرة المصدرية للتطبيق أو من دونها: الاختبار من الخارج لا يحتاج إلى الشيفرة ولا إلى نسخة بناء خاصة بالاختبار، ومنح الوكيل صلاحية قراءة الشيفرة يجعل كتابة الاختبارات أسرع ([القياس](https://pinsay-dev.github.io/fahis/ar/results/#round-2026-12-13-antennapod-ai-authoring)).

<p align="center">
  <a href="https://pinsay-dev.github.io/fahis/ar/"><img src="docs/media/fahis-demo.gif" width="880" alt="وكيل ذكاء اصطناعي يكتب اختبارين لفاحِص عبر MCP، والتطبيق بالإنجليزية ثم بالعربية، ثم يعيد fahis run تشغيلهما وينجحان"></a>
</p>

الحالة: فاحِص 0.1.17 هو الإصدار الحالي (ديسمبر 2026؛ 0.1.0 كان الأول). المراحل من 1 إلى 6 منفّذة؛ راجع [مصفوفة الدعم](docs/ar/support-matrix.md) لمعرفة ما اعتُمد منها.

المقارنة مع أدوات اختبار الواجهات الأخرى وأرقام القياس: https://pinsay-dev.github.io/fahis/ar/

## ما يعمل الآن

- أساس محاكي Android عبر `adb` وملفات APK المقفلة لخادم `appium-uiautomator2-server`، ومحرّك إدخال Unicode آمن (`dev.pinsay.fahis.ime`) لا يستخدم `adb shell input text`. الإصدارات بعد 0.1.9 تحتوي على لوحة المفاتيح هذه، أما 0.1.9 وما قبله فلا ([التفاصيل](docs/ar/unicode-input.md)).
- استخلاص شجرة الواجهة، والتنقيح التلقائي للبيانات الحساسة، والمحدّدات الصارمة، وملفات المطابقة العربية (`exact` و`nfc` و`ar-search` و`ar-legacy`).
- `fahis doctor` (للقراءة فقط) و`fahis doctor --fix` (مثبّت Android SDK مُدار مع قبول صريح للتراخيص)، و`fahis devices`، و`fahis device start/stop`، و`fahis app install/launch/stop`، و`fahis completion`.
- Android TV على المحاكي: تنقّل DPAD والتركيز، مع تثبيت `fahis doctor --fix --image --avd` لصورة التلفاز ([Android TV](docs/ar/android-tv.md)).
- `fahis mcp`: خادم MCP عبر stdio أو HTTP موثّق، مع الدفعات ومنع تكرار الطلبات ووضع القراءة فقط ([خادم MCP](docs/ar/mcp.md)).
- اختبارات YAML: `fahis init` و`fahis save` و`fahis validate` و`fahis run`، مع الانتظار والتحقق وإعادة المحاولة وتقارير JSON وJUnit ([اختبارات YAML](docs/ar/yaml-tests.md)، [الانتظار والتحقق](docs/ar/waits-assertions.md)، [التكامل المستمر](docs/ar/ci.md)).
- أدوات توقيع بيان الإصدار والتحقق منه (`internal/trust` و`release/signmanifest`) ومثبّت POSIX الموثّق (`scripts/install.sh`).
- المرحلة 3 (ضمن الإصدار 0.1.0): [مجدول الموارد](docs/ar/scheduling.md)، و[إصلاح المحدّدات](docs/ar/repair.md) القابل للمراجعة (`fahis heal`)، و[الخطوط الأساسية البصرية](docs/ar/baselines.md)، و[حزمة TypeScript SDK](docs/ar/typescript.md)، و[تقارير HTML دون اتصال](docs/ar/reports.md) (`fahis report --format html`)، والاحتفاظ بالملفات ([الخصوصية](docs/ar/privacy.md)).
- أجهزة Android وiPhone الحقيقية في سحابة TestingBot: تشغيل `fahis run` و`fahis mcp` على أجهزة فعلية دون SDK محلي، مع `fahis devices --testingbot` و`fahis doctor --testingbot` ([أجهزة TestingBot الحقيقية](docs/ar/testingbot.md)).
- التوثيق الثنائي اللغة (العربية والإنجليزية).

## خارطة الطريق

- حزم Homebrew (المستودع) وScoop وWinget.
- الاختبار على الأجهزة الفعلية (راجع مصفوفة الدعم).

راجع [مصفوفة الدعم](docs/ar/support-matrix.md) لحالة الاختبار حسب المرحلة.

## التثبيت

فاحِص 0.1.17 منشور على npm (`npm install -g @pinsay/fahis` أو `npx @pinsay/fahis`) وفي إصدارات GitHub Releases مع بيان موقَّع، يثبّته ويتحقق منه مثبّت POSIX (`scripts/install.sh`) أو مثبّت PowerShell (`scripts/install.ps1`). حزم Homebrew وScoop وWinget لم تُنشر بعد. راجع [دليل التثبيت](docs/ar/installation.md) لإجراءات التثبيت والتحقق الدقيقة.

## البداية السريعة

يكتب `fahis init` `fahis.config.json`؛ ولـ Claude Code الملفات `CLAUDE.md` و`.mcp.json` و`.claude/skills/`؛ ولـ Cursor الملفان `.cursor/mcp.json` و`.cursor/rules/fahis.mdc`؛ ولـ Copilot الملفان `.vscode/mcp.json` و`.github/copilot-instructions.md`. يكتب `--agents claude` لوكيل واحد؛ ويكتب `--agents=` الملف `fahis.config.json` وحده.

```sh
fahis doctor --platform android
fahis device start fahis-api-35 --platform android
fahis app install ./app-debug.apk --target android-dev --replace
fahis init --platform android
fahis mcp --target android-dev            # يتصل وكيل الذكاء الاصطناعي هنا
fahis save SESSION_ID --out tests/login.fahis.yaml
fahis validate tests/
fahis run tests/ --target android-dev
```

راجع [البداية السريعة](docs/ar/quick-start.md) للخطوات بالترتيب.

## التوثيق

- [فهرس التوثيق (العربية)](docs/ar/index.md)
- [Documentation Index (English)](docs/en/index.md)

## ادعم فاحِص

إن أفادك فاحِص، اضغط **Star** أعلى هذه الصفحة. هذه أبسط طريقة لدعمه، والنجمة تساعد غيرك على إيجاده.

<p align="center">
  <a href="https://github.com/pinsay-dev/fahis/stargazers"><img src="docs/media/fahis-star.gif" width="480" alt="اضغط Star أعلى الصفحة"></a>
</p>

تابِعنا:

- الأخبار والتحديثات على [LinkedIn](https://www.linkedin.com/in/moamen)
- الإصدارات الجديدة: **Watch** ثم **Custom** ثم **Releases** أعلى هذه الصفحة
- الموقع: https://pinsay-dev.github.io/fahis/ar/
- الأخطاء والأفكار: [Issues](https://github.com/pinsay-dev/fahis/issues)

## الرخصة

مرخّص بموجب رخصة [Apache-2.0](LICENSE).
