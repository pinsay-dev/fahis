---
topic: workers
title: العمّال عن بُعد
---

# العمّال عن بُعد

## 1. ما هو العامل

العامل (worker) مضيف يعمل بنظام macOS أو Linux ويملك الأجهزة. يُشغَّل الأمر `fahis worker serve` على هذا المضيف. ويمكن لمتحكّم (controller) يعمل على أي نظام تشغيل أن يُجري الاختبارات عليه باستخدام `fahis run`، وأن يسرد أجهزته باستخدام `fahis devices --worker`، وأن يتحقق من الاتصال باستخدام `fahis worker check`.

تبقى بيانات الشاشة الخام على العامل. يطابق العامل ما يراه ويُنقّحه محلياً، ولا يغادره إلا النتائج المنقّحة: نتائج أدوات MCP المُقطَّرة والمقسّمة إلى صفحات التي تسمح بها سياسة العامل.

يستخدم العمّال TLS المتبادل (mTLS). يقدّم الطرفان شهادات صادرة عن سلطة شهادات (CA) واحدة تتحكم بها. لا يوجد وضع بلا شهادات العميل، ولا يوجد تجاوز غير موثَّق لأغراض التطوير.

## 2. الشهادات

تحتاج إلى:

- سلطة شهادات (CA) واحدة تتحكم بها؛
- شهادة خادم واحدة لاسم مضيف العامل، على العامل؛
- شهادة عميل واحدة لكل متحكّم، على ذلك المتحكّم. قيمة CommonName فيها هي اسم العميل في ملف السياسة.

تستخدم هذه الأوامر OpenSSL بصيغته العادية، الإصدار 1.1.1 أو أحدث، ولا تحتاج إلى أدوات أخرى. نفّذها على جهاز موثوق، واحتفظ بالملف `ca-key.pem` بعيداً عن مضيفي العامل والمتحكّم.

```sh
umask 077

# 1. سلطة الشهادات
openssl ecparam -name prime256v1 -genkey -noout -out ca-key.pem
openssl req -x509 -new -key ca-key.pem -sha256 -days 365 \
  -subj "/CN=Fahis Worker CA" \
  -addext "basicConstraints=critical,CA:TRUE" \
  -addext "keyUsage=critical,keyCertSign,cRLSign" \
  -out ca.pem

# 2. شهادة الخادم لاسم مضيف العامل (يجب أن يطابق subjectAltName المضيفَ في url لدى المتحكّم)
openssl ecparam -name prime256v1 -genkey -noout -out server-key.pem
openssl req -new -key server-key.pem -subj "/CN=mac-ci.example" -out server.csr
printf 'subjectAltName=DNS:mac-ci.example\nextendedKeyUsage=serverAuth\n' > server.ext
openssl x509 -req -in server.csr -CA ca.pem -CAkey ca-key.pem -CAcreateserial \
  -sha256 -days 365 -extfile server.ext -out server.pem

# 3. شهادة العميل لمتحكّم واحد (CommonName = اسم العميل في السياسة)
openssl ecparam -name prime256v1 -genkey -noout -out client-key.pem
openssl req -new -key client-key.pem -subj "/CN=ci-linux-01" -out client.csr
printf 'extendedKeyUsage=clientAuth\n' > client.ext
openssl x509 -req -in client.csr -CA ca.pem -CAkey ca-key.pem -CAcreateserial \
  -sha256 -days 365 -extfile client.ext -out client.pem

# لا يقرأ المفاتيح الخاصة إلا مالكها
chmod 600 ca-key.pem server-key.pem client-key.pem
```

إذا كان العامل يُوصل إليه بعنوان IP، فاستخدم `subjectAltName=IP:192.0.2.10` في الملف `server.ext` بدلاً من إدخال DNS.

انسخ إلى كل مضيف ما يحتاجه وحده. يحصل العامل على `ca.pem` و`server.pem` و`server-key.pem`. ويحصل كل متحكّم على `ca.pem` وملفي `client.pem` و`client-key.pem` الخاصين به. احتفظ بكل مفتاح خاص بصلاحية 600.

للحصول على قيمة الحقل `sha256` لعميل في السياسة، اهشّ ترميز DER للشهادة:

```sh
openssl x509 -in client.pem -outform DER | openssl dgst -sha256 | awk '{print $NF}'
```

## 3. ملف السياسة

يقرأ العامل سياسته من الملف الذي يُمرَّر بالعلَم `--policy`. الملف بصيغة JSON يُفكّ بصرامة (الحقول غير المعروفة تفشل)، وحجمه محدود بـ 64 KiB. وسياسة واحدة تغطي كل العملاء المدرجين في الإصدار 1.

```json
{
  "schemaVersion": 1,
  "clients": [
    {
      "commonName": "ci-linux-01",
      "sha256": "9f2c0d6e1b7a4c5d8e3f0a1b2c3d4e5f60718293a4b5c6d7e8f901234567890a"
    }
  ],
  "devices": [
    { "id": "emulator-5554", "platform": "android" }
  ],
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"],
  "operations": [
    "get_screen",
    "get_screen_diff",
    "execute_batch",
    "press_dpad",
    "wait_for",
    "assert_state",
    "get_focused_element",
    "capture_screenshot"
  ],
  "maxSessions": 1,
  "maxArtifactBytes": 268435456,
  "maxDeadlineMs": 120000,
  "screenshots": "off",
  "video": false,
  "sensitiveIds": ["password", "national_id"],
  "sensitiveLabels": []
}
```

