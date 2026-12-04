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
| `fahis init [DIR]` | متاح | `--platform`, `--agents`, `--force` |
| `fahis doctor` | متاح؛ و`--fix` يثبّت Android SDK المُدار ([doctor --fix](doctor-licenses.md))؛ ومع `--platform ios` يبني WebDriverAgent ([إعداد Apple](apple-setup.md)) | `--platform`, `--device`, `--fix`, `--yes`, `--accept-license`, `--sdk-root`, `--offline`, `--image`, `--avd` (الأخيران يتطلبان `--fix`) |
| `fahis devices` | متاح | `--platform`, `--all`، و`--worker NAME` ([العمّال عن بُعد](workers.md)) |
| `fahis device start NAME` | متاح | `--platform` (مطلوب), `--headed`, `--timeout` (`--worker`: غير متوفر في هذا الإصدار) |
| `fahis device stop ID` | متاح | `--force` (إيقاف محاكٍ لم يشغّله فاحِص) (`--worker`: غير متوفر في هذا الإصدار) |
| `fahis app install PATH` | متاح | `--target` (مطلوب), `--replace` |
| `fahis app launch APP_ID` | متاح | `--target` (مطلوب) |
| `fahis app stop APP_ID` | متاح | `--target` (مطلوب) |
| `fahis mcp` | متاح ([خادم MCP](mcp.md)) | `--transport`, `--listen`, `--token-file`, `--tls-cert`, `--tls-key`, `--allowed-origin`, `--target`, `--read-only` |
| `fahis save SESSION_ID` | متاح ([اختبارات YAML](yaml-tests.md))؛ و`--format typescript` يكتب ملف `.fahis.ts` ([TypeScript SDK](typescript.md)) | `--out` (مطلوب), `--name`, `--format` (`yaml` أو `typescript`), `--overwrite` |
| `fahis validate PATH...` | متاح | `--strict=true` |
| `fahis run PATH...` | متاح | `--target`, `--timeout`, `--retries`, `--report` (`json` و`junit` و`html`), `--output`, `--allow-optional`, `--fail-fast`, `--tag`، و`--var` (أدناه)، و`--workers` ([الجدولة](scheduling.md))، و`--healing` ([إصلاح المحدّدات](repair.md))، و`--record-baselines` ([الخطوط الأساسية البصرية](baselines.md)) (`--headed`: مراحل لاحقة) |
| `fahis report RUN_ID` | متاح لـ `json` و`junit` و`html` ([التقارير](reports.md))؛ و`--open` لاحقاً | `--format` (الافتراضي `html`)، و`--out` (مطلوب)، و`--output` |
| `fahis heal propose RUN_ID` | متاح ([إصلاح المحدّدات](repair.md)) | `--out` (مطلوب)، و`--test`، و`--output` |
| `fahis heal apply PATCH` | متاح ([إصلاح المحدّدات](repair.md)) | `--check`، و`--choose STEP=N` |
| `fahis worker serve` | متاح ([العمّال عن بُعد](workers.md)) | `--listen`, `--tls-cert` (مطلوب), `--tls-key` (مطلوب), `--client-ca` (مطلوب), `--policy` (مطلوب), `--max-sessions` |
| `fahis worker check NAME` | متاح ([العمّال عن بُعد](workers.md)) | `--timeout` |
| `fahis cache list` | متاح ([الخصوصية](privacy.md)) | `--older-than` |
| `fahis cache prune` | متاح ([الخصوصية](privacy.md)) | `--older-than`, `--dry-run` |
| `fahis version` | متاح | `--dependencies` |
| `fahis completion SHELL` | متاح | `bash`, `zsh`, `fish`, `powershell` |

يبحث `fahis validate` و`fahis run` بشكل تكراري في المجلدات الممرَّرة عن `*.fahis.yaml` و`*.fahis.yml`. أما ملفات التدفق (`*.fahis-flow.yaml`، التي يستدعيها `run_flow`) فلا تُجمع اختباراتٍ أبداً ([اختبارات YAML](yaml-tests.md#التدفقات-run_flow)).

### `fahis run --var`

يستبدل `--var name=value` (قابل للتكرار) قيمة متغير يعلنه الاختبار تحت `variables`، دون تعديل الملف:

```sh
fahis run tests/ --target android-dev --var city=riyadh --var userName="مستخدم تجريبي"
```

- يجب أن يطابق الاسم `[A-Za-z_][A-Za-z0-9_]*`. وتسري قيمة المتغير على كل اختبار مختار يعلنه.
- الاسم الذي لا يعلنه أي اختبار مختار متغيراً (واسم السر لا يُحتسب) يُفشل التشغيل بالرمز `INVALID_INPUT` قبل لمس أي جهاز: `--var city: no selected test declares it`.
- تستبدل القيمةُ المُعلنةَ فقط؛ وتمرّ بالتوسيع نفسه `${name}` في تمريرة واحدة، فقد تظهر في نص `fill` وقيم المحدّد و`resourceId` و`accessibilityId` وتعابير المعرّفات النمطية و`contains` و`regex` و`url` و`appId` و`files` ([اختبارات YAML](yaml-tests.md#المتغيرات-والأسرار)). ولا يضبط `--var` سراً ولا التقاطاً ولا معاملاً لتدفق.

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
