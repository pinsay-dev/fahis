---
topic: cli
title: مرجع سطر الأوامر CLI
---

# مرجع سطر الأوامر CLI

تبقى أسماء الحقول البرمجية وقيم التعداد ورموز الأخطاء باللغة الإنجليزية دائماً. وتُعرض المخرجات المقروءة للبشر باللغة العربية افتراضياً (`--lang ar`) مع إمكانية التبديل إلى الإنجليزية (`--lang en`).

الأوامر الموثّقة هنا هي أوامر فاحِص 0.1.0. أما الأوامر والخيارات المخطط لها لإصدارات لاحقة فتعيد تشخيصاً صريحاً `UNAVAILABLE_FEATURE` (رمز الخروج `3`).

## الخيارات العامة

| الخيار | القيمة الافتراضية |
|---|---|
| `--config PATH` | اكتشاف تلقائي |
| `--lang ar\|en` | من التكوين، وإلا `ar` |
| `--log-level error\|warn\|info\|debug` | `info` |
| `--no-color` | `false` |
| `--json` | `false` |
| `--help`, `-h` | المساعدة |
| `--version` | الإصدار |

تستخدم المدد الزمنية في سطر الأوامر صيغة Go (مثل `120s` و`2m` و`168h`). أما مدد الواجهة وYAML فتستخدم أعداداً صحيحة بالمللي ثانية. يُرفض `--json` مع وضع stdio في MCP.

## الأوامر