| الحقل | مطلوب | القيمة الافتراضية | المعنى |
|---|---|---|---|
| `schemaVersion` | نعم | لا يوجد | يجب أن تكون القيمة `1`. |
| `clients` | نعم | لا يوجد | هويات العملاء المسموح لها بالاتصال. يحتوي كل مدخل على `commonName` و`sha256` اختيارياً. الشهادة التي تُتحقَّق صحتها ولا تكون مدرجة تحصل على `POLICY_DENIED` (HTTP 403) في كل مسار. وعند ضبط `sha256` يجب أن تُطابق شهادة DER هذه القيمة أيضاً. |
| `devices` | نعم | لا يوجد | الأجهزة التي يعرضها هذا العامل، بصيغة `{id, platform}`. لا تظهر إلا هذه الأجهزة في `GET /v1/devices` ولا يمكن استهداف غيرها. |
| `allowedApps` | نعم | لا يوجد | معرّفات التطبيقات التي يجوز للجلسات فتحها. ويصبح كل تطبيق منها هدفاً للعامل أيضاً. |
| `allowedSecretEnv` | لا | فارغة (لا أسرار) | أسماء متغيرات البيئة التي يجوز للعامل قراءة قيمها للحقل `secretEnv`. |
| `operations` | نعم | لا يوجد | أدوات الأوامر التي يجوز للعملاء استدعاؤها. الأمر لأداة غير مدرجة هنا يحصل على `POLICY_DENIED`. الأسماء مدرجة في [القيود في هذا الإصدار](#8-القيود-في-هذا-الإصدار). |
| `maxSessions` | لا | `1` | عدد صحيح من 1 إلى 4. الحد الفعلي هو الأدنى بين هذه القيمة و`--max-sessions` وحد خادم MCP نفسه. الجلسة التي تتجاوزه تحصل على `RESOURCE_LIMIT`. |
| `maxArtifactBytes` | لا | `268435456` (256 MiB) | أكبر حجم مقبول لرفع تطبيق، بالبايت. بحد أقصى `2147483648` (2 GiB). |
| `maxDeadlineMs` | لا | `120000` | عدد صحيح من 1000 إلى 3600000. الحد الأعلى لمهلة أمر. الطلبات الأطول تُقصّ عنده. |
| `screenshots` | لا | `off` | إحدى القيم `off` أو `masked` أو `explicit`. تحدد هل يجوز لقطات الشاشة أن تغادر العامل. |
| `video` | لا | `false` | يجب أن تكون `false`. الفيديو غير مدعوم على العمّال في هذا الإصدار. |
| `sensitiveIds` | لا | غير مضبوط | معرّفات العناصر التي تُنقَّح قيمها قبل أن تغادر النتائج العامل. |
| `sensitiveLabels` | لا | غير مضبوط | تسميات العناصر التي تُنقَّح قيمها قبل أن تغادر النتائج العامل. |

**الصلاحية الفعلية هي تقاطع سياسة العامل وإعداد المتحكّم.** يتحقق الطرفان من كل طلب:

- يفرض العامل سياسته: الأجهزة والتطبيقات والعمليات وأسماء متغيرات الأسرار والشاشات وحجوم الملفات والمهل.
- يفرض المتحكّم إعداده قبل أن يرسل أي شيء: يجب أن يكون تطبيق الهدف ضمن `allowedApps` لدى المتحكّم، ويجب أن يكون كل اسم في `secretEnv` ضمن `allowedSecretEnv` لدى المتحكّم.

لا يمرّ الطلب إلا إذا سمح به الطرفان معاً.

## 4. تشغيل العامل

```sh
fahis worker serve --listen 0.0.0.0:7443 \
  --tls-cert server.pem --tls-key server-key.pem \
  --client-ca ca.pem --policy worker-policy.json
```

العلَمات `--tls-cert` و`--tls-key` و`--client-ca` و`--policy` كلها مطلوبة. يرفض الأمر البدء بدونها. لا يوجد وضع بلا شهادات العميل.

يبني العامل أهدافه من السياسة: لكل جهاز ولكل تطبيق مسموح، ينشئ هدفاً بمنصة الجهاز ومعرّفه والتطبيق. لذلك لا يحتاج العامل إلى قسم `targets` في تكوينه الخاص. ويخفض `--max-sessions` حد الجلسات أكثر (انظر [مرجع سطر الأوامر CLI](cli.md)).

## 5. تكوين المتحكّم

على المتحكّم، أضف العامل تحت `workers` ووجّه هدفاً إليه بالحقل `worker`:

```json
{
  "schemaVersion": 1,
  "targets": {
    "android-remote": {
      "platform": "android",
      "worker": "mac-ci",
      "device": "emulator-5554",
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
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

يجب أن يطابق `device` و`app` في الهدف مدخلاً في سياسة العامل. انظر [التكوين](configuration.md#العمّال) لكل حقول العامل.

ثم تحقق من الاتصال، واسرد الأجهزة، وشغّل اختباراً:

```sh
fahis worker check mac-ci
fahis devices --worker mac-ci
fahis run --target android-remote tests/
```

يتحقق `fahis worker check` من مصافحة TLS وهوية العميل، ومن أن الساعتين لا تختلفان بأكثر من 5 ثوانٍ.

## 6. الأسرار

تشير خطوة `fill` التي تحمل `secretEnv` إلى اسم متغير. تُقرأ القيمة على العامل، من بيئة عملية العامل نفسها، ولا تُقرأ إلا للأسماء الموجودة في `allowedSecretEnv` من سياسة العامل. ويشترط المتحكّم أيضاً أن يكون الاسم ضمن `allowedSecretEnv` الخاصة به.

لا يرسل المتحكّم قيم الأسرار أبداً. ولا يحتاج المتحكّم إلى ضبط المتغير في بيئته للأهداف البعيدة. اضبط المتغير على مضيف العامل بدلاً من ذلك.

## 7. عقود الإيجار

يُجدَّد عقد إيجار الجلسة بنبضات القلب (heartbeat). يرسل العميل نبضة كل 15 ثانية. وينتهي عقد الإيجار بعد 60 ثانية من آخر تجديد.

عند انتهاء عقد الإيجار، يفعل العامل التالي:

- يغلق الجلسة، فتحصل الأوامر والنبضات اللاحقة على `SESSION_NOT_FOUND`؛
- يلغي الأوامر الجارية حيثما أمكن؛
- يحذف ملفات الجلسة.

يشغّل إغلاق الجلسة بالطلب `DELETE` التنظيف نفسه. والإغلاق عملية غير مُكرَّرة الأثر بالنسبة للعميل المالك.

## 8. القيود في هذا الإصدار

يخضع العمّال البعيدون في هذا الإصدار للقيود التالية:

- **لا جلسات MCP على أهداف العمّال.** يُعيد `start_session` على هدف عامل الرمز `UNAVAILABLE_FEATURE` (رمز الخروج `3`). ولتشغيل تطبيق بواسطة وكيل ذكاء اصطناعي، شغّل `fahis mcp` على مضيف العامل نفسه.
- **لا تثبيت تطبيقات ولا تشغيل أجهزة عبر العامل.** يعيد الأمر `fahis app install|launch|stop --target` مع هدف عامل، والأمر `fahis device start|stop --worker`، الرمز `UNAVAILABLE_FEATURE` (رمز الخروج `3`) مع رسالة تسمّي البديل. شغّل الأمر على مضيف العامل نفسه بدلاً من ذلك.
- **لا خطوط أساسية بصرية ولا `setup.reset: clear_data` على أهداف العمّال.** تُبلغ قدرات المصدر البعيد بأن لقطات الشاشة غير مدعومة، والمسح `clear_data` غير متاح.
- **الرفع محدود.** يقبل العامل الرفع فقط إذا كان ملف APK تكون حزمته تطبيقاً مسموحاً. يخزّن العامل الملف ولا يثبّته بعد.
- **العمليات.** يجب أن تكون `tool` في الأمر إحدى القيم `get_screen` أو `get_screen_diff` أو `execute_batch` أو `press_dpad` أو `wait_for` أو `assert_state` أو `get_focused_element` أو `capture_screenshot`، وأن تكون مدرجة أيضاً في `operations` ضمن السياسة. ولا يجوز أن تحتوي `args` في الأمر على `sessionId` أو `requestId`؛ فالعامل يضبطهما بنفسه. والأوامر `start_session` و`end_session` و`save_test` ليست أوامر.

وتُبلغ أهداف العامل أيضاً بأن القدرتين `app_reset` و`app_install` غير مدعومتين، فيُرفض الاختبار الذي يتطلبهما قبل أن يبدأ.

## 9. رموز الأخطاء

| الرمز | رمز الخروج | متى تظهر |
|---|---|---|
| `POLICY_DENIED` | `5` | لا تسمح سياسة العامل أو إعداد المتحكّم بالعميل أو الجهاز أو التطبيق أو العملية أو اسم السر. ويحصل العميل غير المدرج عليه مع HTTP 403. |
| `SESSION_NOT_FOUND` | `4` | الجلسة غير معروفة أو انتهى عقد إيجارها. تحصل النبضات والأوامر على HTTP 404 بعد انتهاء العقد، فافتح جلسة جديدة. |
| `RESOURCE_LIMIT` | `4` | بلغ العامل حد الجلسات. لم تُفتح أي جلسة (HTTP 429). |
| `WORKER_ERROR` | `4` | فشل الاتصال، أو فشلت مصافحة TLS، أو اختلفت الساعتان بأكثر من 5 ثوانٍ. |

عند ظهور `WORKER_ERROR`، شغّل `fahis worker check` أولاً.
