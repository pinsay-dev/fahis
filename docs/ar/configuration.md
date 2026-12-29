---
topic: configuration
title: التكوين
---

# التكوين

ملف التكوين الافتراضي للمشروع هو `fahis.config.json`. تحميل التكوين صارم: تفشل الحقول غير المعروفة والمفاتيح المكررة أو المتشابهة في حالة الأحرف والتركيبات غير الصالحة برمز الخروج `2`.

## الأولوية

تُحسم الإعدادات بالترتيب التالي (من الأعلى إلى الأدنى):

1. خيارات سطر الأوامر الصريحة.
2. متغيرات البيئة المدعومة `FAHIS_*` (`FAHIS_HOME` و`FAHIS_CONFIG` و`FAHIS_LANG` و`FAHIS_LOG_LEVEL` و`FAHIS_NO_COLOR`).
3. تكوين المشروع (`fahis.config.json`).
4. تكوين المستخدم (`$FAHIS_HOME/config.json`، حيث الافتراضي لـ `FAHIS_HOME` هو `~/.fahis`).
5. القيم الافتراضية المضمنة.

## الاكتشاف

يبحث فاحِص صعوداً من مجلد العمل الحالي حتى جذر المستودع أو جذر نظام الملفات عن `fahis.config.json`. تمرير `--config PATH` (أو ضبط `FAHIS_CONFIG`) يعطّل الاكتشاف التلقائي. وتُحلّ المسارات النسبية داخل ملف التكوين نسبةً إلى مجلد ذلك الملف.

## مثال `fahis.config.json`

```json
{
  "schemaVersion": 1,
  "language": "ar",
  "textMatch": "ar",
  "targets": {
    "android-dev": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    },
    "iphone-ci": {
      "platform": "ios",
      "worker": "mac-ci",
      "device": "SIMULATOR-UUID",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "workers": {
    "mac-ci": {
      "url": "https://mac-ci.example:7443",
      "caFile": ".fahis/certs/ca.pem",
      "certFile": ".fahis/certs/client.pem",
      "keyFile": ".fahis/certs/client-key.pem"
    }
  },
  "timeouts": {
    "actionMs": 10000,
    "waitMs": 10000,
    "testMs": 120000
  },
  "resources": {
    "workers": "auto",
    "reserveHostMiB": 2048,
    "androidEmulatorMiB": 2560,
    "appleSimulatorMiB": 2048,
    "existingSessionMiB": 256
  },
  "privacy": {
    "sensitiveIds": ["password", "national_id"],
    "sensitiveLabels": [],
    "screenshots": "off",
    "failureScreenshots": "masked",
    "failureKeys": "on",
    "failureConsole": "off",
    "video": false,
    "retentionDays": 7
  },
  "artifactsDir": ".fahis/artifacts",
  "baselinesDir": ".fahis/baselines",
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"]
}
```