| الأمر | الحالة | أبرز الخيارات |
|---|---|---|
| `fahis init [DIR]` | متاح؛ يكتب `fahis.config.json`، ولكل وكيل (`--agents`، وإن كان فارغاً فالتكوين وحده) تعليماته وإدخال MCP، ولـ Claude Code المهارات ([خادم MCP](mcp.md)) | `--platform`, `--agents`, `--force` |
| `fahis docs [TOPIC]` | متاح؛ يطبع التوثيق ومهارات الوكيل (أدناه) | `--lang` (عام) |
| `fahis target add NAME` | متاح (أدناه) | `--apk`, `--app`, `--device`, `--avd`, `--devtools`, `--page`, `--focus-class`, `--init-script`, `--platform`, `--force` |
| `fahis doctor` | متاح؛ و`--fix` يثبّت Android SDK المُدار ([doctor --fix](doctor-licenses.md))؛ ومع `--platform ios` يبني WebDriverAgent ([إعداد Apple](apple-setup.md)) | `--platform`, `--device`, `--fix`, `--yes`, `--accept-license`, `--sdk-root`, `--offline`, `--image`, `--avd` (الأخيران يتطلبان `--fix`) |
| `fahis doctor --testingbot` | متاح؛ يفحص أيضاً بيانات اعتماد TestingBot ودقائق الحساب ومطابقة كل هدف TestingBot لجهاز في الكتالوج؛ للقراءة فقط ودون جلسة ([أجهزة TestingBot الحقيقية](testingbot.md#3-البدء-السريع)) | `--testingbot` (ويعمل أيضاً إذا كان في التكوين هدف TestingBot) |
| `fahis devices` | متاح | `--platform`, `--all`، و`--worker NAME` ([العمّال عن بُعد](workers.md)) |
| `fahis devices --testingbot` | متاح؛ يسرد أجهزة TestingBot الحقيقية دون SDK ودون جلسة ([أجهزة TestingBot الحقيقية](testingbot.md#3-البدء-السريع)) | `--platform android\|ios`, `--available` (الأجهزة الحرة الآن فقط), `--json` |
| `fahis device start NAME` | متاح | `--platform` (مطلوب), `--headed`, `--timeout` (`--worker`: غير متوفر في هذا الإصدار) |
| `fahis device stop ID` | متاح | `--platform`, `--force` (إيقاف محاكٍ لم يشغّله فاحِص) (`--worker`: غير متوفر في هذا الإصدار) |
| `fahis app install PATH` | متاح | `--target` (مطلوب), `--replace` |
| `fahis app launch APP_ID` | متاح | `--target` (مطلوب) |
| `fahis app stop APP_ID` | متاح | `--target` (مطلوب) |
| `fahis mcp` | متاح ([خادم MCP](mcp.md)) | `--transport`, `--listen`, `--token-file`, `--tls-cert`, `--tls-key`, `--allowed-origin`, `--target`, `--read-only` |
| `fahis save SESSION_ID` | متاح ([اختبارات YAML](yaml-tests.md))؛ و`--format typescript` يكتب ملف `.fahis.ts` ([TypeScript SDK](typescript.md)) | `--out` (مطلوب), `--name`, `--format` (`yaml` أو `typescript`), `--overwrite` |
| `fahis validate PATH...` | متاح (أدناه) | `--strict=true`, `--promote` |
| `fahis run PATH...` | متاح | `--target`, `--timeout`, `--retries`, `--report` (`json` و`junit` و`html` و`md`؛ الافتراضي `json,junit,html`), `--output`, `--allow-optional`, `--fail-fast`، و`--tag` و`--var` (أدناه)، و`--workers` ([الجدولة](scheduling.md))، و`--healing` ([إصلاح المحدّدات](repair.md))، و`--record-baselines` ([الخطوط الأساسية البصرية](baselines.md)) (`--headed`: مراحل لاحقة) |
| `fahis report RUN_ID` | متاح لـ `json` و`junit` و`html` و`md` ([التقارير](reports.md))؛ و`--open` لاحقاً | `--format` (الافتراضي `html`، أو `md` أو `json` أو `junit`)، و`--out` (مطلوب)، و`--output` |
| `fahis heal propose RUN_ID` | متاح ([إصلاح المحدّدات](repair.md)) | `--out` (مطلوب)، و`--test`، و`--output` |
| `fahis heal apply PATCH` | متاح ([إصلاح المحدّدات](repair.md)) | `--check`، و`--choose STEP=N` |
| `fahis worker serve` | متاح ([العمّال عن بُعد](workers.md)) | `--listen`, `--tls-cert` (مطلوب), `--tls-key` (مطلوب), `--client-ca` (مطلوب), `--policy` (مطلوب), `--max-sessions` |
| `fahis worker check NAME` | متاح ([العمّال عن بُعد](workers.md)) | `--timeout` |
| `fahis ecr compile TRACE...` | متاح ([أدناه](#fahis-ecr))؛ يحوّل آثار Explore-Compile-Replay إلى اختبارات فاحِص ([إعادة تشغيل آثار Explore-Compile-Replay](ecr-replay.md)) | `--out`, `--platform`, `--app-android`, `--app-ios`, `--match`, `--locale` |
| `fahis ecr replay TRACE` | متاح ([أدناه](#fahis-ecr))؛ يحوّل أثراً ويعيد تشغيله على هدف دون أي نموذج | `--target` (مطلوب), `--params`, `--out`, `--output`, `--timeout`, `--report`، وخيارات التحويل |
| `fahis cache list` | متاح ([الخصوصية](privacy.md)) | `--older-than` |
| `fahis cache prune` | متاح ([الخصوصية](privacy.md)) | `--older-than`, `--dry-run` |
| `fahis version` | متاح | `--dependencies` |
| `fahis completion SHELL` | متاح | `bash`, `zsh`, `fish`, `powershell` |

يبحث `fahis validate` و`fahis run` بشكل تكراري في المجلدات الممرَّرة عن `*.fahis.yaml` و`*.fahis.yml`. أما ملفات التدفق (`*.fahis-flow.yaml`، التي يستدعيها `run_flow`) فلا تُجمع اختباراتٍ أبداً ([اختبارات YAML](yaml-tests.md#التدفقات-run_flow)).

### `fahis docs`

يعرض `fahis docs` المواضيع: مهارات الوكيل الثلاث (`fahis-planner` و`fahis-generator` و`fahis-healer`) وكل صفحات التوثيق. ويطبع `fahis docs TOPIC` واحداً منها، مثل `fahis docs yaml-tests` أو `fahis docs mcp` أو `fahis docs quick-start`. النص مضمَّن في الملف التنفيذي فيطابق الإصدار المثبَّت ولا يحتاج شبكة. واللغة `--lang ar` (الافتراضي) أو `--lang en`. ويقرأ الوكيل الصفحات نفسها بأداة MCP المسماة `get_docs` ([خادم MCP](mcp.md)).

### `fahis target add`

يضيف `fahis target add NAME` التطبيق قيد الاختبار إلى `fahis.config.json` هدفاً، ويدرج حزمته في `allowedApps`؛ ولا يغيّر شيئاً آخر في الملف.

```sh
fahis target add android-dev --apk ./app-debug.apk --avd fahis-api-35
fahis target add android-dev --app com.example.shop --device emulator-5554 --force
fahis target add tv --platform tizen --app FahisDemo0.demoweb --devtools http://127.0.0.1:9222 --page demo-web
```

| الخيار | المعنى |
|---|---|
| `--apk FILE` | ملف APK؛ وتصبح حزمته معرّف التطبيق (منصات Android). |
| `--app ID` | معرّف التطبيق بدل `--apk`. |
| `--avd NAME` | اسم جهاز AVD. يجد فاحِص المحاكي العامل لهذا الجهاز عند بدء كل جلسة، فيبقى الهدف صالحاً إذا أُعيد تشغيل المحاكي برقم تسلسلي جديد (`emulator-5556`). وإن لم يكن المحاكي يعمل: `PREREQUISITE_MISSING` مع «start it with `fahis device start NAME`». لمنصات Android فقط. |
| `--device SERIAL` | رقم تسلسلي ثابت للجهاز (أو اسم المحاكي) بدل `--avd`. |
| `--devtools URL` | مع `--platform tizen`: نقطة نهاية DevTools على الحلقة المحلية لمتصفح (`http://127.0.0.1:PORT`). تجعل الهدف هدف متصفح، بدل `--device`. |
| `--page MATCH` | مع `--platform tizen`: يختار صفحة المتصفح، جزء مسار أو بادئة عنوان http(s). |
| `--focus-class NAME` | مع `--devtools`: صنف CSS للعنصر المُركَّز عليه في التطبيق، بلا النقطة. |
| `--init-script FILE` | مع `--devtools`: ملف `.js` يعمل قبل سكربتات التطبيق نفسه. يُحسب المسار النسبي من مجلد ملف التكوين. |
| `--platform` | `android` (الافتراضي) أو `android-tv` أو `ios` أو `tvos` أو `tizen` (ومع `--devtools`: هدف متصفح، راجع [إعداد التلفاز](tv-setup.md#samsung-tizen-في-متصفح)). |
| `--force` | استبدال هدف موجود بالاسم نفسه. |

حدّد `--device` أو `--avd`، لا الاثنين معاً ولا لا شيء (`INVALID_INPUT`)؛ ويحدد الهدف `tizen` الخيار `--devtools` بدلاً منهما. ويرفض `fahis app install|launch|stop` هدف المتصفح (`UNSUPPORTED_CAPABILITY`). وعند النجاح يطبع `added target NAME (platform app)` والأمر التالي `fahis app install NAME` (ولا أمر تاليًا لهدف المتصفح).

### `fahis validate --promote`

يُفشل `fahis validate` الاختبار المسودة مع `--strict` (الافتراضي)، ويرفضه `fahis run`. ويغيّر `fahis validate --promote PATH...` السطر `status: draft` إلى `status: validated` في كل ملف مسودة لا ملاحظة فيه (لا خطأ ولا تحذير) ويطبع `promoted: <file>`؛ ولا يغيّر شيئاً آخر في الملف، ويترك كما هو الملف الذي فيه ملاحظات أو الذي لا يحوي سطر `status: draft` في المستوى الأعلى. راجع التأكيدات قبل الترقية؛ انظر [اختبارات YAML](yaml-tests.md).

### `fahis run --report` و`fahis report`

يكتب `fahis run` افتراضياً `json` و`junit` و`html` ويطبع `report: <path>` لصفحة HTML، أي `.fahis/runs/<runId>/report.html`. ويكتب `--report json,junit,html,md` أيضاً `report.md` وهو ملخص قصير، ويطبع `summary: <path>`. ويُنتجه `fahis report RUN_ID --format md --out summary.md` لاحقاً ([التقارير](reports.md)).

يختار `--report` التقارير التي تُكتب بجانب `run.json`؛ و`run.json` نفسه (`.fahis/runs/<runId>/run.json`، ومساره في سطر الملخص) يُكتب دائماً، حتى مع `--report html`. ولا يبدّل `--report` الطرفية بين النص وJSON: تعرض الطرفية الملخص النصي (مع سطر `report:` أو `summary:` المذكور أعلاه عند اختيار `html` أو `md`). وللحصول على JSON في الخرج القياسي استخدم `fahis run tests/ --json`: يطبع السجل نفسه الذي في `run.json` بدل الملخص النصي.

### `fahis run --tag`

يشغّل `--tag TAG` (قابل للتكرار، وسم واحد لكل خيار: `--tag smoke --tag login`؛ أما `--tag smoke,login` فهو الوسم الواحد `smoke,login`) الاختبارات التي لها أي وسم منها فقط. التشغيل الذي ليس فيه اختبار له أي منها يفشل بالخطأ `INVALID_INPUT` (رمز الخروج `2`) قبل لمس أي جهاز، ولا يكتب سجل تشغيل، كالتشغيل الذي لا ملفات اختبار فيه؛ وتذكر الرسالة الوسوم الموجودة في الملفات (أول 20 منها): `no test has --tag "smok" (12 test files, tags in them: login, smoke)`. وإذا اختار أحد الوسوم اختبارات ولم يختر غيره شيئاً، يمضي التشغيل ويطبع `warning: no test has --tag "<tag>"` على stderr.

### `fahis run --var`

يستبدل `--var name=value` (قابل للتكرار) قيمة متغير يعلنه الاختبار تحت `variables`، دون تعديل الملف:

```sh
fahis run tests/ --target android-dev --var city=riyadh --var userName="مستخدم تجريبي"
```

- يجب أن يطابق الاسم `[A-Za-z_][A-Za-z0-9_]*`. وتسري قيمة المتغير على كل اختبار مختار يعلنه.
- الاسم الذي لا يعلنه أي اختبار مختار متغيراً (واسم السر لا يُحتسب) يُفشل التشغيل بالرمز `INVALID_INPUT` قبل لمس أي جهاز: `--var city: no selected test declares it`. ومع `--tag` لا تُحتسب إلا الاختبارات التي تختارها الوسوم.
- تستبدل القيمةُ المُعلنةَ فقط؛ وتمرّ بالتوسيع نفسه `${name}` في تمريرة واحدة، فقد تظهر في نص `fill` وقيم المحدّد و`resourceId` و`accessibilityId` وتعابير المعرّفات النمطية و`contains` و`regex` و`url` و`appId` و`files` ([اختبارات YAML](yaml-tests.md#المتغيرات-والأسرار)). ولا يضبط `--var` سراً ولا التقاطاً ولا معاملاً لتدفق.

### `fahis ecr`

```sh
fahis ecr compile TRACE... [--out DIR] [--platform android,ios] [--app-android ID] [--app-ios ID] [--match PROFILE] [--locale TAG]
fahis ecr replay TRACE --target NAME [--params FILE] [--out DIR] [--output DIR] [--timeout DURATION] [--report FILE] [compile flags]
```

يحوّل `compile` آثار [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) إلى اختبارات `*.fahis.yaml` مع خريطة مصدر. ويحوّل `replay` أثراً واحداً ويشغّله مرة واحدة على هدف، ثم يطبع `pass` أو `bug` أو `fixed` أو `FAIL` كما يفعل `ecr replay`. الخيارات والمعاملات والنتائج وما يُرفض: [إعادة تشغيل آثار Explore-Compile-Replay](ecr-replay.md).

يقبل `fahis device stop` الخيار `--platform` كما يقبله `fahis device start`، لتسمية منصة الجهاز الذي معرّفه ID.

على macOS يعمل `--platform ios` أيضاً مع محاكيات iOS: يعرض `fahis devices` المحاكيات المتاحة (بما فيها ما لا يملكه فاحِص، ولا يغيّره أبداً)، وينشئ `fahis device start NAME` محاكياً ويشغّله باسم يبدأ بـ `fahis-`، ويقبل `fahis app install PATH` مجلد `.app` لهدف `ios`، ويعمل `fahis app launch` و`fahis app stop` على المحاكي المشغَّل للهدف. انظر [إعداد Apple](apple-setup.md).

## رموز الخروج

| الرمز | المعنى |
|---|---|
| `0` | نجاح الأمر أو اجتياز جميع الاختبارات المطلوبة |
| `1` | فشل اختبار، أو نتيجة متقلبة (`flaky`)، أو خط أساس مفقود، أو تغطية ناقصة |
| `2` | مدخل أو تكوين أو مخطط غير صالح |
| `3` | متطلب مفقود أو قدرة غير مدعومة |
| `4` | فشل في الجهاز أو العامل أو النقل أو البنية التحتية |
| `5` | رفض سياسة أمنية أو ترخيص |
| `130` | إلغاء التنفيذ |

أولوية التجميع (من الأعلى إلى الأدنى): `130` (الإلغاء)، `5` (الأمن)، `2` (مدخل غير صالح)، `4` (البنية التحتية)، `3` (المتطلبات)، `1` (فشل الاختبار)، `0` (النجاح).