ملاحظة: أهداف `ios` تعمل محلياً على macOS مع محاكيات `fahis-*` (انظر [إعداد Apple](apple-setup.md))؛ أما أهداف `tvos` وأهداف Apple على العمّال فلم تُربط بعد. وتُشرح إدخالات `workers` في القسم [العمّال](#العمّال).

## الأهداف

يسمّي كل إدخال في `targets` جهازاً وتطبيقاً واحداً. ويكتبه `fahis target add` ([مرجع سطر الأوامر](cli.md)).

| المفتاح | القاعدة |
|---|---|
| `targets.NAME.platform` | `android` أو `android-tv` أو `ios` أو `tvos` أو `tizen` أو `webos`. |
| `targets.NAME.app` | معرّف التطبيق. ويجب أن يكون أيضاً في `allowedApps`. |
| `targets.NAME.device` | رقم تسلسلي ثابت للجهاز (أو اسم المحاكي). |
| `targets.NAME.avd` | اسم جهاز AVD (حروف وأرقام و`.` و`_` و`-`) بدل `device`. عند بدء كل جلسة وكل تشغيل يبحث فاحِص عن المحاكي العامل لهذا الجهاز ويستعمل رقمه التسلسلي الحالي، فيبقى الهدف صالحاً إذا أُعيد تشغيل المحاكي برقم جديد. وإن لم يكن له محاكٍ عامل: `PREREQUISITE_MISSING` مع الأمر `fahis device start NAME` للإصلاح. |
| `targets.NAME.devtools` | لهدف `tizen` فقط: نقطة نهاية DevTools لمتصفح مبني على Chromium، `http://127.0.0.1:PORT` (ويصلح أيضاً `localhost` و`[::1]`). تجعل الهدف هدف متصفح ([إعداد التلفاز](tv-setup.md#samsung-tizen-في-متصفح)). لا مع `device`، ويُرفض مع `worker`. ونقطة النهاية خارج الحلقة المحلية هي `POLICY_DENIED`. |
| `targets.NAME.page` | لهدف `tizen` فقط: يختار صفحة المتصفح، جزء مسار أو بادئة عنوان http(s). وبدونه يطابق فاحِص جزء المسار المأخوذ من معرّف التطبيق. إن لم تطابق صفحة: `PREREQUISITE_MISSING` مع ذكر الصفحات المفتوحة؛ وإن طابقت أكثر من صفحة: `AMBIGUOUS_SELECTOR`. |
| `targets.NAME.focusClass` | لهدف `tizen` مع `devtools` فقط: صنف CSS الذي يضعه التطبيق على العنصر المُركَّز عليه، بلا النقطة (`"focusClass": "f"`). للتطبيقات التي لا تنقل تركيز المتصفح الفعلي أبداً. عند ضبطه يكون العنصر مُركَّزاً عليه إذا كان له الصنف، ويُتجاهل تركيز المتصفح نفسه ([إعداد التلفاز](tv-setup.md#التركيز-المعروض-بصنف-css)). |
| `targets.NAME.initScript` | لهدف `tizen` مع `devtools` فقط: ملف `.js` يعمل قبل سكربتات التطبيق نفسه، مثل بديل (stub) لـ`tizen`. يُحسب المسار النسبي من مجلد ملف التكوين. يعمل مع `launch: true` الذي يعيد تحميل الصفحة ([إعداد التلفاز](tv-setup.md#سكربت-قبل-تحميل-التطبيق)). |

يحدد الهدف `tizen` واحداً فقط من `device` و`devtools`.

حدّد `device` أو `avd` لا الاثنين معاً. وجّه المحاكي الواحد إلى هدف واحد فقط: هدف فيه `avd` وآخر فيه الرقم التسلسلي `device` لذلك المحاكي يعملان في وقت واحد، ويفشل أحدهما عند القفل (lease). ويعيد خادم MCP قراءة `fahis.config.json` عند كل `start_session`، فيسري تغيير هدف أو `allowedApps` على الجلسة التالية دون إعادة تشغيل الخادم.

### TestingBot

يعمل الهدف الذي فيه الكائن `testingbot` على هاتف Android فعلي (أو على iPhone عند ضبط `platform: "ios"`) في سحابة TestingBot بدل جهاز محلي. ولا توجد بيانات الاعتماد في التكوين أبداً: اضبط `TESTINGBOT_KEY` و`TESTINGBOT_SECRET` في البيئة. يكون `appFile` ملف `.apk` لنظام Android وملف `.ipa` لنظام iOS. الحقول: `appFile` و`appUrl` و`device` و`version` و`deviceId` و`realDevice` و`phoneOnly` و`tabletOnly` و`appiumVersion` و`locale` و`tunnelIdentifier` و`resigningEnabled` و`build` و`name` و`sessionPerTest` و`allocationTimeoutSec` و`idleTimeoutSec` و`maxDurationSec` و`cloudVideo` و`cloudScreenshots` و`cloudLogs` و`hubUrl` و`apiUrl`. الأنواع والقيم الافتراضية والمدى: [أجهزة TestingBot الحقيقية](testingbot.md#4-مرجع-التكوين).

## العمّال

يصف إدخال `workers` عاملاً بعيداً واحداً. ويشير إليه هدف عبر حقله `worker`. انظر [العمّال عن بُعد](workers.md).

| المفتاح | القاعدة |
|---|---|
| `workers.NAME.url` | عنوان `https://` لمستمع `fahis worker serve` على العامل. |
| `workers.NAME.caFile` | شهادة سلطة الشهادات بصيغة PEM التي توقّع شهادة خادم العامل. عند الحذف تُستخدم جذور النظام. |
| `workers.NAME.certFile` | شهادة العميل بصيغة PEM. يقدّمها المتحكّم دائماً. |
| `workers.NAME.keyFile` | المفتاح الخاص لـ `certFile` بصيغة PEM. يقدّمه المتحكّم دائماً. احتفظ به بصلاحية 600. |

يعمل الهدف الذي يحمل الحقل `worker` على ذلك العامل. ويجب أن يكون `device` فيه جهازاً في سياسة العامل، وأن يكون `app` ضمن `allowedApps` لدى العامل. ويتحقق المتحكّم أيضاً من `allowedApps` و`allowedSecretEnv` الخاصة به ([العمّال عن بُعد](workers.md#3-ملف-السياسة)).

## الموارد والاحتفاظ

| المفتاح | الافتراضي | القاعدة |
|---|---|---|
| `resources.workers` | `auto` | `auto`، أو عدد صحيح من 1 إلى 64. ويتجاوزه العلَم `--workers`. |
| `resources.reserveHostMiB` | `2048` | عدد صحيح، 0 أو أكثر. الذاكرة المحفوظة للمضيف. |
| `resources.existingSessionMiB` | `256` | عدد صحيح، 0 أو أكثر. الذاكرة المحجوزة لوحدة واحدة على جهاز موجود. |
| `resources.androidEmulatorMiB` | `2560` | عدد صحيح، 0 أو أكثر. لا يستخدمه `fahis run` في هذا الإصدار. |
| `resources.appleSimulatorMiB` | `2048` | عدد صحيح، 0 أو أكثر. لا يستخدمه `fahis run` في هذا الإصدار. |
| `privacy.retentionDays` | `7` | عدد صحيح من 1 إلى 365. العمر الذي تنتهي بعده صلاحية الملفات ([الخصوصية](privacy.md)). |

تُشرح طريقة حساب الفتحات في [الجدولة والموارد](scheduling.md).

## مطابقة النص ولقطات الفشل

| المفتاح | الافتراضي | القاعدة |
|---|---|---|
| `textMatch` | `ar` | ملف المطابقة الافتراضي للمشروع للنصوص والأسماء: `ar` أو `exact` أو `nfc` أو `ar-search` أو `ar-legacy`. يتفوق عليه `defaults.match` في الاختبار، ويتفوق `match` الخاص بالمحدّد أو الشرط على الاثنين. وهو يسري على جلسات MCP أيضاً، فيقارن الاستكشاف والاختبار المصدَّر منه النص بالطريقة نفسها. و`"textMatch": "exact"` يعطّل التوحيد العربي في المشروع كله ([ملفات المطابقة العربية](arabic-profiles.md#الافتراضي-وكيفية-التعطيل)). |
| `privacy.failureScreenshots` | `masked` | اللقطة التي يأخذها `fahis run` عند فشل خطوة: `off` أو `masked` (تُطلى العناصر الحساسة والنص الذي كتبه التشغيل بالأسود؛ ولا لقطة إن تعذّر ضمان الإخفاء) أو `explicit` (كما التُقطت؛ ولا تُسمح إلا مع `"screenshots": "explicit"`، وإلا `INVALID_INPUT`). وهي مستقلة عن `privacy.screenshots`، ولا تغيّر نتيجة الاختبار أبداً، وتبقى في مجلد التشغيل المحلي ([الاختبارات السلبية وأدلة الفشل](negative-tests.md#لقطة-الفشل)). |
| `privacy.failureKeys` | `on` | `on` أو `off`. يسجّل ما أُرسل قبل الخطوة الفاشلة في `evidence` الخاص بالمحاولة ([قبل الفشل](reports.md#قبل-الفشل))؛ و`off` لا يسجّله. |
| `privacy.failureConsole` | `off` | `off` أو `errors` أو `all`. مع `errors` أو `all` يُقرأ كونسول الصفحة بعد خطوة فاشلة وتكون أسطره في `evidence` الخاص بالمحاولة ([قبل الفشل](reports.md#قبل-الفشل)): يُبقي `errors` أسطر الأخطاء فقط، و`all` كل المستويات. أهداف التلفاز في المتصفح فقط؛ ولا يسجّل أي هدف آخر نص كونسول. |

## الأسرار

لا توضع الأسرار كنص صريح في `fahis.config.json` أبداً. تُقرأ قيم الأسرار من متغيرات البيئة المدرجة صراحةً في `allowedSecretEnv`. راجع [الخصوصية والتنقيح](privacy.md) لتفاصيل التنقيح.
