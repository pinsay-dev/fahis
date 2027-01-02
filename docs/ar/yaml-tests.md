---
topic: yaml-tests
title: اختبارات YAML
---

# اختبارات YAML

اختبار فاحِص ملف YAML واحد باسم `*.fahis.yaml` أو `*.fahis.yml`. هو قائمة ثابتة من الخطوات يعيد `fahis run` تشغيلها بحتمية: لا استدعاء لنموذج لغوي، ولا بدائل خفية، ولا استعادة تلقائية للإحداثيات، ولا يُكرَّر أبداً تعديل نتيجته غير مؤكدة. يمكنك كتابة الملف يدوياً، أو ترك وكيل يستكشف عبر [MCP](mcp.md) ثم تصدّره بـ `save_test` أو `fahis save`.

الأوامر الثلاثة:

```sh
fahis validate tests/                      # تحليل وفحص دون لمس أي جهاز
fahis run tests/ --target android-dev      # إعادة تشغيل على جهاز
fahis save SESSION_ID --out tests/login.fahis.yaml
```

يُبحث في المجلد الممرَّر بشكل تكراري عن `*.fahis.yaml` و`*.fahis.yml`.

## مثال كامل

كل كتلة موسومة `yaml fahis` في هذا التوثيق تتحقق منها اختبارات التوثيق بالمحلل نفسه الذي يستخدمه `fahis validate`. يبدأ هذا المثال من تشغيل بارد لتطبيق Flutter التجريبي، ويفتح نموذج الدخول من الصفحة الرئيسية، وتعيد مجموعة الاختبارات الشاملة تشغيله على جهاز.

<!-- fahis:example login -->
```yaml fahis
schemaVersion: 1
name: Arabic login
status: validated
tags: [smoke, arabic]
platforms: [android]

app:
  android: dev.pinsay.fahis.demo

requires: [tree, tap, fill, unicode_input]

variables:
  userName: "مستخدم تجريبي"

secrets:
  password: FAHIS_DEMO_PASSWORD

defaults:
  actionTimeoutMs: 10000
  waitTimeoutMs: 10000
  pollMs: 200
  match: exact

setup:
  reset: none
  launch: true

steps:
  # A cold launch opens Home. The nav and submit buttons are selected by role and name, which works on
  # every platform (on Android the identifier sits on the Flutter Semantics wrapper around the button).
  - id: open-login
    tap:
      target:
        selector:
          role: button
          name:
            value: "تسجيل الدخول"

  - id: login-visible
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: login-form

  - id: fill-name
    fill:
      target:
        selector:
          accessibilityId: user-name
      text: "${userName}"
      inputMode: auto
      replace: true

  - id: fill-password
    fill:
      target:
        selector:
          accessibilityId: password
      secret: password

  - id: submit
    tap:
      target:
        selector:
          role: button
          name:
            value: "دخول"

  - id: home-ready
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: home-title
      stableForMs: 300

  # Flutter leaves the text of a Semantics label empty: the welcome title is checked by its accessible name.
  - id: verify-welcome
    assert:
      predicate:
        kind: exists
        selector:
          accessibilityId: home-title
          name:
            value: "مرحبًا"
            match: exact

finally:
  - id: stop-app
    terminate:
      appId: "$app"
```


## قواعد الملف

المحلل صارم. يرفض بالرمز `INVALID_INPUT` (رمز الخروج `2`) مع السطر والعمود حيثما أمكن:

- ملفاً يتجاوز 1 MiB، أو ترميزاً غير صالح لـ UTF-8 (يُقبل علامة ترتيب البايت في البداية وتُزال)، أو ملفاً فارغاً، أو أكثر من مستند YAML واحد، أو مستوى أعلى ليس خريطة، أو تداخلاً أعمق من 64، أو أكثر من 2000 خطوة في `steps` و`finally` معاً (وتُحتسب الخطوات داخل كتل `run_flow` و`repeat` أيضاً)؛
- المراسي (anchors) والمراجع (aliases) ومفاتيح الدمج (`<<`) والوسوم المخصصة والمفاتيح المكررة والمفاتيح غير النصية البسيطة (ضع القيمة بين علامتي اقتباس مثل `"2025"` أو `"no"` عندما تريد نصاً)؛
- الحقول غير المعروفة في أي مستوى، والأسماء المتشابهة في حالة الأحرف.

## حقول المستوى الأعلى

| الحقل | مطلوب | المعنى |
|---|---|---|
| `schemaVersion` | نعم | يجب أن يكون `1`. |
| `name` | نعم | اسم الاختبار، غير فارغ. |
| `status` | نعم | `draft` (مسودة) أو `validated` (مُتحقَّق منه) (انظر أدناه). |
| `tags` | لا | نصوص فريدة غير فارغة؛ ويختار `fahis run --tag` بها ([مرجع سطر الأوامر](cli.md#fahis-run---tag)). |
| `platforms` | نعم | قائمة غير فارغة من منصات فريدة: `android` و`android-tv` و`ios` و`tvos` و`tizen` و`webos`. |
| `app` | نعم | معرّف تطبيق واحد بالضبط لكل منصة مُعلنة، ولا غيرها. |
| `requires` | لا | القدرات التي يحتاجها الاختبار: `tree` و`tap` و`long_press` و`fill` و`unicode_input` و`physical_swipe` و`logical_navigation` و`dpad` و`focus` و`screenshot` و`video` و`layout_direction` و`dom` و`app_install` و`app_reset` و`deep_link` (`open_link`) و`key_press` (`press_key` و`hide_keyboard`) و`media_push` (`add_media`) و`permissions` (`launch` مع `permissions`). يفشل التشغيل قبل أي خطوة إن أبلغ الهدف أن إحداها غير مدعومة. |
| `variables` | لا | اسم إلى قيمة نصية. |
| `secrets` | لا | اسم السر إلى اسم متغير البيئة. |
| `defaults` | لا | `actionTimeoutMs` و`waitTimeoutMs` (كل منهما من 0 إلى 120000، الافتراضي 10000)، و`pollMs` (من 50 إلى 5000، الافتراضي 200)، و`match` (الافتراضي: `textMatch` في المشروع، وافتراضيه `ar`)، و`foregroundGuardMs` (0 أو من 1000 إلى 60000، الافتراضي 3000؛ انظر [الاختبارات السلبية](negative-tests.md#حارس-الواجهة-الأمامية)). |
| `setup` | لا | `reset` (`none` الافتراضي، أو `clear_data`) و`launch` (الافتراضي `true`) و`locale` (انظر [لغة التطبيق](#لغة-التطبيق-setuplocale)). |
| `steps` | نعم | قائمة خطوات غير فارغة. |
| `finally` | لا | خطوات التنظيف. |
| `fingerprints` | لا | أدلة يسجلها المصدِّر لكل خطوة؛ ويجب أن تكون المفاتيح معرّفات خطوات. |
| `captures` | لا | أسماء الالتقاطات وقت التشغيل التي يملؤها `copy_text` (انظر [الالتقاط](#copy_text-والالتقاط)). فريدة، بالنمط `[A-Za-z_][A-Za-z0-9_]*`، وليست `app`، وليست أيضاً متغيراً أو سراً. |
| `expect` | لا | يعلن اختباراً سلبياً يجب أن يفشل (انظر [الاختبارات السلبية](negative-tests.md#الكتلة-expect)): `result: failed`، و`step` و`errorCode` و`messageContains` اختيارية. |

تعمل الاختبارات على أهداف هذه المنصات: `android` و`android-tv` و`ios` و`tizen`، عبر `fahis run` وجلسات MCP. ولكلٍّ منها حدوده:

- `android`: المحاكيات والأجهزة عبر adb، والهواتف الحقيقية على TestingBot ([TestingBot](testingbot.md)).
- `android-tv`: المحاكيات والأجهزة عبر adb؛ ولا توجد أهداف Android TV على TestingBot.
- `ios`: المحاكيات التي تبدأ أسماؤها بـ`fahis-` على جهاز macOS ([إعداد Apple](apple-setup.md))، وأجهزة iPhone الحقيقية على TestingBot. ولا يكون iPhone الموصول عبر USB هدفاً. وبعض لوحات المفاتيح لا يغلقها `hide_keyboard` ([لوحات مفاتيح iOS التي تبقى](#لوحات-مفاتيح-ios-التي-تبقى)).
- `tizen`: هدف المتصفح فقط، أي هدف `tizen` فيه `devtools`: يعمل تطبيق الويب في Chrome أو Chromium، ولا يعمل على تلفاز أبداً ([إعداد التلفاز](tv-setup.md#samsung-tizen-في-متصفح)). وواجهات Samsung البرمجية للتلفاز (`tizen.*` و`webapis.*`) غائبة في المتصفح؛ ضع بديلاً لها في `initScript`. ويُرفض هدف `tizen` محلي بلا `devtools` (تلفاز عبر `sdb`) بالرمز `UNSUPPORTED_CAPABILITY`.

يحوّل `fahis ecr replay` الأثر لـAndroid وiOS فقط، فلا يعمل إلا على أهداف Android وiOS ([إعادة تشغيل آثار Explore-Compile-Replay](ecr-replay.md)). ولا يشغّل العامل عن بُعد (`fahis worker serve`) إلا أجهزة Android وAndroid TV؛ ويستطيع `fahis run` و`fahis ecr replay` استخدام أهدافه، وترفضها MCP بالرمز `UNAVAILABLE_FEATURE` ([العمّال عن بُعد](workers.md)).

لا تعمل بعد: `tvos` و`webos` اسما منصتين صالحان في الملف، لكن `fahis run` وMCP ترفض هدفاً محلياً لأيٍّ منهما بالرمز `UNSUPPORTED_CAPABILITY` (رمز الخروج `3`): فمشغّل tvOS لم يُربط بها بعد، وأتمتة webOS معطّلة حتى يقتصر مفتّشها (inspector) على عنوان loopback ([مصفوفة الدعم](support-matrix.md)).

## المتغيرات والأسرار

- يُستبدل `${name}` في تمريرة واحدة في نص `fill` وقيم `text` و`name` في المحدّد (`value` و`contains` و`regex`) و`resourceId` و`accessibilityId` و`resourceIdRegex` و`accessibilityIdRegex` وسلاسل `expected` و`contains` و`regex` في الشرط و`url` و`appId` في `open_link` و`files` في `add_media` وقيم `arguments` النصية في `launch`. ويستبدل `fahis run --var name=value` متغيراً معلناً ([مرجع سطر الأوامر](cli.md#fahis-run---var)). لا يُعاد فحص النص المستبدَل أبداً، و`$${` تعطي `${` حرفياً، والاسم غير المعلن أو المشوّه خطأ. تطابق أسماء المتغيرات والأسرار النمط `[A-Za-z_][A-Za-z0-9_]*`؛ والاسم `app` محجوز. ولا يجوز أن تتجاوز القيمة بعد التوسيع 65536 بايتاً. ويعطي `${}` داخل وسيط نصاً؛ فاكتب الأعداد الصحيحة والقيم المنطقية حرفياً.
- يمثّل `$app` معرّف تطبيق المنصة. ولا يصح إلا كامل قيمة `appId` في `launch` و`terminate` و`open_link` و`clear_state`؛ ويستخدمه `open_link` و`clear_state` عند حذف `appId`.
- السر ليس قيمة في الملف أبداً. أعلن `secrets: { password: FAHIS_DEMO_PASSWORD }` واستخدم `secret: password` في `fill`. يجب أن يكون المتغير مضبوطاً عند تشغيل الاختبار (وإلا تفشل تلك المحاولة قبل أن تبدأ بالرمز `INVALID_INPUT`) ويجب أن يكون اسمه ضمن `allowedSecretEnv` في `fahis.config.json` (وإلا `POLICY_DENIED`). وتُزال قيم الأسرار من سجل التشغيل. ويمكن أن يكون السر وسيط تشغيل أيضاً: `arguments: { token: { secret: apiToken } }`.

## الخطوات

لكل خطوة `id` (بالنمط `[A-Za-z0-9][A-Za-z0-9_.-]{0,63}`، فريد عبر `steps` و`finally`) ومفتاح إجراء واحد بالضبط. الحقول الاختيارية: `description` و`platforms` (مجموعة جزئية غير فارغة من المنصات المعلنة؛ وغيابها يعني الكل) و`optional`.

| الإجراء | الحقول |
|---|---|
| `tap` | `target` |
| `long_press` | `target` و`durationMs` (من 100 إلى 5000، الافتراضي 600) |
| `fill` | `target`، وواحد بالضبط من `text` أو `secret`، و`replace` (الافتراضي `true`)، و`inputMode` (`auto` الافتراضي، `set_text`، `ime`) |
| `swipe` | `direction` (`left` أو `right` أو `up` أو `down`)، و`target` اختيارياً، و`distance` (من 0.1 إلى 0.9، الافتراضي 0.6)، و`durationMs` (من 50 إلى 5000، الافتراضي 300) |
| `navigate` | `target` و`direction` (`next` أو `back`)، و`forwardSwipe` اختيارياً (`left` أو `right`) |
| `press_dpad` | `key` (`UP` و`DOWN` و`LEFT` و`RIGHT` و`SELECT` و`BACK` و`HOME`؛ ومفاتيح الألوان `RED` و`GREEN` و`YELLOW` و`BLUE` على ويب التلفاز وAndroid وAndroid TV؛ وعلى Tizen فقط `MEDIA_PLAY` و`MEDIA_PAUSE` و`MEDIA_PLAY_PAUSE` و`MEDIA_STOP` و`MEDIA_FAST_FORWARD` و`MEDIA_REWIND` و`MEDIA_NEXT` و`MEDIA_PREVIOUS` و`IME_DONE` و`IME_CANCEL`؛ ويُرفض `HOME` على Tizen)، و`repeat` (من 1 إلى 20، الافتراضي 1) |
| `launch` | `appId` (إحدى قيم `allowedApps`، أو `$app`)، و`clearState` (منطقي)، و`permissions` (خريطة)، و`arguments` (خريطة، انظر [وسائط التشغيل](#وسائط-التشغيل)) |
| `terminate` | `appId` (إحدى قيم `allowedApps`، أو `$app`)؛ وهو `stopApp` في Maestro |
| `open_link` | `url` و`appId` (الافتراضي `$app`) |
| `press_key` | `key` (`enter` و`back` و`home` و`backspace` و`tab` و`search`)، و`repeat` (من 1 إلى 20، الافتراضي 1) |
| `hide_keyboard` | لا شيء |
| `erase_text` | `target` و`chars` (من 1 إلى 1000، اختياري) |
| `clear_state` | `appId` (الافتراضي `$app`) |
| `add_media` | `files` (من 1 إلى 10 مسارات) |
| `wait` | `predicate` و`timeoutMs` و`pollMs` و`stableForMs` (راجع [الانتظار والتحقق](waits-assertions.md)) |
| `assert` | `predicate` |
| `run_flow` و`repeat` | كتل من الخطوات (انظر [تدفق التحكم](#تدفق-التحكم)) |
| `copy_text` | `target` و`from` (`text` أو `name`) و`into` (التقاط معلن) |
| `measure_response` | `keys` و`presses` و`cpuSlowdown` و`limitMs` و`in` (انظر [قياس السرعة على ويب التلفاز](#قياس-السرعة-على-ويب-التلفاز)) |
| `measure_layers` | `maxLayers` (انظر [قياس السرعة على ويب التلفاز](#قياس-السرعة-على-ويب-التلفاز)) |

كل خطوة `tap` أو `long_press` أو `fill` أو `erase_text` أو `copy_text` أو `wait`، وكل `swipe` له `target`، تقبل أيضاً `skipIfAbsent` و`absentTimeoutMs`. ويقبل `swipe` كذلك `until` و`maxSwipes` ([الانتظار والتحقق](waits-assertions.md#السحب-حتى-الظهور)). لكل خطوة مفتاح إجراء واحد بالضبط؛ ومفتاحا الكتلتين و`copy_text` و`measure_response` و`measure_layers` يمنعان وجود مفتاح إجراء معهما.

الهدف `target` في الملف هو `selector:` فقط (فالمرجع `ref` يخص جلسة واحدة ويُرفض). يحتاج المحدّد إلى واحد على الأقل من `resourceId` أو `resourceIdRegex` أو `accessibilityId` أو `accessibilityIdRegex` أو `role` أو `text` أو `name` أو `label`:

```yaml
selector:
  role: button
  text:
    value: "تسجيل الدخول"  # أو contains: "..." أو regex: "..." (واحد من الثلاثة)
    match: exact           # ar (الافتراضي) أو exact أو nfc أو ar-search أو ar-legacy
  state:
    enabled: true          # checked وenabled وfocused وselected وvisible
  within:
    accessibilityId: login-form
```

يطابق `label` عنصرًا يطابق نصُّه **أو** اسمُه (التسمية التي تقرؤها أدوات الإتاحة، أو التلميح في حقل الإدخال) القيمةَ، كما يفعل `text` في Maestro. وإذا كانت كل العناصر المطابقة عنصرَ تحكم واحدًا مع تسميته (كلٌّ منها داخل الذي قبله) استُخدم أعمقها؛ أما العناصر المتجاورة فتبقى مطابقة ملتبسة.

قيم `role` الصالحة هي `button` و`input` و`text` و`heading` و`link` و`checkbox` و`radio` و`switch` و`image` و`list` و`list_item` و`scroll_container` و`container`.

تُطبَّق `defaults.match` على كل قيمة `text` و`name` وكل شرط `text` لا يضبط `match`؛ وبدونها يُطبَّق `textMatch` في المشروع، وبدونه `ar`. و`resourceIdRegex` و`accessibilityIdRegex` نمطا RE2 مثبَّتان للمعرّفات، ولا يُجمعان مع `resourceId` أو `accessibilityId` في المحدّد نفسه. راجع [ملفات المطابقة العربية](arabic-profiles.md).

### مفاتيح وسائط Tizen

على هدف Tizen يرسل `press_dpad` أيضاً مفاتيح الوسائط (`MEDIA_PLAY` رمزه 415 و`key` فيه `MediaPlay`؛ والجدول الكامل في [توافق التلفاز](tv-compatibility.md#أهداف-متصفح-tizen-المفاتيح-والنص-والتركيز)). وترفضها المنصات الأخرى بالرمز `UNSUPPORTED_CAPABILITY`. ويقبل `press_key` على Tizen `enter` و`back` و`backspace` و`tab` فقط. ومفتاحا Done وCancel في لوحة مفاتيح تلفاز Samsung (`IME_DONE` و`IME_CANCEL`) موصوفان في [توافق التلفاز](tv-compatibility.md#لوحة-مفاتيح-تلفاز-samsung-done-وcancel).

```yaml fahis
schemaVersion: 1
status: validated
name: Tizen media keys
platforms: [tizen]
app:
  tizen: FahisDemo0.demoweb
setup:
  reset: none
  launch: true
steps:
  - id: focus
    wait: {predicate: {kind: focused, selector: {resourceId: card-1}}}
  - id: play
    press_dpad: {key: MEDIA_PLAY}
  - id: check
    assert: {predicate: {kind: text, selector: {resourceId: last-key-name}, expected: MediaPlay, match: exact}}
```

### قياس السرعة على ويب التلفاز

**يُقاس في متصفح لا على تلفاز.** تُقاس الأرقام في متصفح على حاسوب، لا على تلفاز. هي للمقارنة بين نسختين من تطبيقك؛ وليست سرعة التلفاز.

تقيس السرعةَ خطوتان. تضغط `measure_response` مفاتيح وتبيّن كم تستغرق الصفحة لتستجيب لكل مفتاح. وتقرأ `measure_layers` طبقات المتصفح، وهي الأسطح التي يركّبها في الصورة، وتعدّها. وتعمل الخطوتان على هدف `tizen` يحدد `devtools` فقط؛ وأي هدف آخر يفشل بالرمز `UNSUPPORTED_CAPABILITY` قبل الخطوة الأولى. وهما في YAML فقط، لا في MCP، ويرفضهما `skipIfAbsent` و`finally`. ومع `optional: true` و`--allow-optional` تُتخطّيان على هدف لا يستطيع القياس.

| الخطوة | الحقل | القاعدة |
|---|---|---|
| `measure_response` | `keys` | مطلوب. من 1 إلى 4 مفاتيح من مفاتيح `press_dpad` دون تكرار، ما عدا `HOME`. |
| | `presses` | من 5 إلى 50، والافتراضي 10. عدد الضغطات المسجَّلة لكل مفتاح في الجولة. |
| | `cpuSlowdown` | عدد صحيح من 1 إلى 10، والافتراضي 1. |
| | `limitMs` | عدد صحيح من 50 إلى 2000، اختياري. ما دون 50 يُرفض لأن الإطار الواحد نحو 17 مللي ثانية؛ و2000 هو الزمن الذي تُعدّ بعده الضغطة بلا استجابة. |
| | `in` | محدِّد اختياري: يراقب عنصراً واحداً بدل الصفحة كلها. |
| `measure_layers` | `maxLayers` | عدد صحيح من 1 إلى 10000، اختياري. و`measure_layers: {}` صالح. |

```yaml fahis
schemaVersion: 1
status: validated
name: Speed of the card row
platforms: [tizen]
app:
  tizen: FahisDemo0.demoweb
setup:
  reset: none
  launch: true
steps:
  - id: move-speed
    measure_response:
      keys: [LEFT, RIGHT]
      presses: 10
      cpuSlowdown: 4
      limitMs: 150
      in: {resourceId: cards}
  - id: home-layers
    measure_layers: {maxLayers: 40}
```

**ما الرقم.** الزمن يبدأ من لحظة وصول المفتاح إلى الصفحة، ويشمل المدة التي ينتظرها المفتاح والصفحة مشغولة، وينتهي بانتهاء عمل الصفحة على أول إطار يظهر فيه تغيير. وهو ليس الرسم النهائي على الشاشة، ولا يشمل محتوى يُحمَّل بعد ذلك. ويعرض كل مفتاح الوسيط، وأسرع ضغطة وأبطأها، والـ80% الوسطى.

**ما يجب معرفته قبل أن تثق بالرقم:**

- **يُقاس في متصفح لا على تلفاز.** هو Chrome أو Chromium على حاسوب، مع إبطاء المعالج عند الطلب. استخدم الأرقام للمقارنة بين نسخ قيست بالطريقة نفسها.
- **الصفحة التي تتغير من تلقاء نفسها لا تعطي رقماً.** قبل أول ضغطة لكل مفتاح، وقبل الضغطة التي تلي "بلا استجابة"، ينتظر فاحِص 3 ثوانٍ بلا تغيير، وبحد أقصى 10 ثوانٍ. وقبل بقية الضغطات ينتظر 500 مللي ثانية بلا تغيير، وبحد أقصى 5 ثوانٍ. فإن لم يبلغ هذا السكون فشلت الخطوة بالرمز `PRECONDITION_FAILED` ولا يظهر رقم. ولهذا تُرفض ساعة تعرض الثواني: استخدم `in` على الجزء من الصفحة الذي يجيب عن المفتاح.
- **الجولة التي فيها أي "بلا استجابة" لا تُعرض فيها أزمنة لأي مفتاح**، بل العدّادات فقط. لا تُكتب الأزمنة الخمسة في `run.json`، ويعرض HTML وMarkdown الرمز `–`، لأن تغييراً متأخراً قد يعود إلى ضغطة أخرى.
- **"بلا استجابة"** تعني ثانيتين بلا أي تغيير. وضغطة المفتاح الأولى غير مسجَّلة، لكنها تُحتسب أيضاً إن بقيت بلا استجابة. تفشل الخطوة بالرمز `ASSERTION_FAILED` وتسمّي المفتاح، مثلاً `LEFT: no response within 2 s in 3 of 3 presses`، وبعد 3 لمفتاح واحد تتوقف الجولة.
- **تغيير يحدث مرة واحدة، بالمصادفة، في الثانيتين بعد ضغطة قد يُؤخذ جواباً عنها.** والوسيط في عدة ضغطات يُخفي حالة واحدة كهذه؛ أما المفتاح الميت فيحتاج إليها في كل ضغطة. ويحدث الشيء نفسه حين يستجيب مفتاح في الإحماء ثم يموت، بجوار مفتاح يصل محتواه متأخراً من 0.5 إلى 2 ثانية. ويضيّق `in` الحالتين.
- **استخدم `in` في صفحة تتغير من تلقاء نفسها:** ساعة أو عارض شرائح متحرك أو دائرة تدور أو مؤشر نص يومض.

#### اختيار الحد

1. شغّل الخطوة دون `limitMs` واقرأ وسيط كل مفتاح.
2. اجعل الحد الوسيطَ المعتاد زائد 17 مللي ثانية أو زائد 20%، أيهما أكبر، وألّا يقل عن 50 مللي ثانية.
3. قِس بالطريقة نفسها دائماً: الجهاز نفسه والمتصفح نفسه و`cpuSlowdown` نفسه. الأرقام من إعدادات مختلفة لا تُقارَن.

الوسيط الذي يساوي `limitMs` أو يقل عنه ينجح. وإذا تجاوز مفتاح الحد ضغط فاحِص الجولة كلها مرة ثانية وحكم على المفاتيح التي تجاوزته فقط. وتجاوزه مرتين يفشل الخطوة بالرمز `ASSERTION_FAILED` (`RIGHT: median 132.4 ms, then 129.8 ms; the limit is 100 ms`). وتجاوزه مرة واحدة ينجح مع التحذير `close to the limit`. والحد الموضوع عند الوسيط نفسه ينتج تحذيراً كثيراً؛ فأبقِ الهامش أعلاه.

#### إبطاء المعالج

يُبطئ `cpuSlowdown` سكربت الصفحة. ويفحص فاحِص الإبطاء الحقيقي داخل الصفحة، ويعرض التقرير الرقمين: "المطلوب 4×، والمقيس 2.3×". وإن كان المقيس أقل من 1.25× مرتين فشلت الخطوة بالرمز `UNSUPPORTED_CAPABILITY`. وإن كان أقل من 75% من المطلوب استمرت الخطوة مع تحذير. وإن كان أكثر من 125% من المطلوب (أكثر من 5× لـ4×) استمرت الخطوة مع تحذير أيضاً: الأوقات أطول منها عند الإبطاء المطلوب. و`cpuSlowdown: 1` لا يُبطئ شيئاً.

#### `in`: مراقبة عنصر واحد

يأخذ `in` محدِّداً. فيسأل فاحِص هل تغيّر ذلك العنصر أو شيء بداخله. وما يجب معرفته:

- لا يجد `in` إلا عنصراً يدرجه فاحِص. والحاوية التي لا نص فيها ولا اسم (`aria-label`) ولا دور قائمة تعطي `ELEMENT_NOT_FOUND`. فسمِّ واحداً، أو استخدم أباً يدرجه فاحِص.
- يُرفض بالرمز `UNSUPPORTED_CAPABILITY` إن كان العنصر canvas أو video أو iframe أو object أو embed أو يحوي أحدها، وبالرمز `PRECONDITION_FAILED` إن زاد على 500 عنصر.
- ولا يرى تغييراً أحدثته قاعدة في ورقة أنماط وحدها أو `element.animate()`: فهذا يعطي "بلا استجابة". أما انتقال التركيز فيراه، حتى حين لا يغيّر الشكلَ إلا قاعدة `:focus`.

#### قواعد أخرى لـ`measure_response`

- **يجب أن يصل المفتاح إلى نافذة الصفحة نفسها.** يُرفض المفتاح إذا كان التركيز في إطار (frame)، أو إذا أوقفته الصفحة قبل أن يقيسه فاحِص، لأن مدة انتظاره تصبح مجهولة.
- **تتناوب المفاتيح** (الأول ثم الثاني ثم الأول …). اقرن كل مفتاح بعكسه حتى لا يبلغ التركيز نهاية صف: فالمفتاح الذي لا يستطيع تحريك شيء يُقرأ "بلا استجابة". ويُضغط أول مفتاح في `keys` أولاً، فابدأ بمفتاح يستطيع التحريك من موضع التركيز (في صف من اليمين إلى اليسار يبدأ ببطاقته الأولى: `[LEFT, RIGHT]`).
- **المدة:** نحو 0.75 ثانية لكل ضغطة من كل مفتاح، زائد 3 ثوانٍ لكل مفتاح، وتتضاعف حين تجري جولة ثانية. أربعة مفاتيح مع 50 ضغطة تتجاوز الدقيقتين الافتراضيتين، فارفع `--timeout` ([مرجع CLI](cli.md)).

#### الطبقات: `measure_layers`

لا تضغط `measure_layers` أي مفتاح. تعدّ كل الطبقات والطبقات التي تُرسم، وتسرد أكبر 10 منها بمقاسها وذاكرتها التقديرية وأسباب المتصفح والوسم والمعرّف والأصناف. ولا يُخزَّن نص من الصفحة. والذاكرة مقاس المتصفح ضرب 4 بايت، وهي تقدير. والطبقة بلا مقاس التي يقول المتصفح إنها تُرسم تُعدّ ولا تُدرج بين أكبر 10. ويقارن `maxLayers` الطبقات التي تُرسم، و**يخص إصداراً واحداً من المتصفح**: فالصفحة نفسها تعطي أعداداً أخرى في إصدارات أخرى، فأعد ضبطه حين يتغير المتصفح.

فُحص على Chrome 159 وChromium 63، لا على تلفاز. وما يعرضه التقرير لهاتين الخطوتين في [التقارير](reports.md#زمن-الاستجابة-والطبقات)؛ وحدود أهداف المتصفح في [توافق التلفاز](tv-compatibility.md#أهداف-متصفح-tizen-المفاتيح-والنص-والتركيز).

### التنظيف (`finally`)

يقبل `finally` الإجراءين `terminate` و`press_dpad` فقط. تُنفَّذ هذه الخطوات بعد كل محاولة مهما حدث، ضمن ميزانية خاصة بها مدتها 15 ثانية، ولا تستبدل فشلاً سابقاً أبداً. وإن فشلت إحداها بينما كانت المحاولة ناجحة تصبح المحاولة `infrastructure_error`.

### الإجراءات الجديدة

| الإجراء | ماذا يفعل | Android | محاكي iOS |
|---|---|---|---|
| `open_link` | يفتح رابطاً في التطبيق `appId` (تطبيق مسموح). يبلغ الرابط 2048 بايتاً كحد أقصى، وله مخطط (scheme) وبلا مسافات؛ والمخططات `file` و`content` و`javascript` و`intent` و`data` مرفوضة. | `am start -W -a android.intent.action.VIEW -d URL APP`؛ سطر `Error:` هو `DRIVER_ERROR` | `xcrun simctl openurl` |
| `press_key` | يضغط مفتاح نظام `repeat` مرة. وعلى Android [قد ترسل ضغطة Enter النموذج مرتين](#ضغطة-enter-ترسل-مرتين-على-android). | `enter` و`back` و`home` و`backspace` و`tab` و`search` | `home` و`enter` و`backspace` و`tab` (وعلى هواتف iPhone الحقيقية في TestingBot يحتاج `backspace` إلى حقل نصّي عليه التركيز وإلا فـ `PRECONDITION_FAILED`؛ راجع [TestingBot](testingbot.md#9-الفروق-في-الإمكانات-عن-المحاكي-المحلي))؛ و`back` و`search` هما `UNSUPPORTED_CAPABILITY` |
| `hide_keyboard` | يُخفي لوحة المفاتيح الظاهرة على الشاشة إن وُجدت، ولا يفعل شيئًا إن لم تكن ظاهرة، فلا يغادر الشاشة أبدًا. وفي Android يفشل إذا بقيت اللوحة ظاهرة بعد الرجوع. وفي iOS يستخدم زر Done أو Hide keyboard الوحيد في الشريط الذي يضعه التطبيق فوق اللوحة (شريط لوحة المفاتيح في SwiftUI أو `inputAccessoryView` في UIKit)، وإلا فمفتاح Done أو Hide في اللوحة نفسها، فيحدث ما يربطه التطبيق بذلك الزر. ولا يُنقر أبدًا زر Done الخاص بالصفحة نفسها. [وتبقى اللوحة التي ليس لها مفتاح كهذا](#لوحات-مفاتيح-ios-التي-تبقى) ظاهرة (ولا يُضغط Return أبدًا): تنجح الخطوة مع التحذير `keyboard still shown` في `run.json` والتقرير، ويفشل بعدها `tap` أو `long_press` على نقطة تحت اللوحة بالخطأ `PRECONDITION_FAILED`. وكثيرًا ما يغيب العنصر الذي تحت تلك اللوحة عن شجرة إمكانية الوصول: فإذا لم تجد خطوة `tap` أو `long_press` أو `fill` أو `erase_text` لاحقة هدفها فشلت بالخطأ `ELEMENT_NOT_FOUND`، وتضيف رسالتها أن لوحة مفاتيح ظاهرة على الشاشة وأن الهدف قد يكون تحتها. | ضغطة رجوع واحدة، فقط واللوحة ظاهرة | نقرة على Done أو Hide keyboard في الشريط فوق اللوحة، وإلا فإخفاء لوحة WDA بهذين المفتاحين (لا Return أبدًا) |
| `erase_text` | بدون `chars` يمسح الحقل؛ ومع `chars` ينقر عليه وينتقل إلى النهاية ويحذف هذا العدد من المحارف. يحتاج قدرة `fill`. | مسح العنصر / مفتاح الحذف | مسح العنصر / backspace |
| `clear_state` | يمسح بيانات التطبيق (`pm clear`). يحتاج `app_reset`؛ ويجب أن يكون التطبيق في `allowedApps`. | مدعوم | مدعوم: يعيد تثبيت التطبيق (تُمحى البيانات والإعدادات والأذونات، وتبقى عناصر سلسلة المفاتيح) |
| `launch` مع `clearState: true` | يمسح البيانات أولاً ثم يشغّل. | مدعوم | مدعوم (كما في `clear_state`) |
| `launch` مع `permissions` | يمنح (`allow`) أو يسحب (`deny`) أو يعيد إلى «لم يُسأل» (`unset`) قبل التشغيل: `location` و`camera` و`microphone` و`photos` و`notifications` و`contacts` و`calendar`. الإذن الذي لم يعلنه التطبيق يُتجاهل ويُسجَّل تحذيراً. | `pm grant` / `pm revoke`؛ و`unset`: `pm revoke` ثم `pm clear-permission-flags … user-set user-fixed` | `simctl privacy grant\|revoke\|reset`؛ و`notifications` هو `UNSUPPORTED_CAPABILITY` |
| `launch` مع `arguments` | يمرّر من 1 إلى 32 قيمة إلى التطبيق: نصوصاً أو أعداداً صحيحة أو قيماً منطقية أو أسراراً. ويبدأ التطبيق دائماً من جديد. | إضافات Intent على نشاط الإطلاق: `am start -W -S` مع `--es` / `--ei` (أو `--el` لما يتجاوز 32 بتاً) / `--ez` | `simctl launch --terminate-running-process` والوسائط `-key value` |
| `add_media` | ينسخ من 1 إلى 10 ملفات (`jpg` و`jpeg` و`png` و`gif` و`webp` و`mp4` و`mov`؛ كل منها 50 MiB كحد أقصى) إلى معرض الجهاز. المسارات نسبية لمجلد ملف الاختبار ولا تخرج منه؛ ويجب أن يوجد كل ملف عند التحقق من الملف. | `adb push` إلى `/sdcard/Pictures/Fahis/` ثم فحص الوسائط | `xcrun simctl addmedia` |

الخطوة التي لا يدعم الهدف قدرتها تُفشل المحاولة قبل تنفيذ أي خطوة، كسائر الخطوات، إلا إن كانت `optional` ومُرِّر `--allow-optional`. وكل إجراء معدِّل يلتزم بسياسة `allowedApps`. و`terminate` هو `stopApp` في Maestro.

```yaml
- id: add-photo
  add_media:
    files: [fixtures/shirt.jpg]
```

العمليات نفسها موجودة في [MCP](mcp.md#الإجراءات-الجديدة) بالحقول نفسها (ومسارات `add_media` هناك نسبية لمجلد المشروع).

#### لوحات مفاتيح iOS التي تبقى

معظم لوحات مفاتيح iPhone، مثل لوحة الأرقام، ليس فيها مفتاح وظيفته إغلاقها فقط. يترك `hide_keyboard` اللوحة ظاهرة، مع التحذير `keyboard still shown`، عندما:

- لا يوجد مفتاح Done أو Hide keyboard في اللوحة ولا في الشريط الذي فوقها؛
- تكون تسمية المفتاح في الشريط مختلفة: لا يُتعرَّف إلا على `Done` و`Hide keyboard` و`تم` و`إخفاء لوحة المفاتيح` (دون فرق بين الأحرف الكبيرة والصغيرة)، لأن زرًا مثل `Next` أو `Submit` قد يفعل أكثر من إغلاق اللوحة؛
- يكون في الشريط مفتاحان من هذا النوع بالمعنى نفسه، أو يرسم التطبيق الشريط بنفسه كجزء من الصفحة.

ما يمكنك فعله: انقر زر التطبيق نفسه بخطوة `tap` إن كانت تسميته مختلفة، أو أضف في التطبيق زر Done إلى شريط لوحة المفاتيح، أو ضع الزر التالي فوق اللوحة. وإذا كان الضغط على Return آمنًا في ذلك النموذج فاضغطه بنفسك بخطوة `press_key: {key: enter}`؛ ولوحة الأرقام ليس فيها مفتاح Return.

#### مفتاح Return في لوحة مفاتيح iPhone

نماذج كثيرة لا تُرسَل إلا بالمفتاح الأزرق أو الرمادي أسفل لوحة مفاتيح iPhone. ويتبع اسمه الحقل: Done أو Go أو Search أو Send أو Return. ما دامت اللوحة ظاهرة، انقر هذا المفتاح بخطوة `tap` بمعرّفه، وهو يبدأ بحرف كبير:

```yaml
- id: type-query
  fill: {target: {selector: {accessibilityId: search-field}}, text: "shoes"}
- id: send-query
  tap: {target: {selector: {accessibilityId: Search}}}
```

- المعرّفات هي `Done` و`Go` و`Search` و`Send` و`Return`. لا تستعمل التسمية: تسمية المفتاح في اللوحة بأحرف صغيرة (`done`)، فلا يجده `{role: button, label: {value: Done}}` وتنتهي الخطوة بالخطأ `ELEMENT_NOT_FOUND`. وهذا المحدّد يجد زر Done الخاص بالتطبيق، حتى واللوحة ظاهرة.
- إذا كان لعنصر في التطبيق المعرّف نفسه فالمحدّد يطابق الاثنين. أعطِ عنصر التطبيق معرّفاً آخر، أو استعمل `press_key`.
- لا تضع `hide_keyboard` قبل النقر. إذا أغلقت اللوحة اختفى المفتاح معها. وإذا بقيت اللوحة، كما يحدث عادةً مع Go وSearch وSend وReturn، يُرفض النقر بالخطأ `PRECONDITION_FAILED`. وفي الحقل الذي مفتاحه Done قد تضغط `hide_keyboard` هذا المفتاح نفسه.
- عندما يكون اتجاه التطبيق من اليمين إلى اليسار (كالعربية) قد لا يذكر iOS المفتاح في ما يعطيه عن الشاشة مع أنه ظاهر عليها، ويذكر بدلاً منه المفتاح الذي في الطرف الآخر من الصف (معرّفه `more`) مرتين. ولا فرق في ذلك بين لوحة مفاتيح عربية وإنجليزية. عندئذ تفشل الخطوة بالخطأ `ELEMENT_NOT_FOUND`، وتذكر الرسالة `press_key` بالمفتاح `enter`، إلا إذا كان لعنصر في التطبيق المعرّف نفسه فيُنقر ذلك العنصر. في التطبيقات التي اتجاهها من اليمين إلى اليسار استعمل `press_key: {key: enter}`، وأضف بعدها تحققاً مما يجب أن يغيّره المفتاح.
- الطريقة الأخرى، وهي الأولى بالتجربة، هي `press_key: {key: enter}`: لا تحتاج إلى العثور على المفتاح. وعلى iPhone Duo في TestingBot تعمل في الحقول ونماذج الويب، لكنها لا تصل إلى تطبيق يستمع إلى ضغطات لوحة مفاتيح فعلية ([TestingBot](testingbot.md#9-الفروق-في-الإمكانات-عن-المحاكي-المحلي)).

أُثبت على TestingBot بتطبيق يعدّ ما يصله: المفاتيح الخمسة على iPhone 16 (iOS 26.5) وiPhone SE 2022 (17.5) وiPhone Air (27.2)، وكذلك مع زر Done خاص بالتطبيق على الشاشة. وفي التطبيقات التي اتجاهها من اليسار إلى اليمين ذكر iOS المفتاح دائماً، وكذلك على iPhone 18 Pro (27.2). ومع لوحة مفاتيح عربية تبقى المعرّفات نفسها (`Done` و`Go`) وتتغير التسميات فقط (`تم` و`اذهب`): نجح النقر بالمعرّف على iPhone 13 Pro (27.0) والتطبيق بالإنجليزية. وعندما كان التطبيق بالعربية (`testingbot.locale: ar`) وانتقل التركيز بين الحقول بالنقر، غاب المفتاح في كل الاختبارات على iPhone 17 (27.0) وiPhone 17e وiPhone Air (27.2)، بلوحة مفاتيح إنجليزية أو عربية، ووصلت `press_key: {key: enter}` إلى التطبيق كل مرة. وعندما مُلئت الحقول واحداً بعد الآخر نجح النقر بالمعرّف على iPhone Air وiPhone 15 Pro Max (26.6)، وفشلت نقرة واحدة على iPhone 16 (26.5). وعلى iPhone SE 2022 (17.5) ذكر iOS المفتاح بالعربية أيضاً. ولم تُفحص المحاكيات ولا iOS 18.

#### ضغطة Enter ترسل مرتين على Android

على Android تضغط `press_key: {key: enter}` مفتاح Enter نفسه كما تفعل لوحة مفاتيح فعلية، وليست زر الإجراء (Done أو Search أو Go) في لوحة المفاتيح الظاهرة على الشاشة. وفي حقل النص يستدعي Android مستمع التطبيق `OnEditorActionListener` عند نزول المفتاح، ثم مرة ثانية عند رفعه إذا أعاد المستمع `true`. فالتطبيق الذي يرسل النموذج في كل استدعاء يرسله مرتين، كطلبَي تسجيل دخول مثلاً، وقد يُفشل الثاني تسجيل الدخول. و`SearchView` في Android نفسه يفعل ذلك أيضاً. ويحدث هذا دون فاحِص كذلك، ولا يمنعه إخفاء لوحة مفاتيح الهاتف أو إظهارها ولا `inputMode`.

- في الاختبار: انقر زر النموذج نفسه بـ`tap` بدلاً من ضغط Enter. وإن كانت لوحة مفاتيح ظاهرة على الشاشة تغطي الزر فاستخدم `hide_keyboard` أولاً.
- في التطبيق: أبقِ فحص `actionId` في المستمع كما هو، ليظل زر Next ينقل إلى الحقل التالي. وفي الإجراءات التي ترسل النموذج، أرسله فقط حين يكون `event` هو `null` (زر لوحة المفاتيح الظاهرة على الشاشة) أو يكون أول نزول للمفتاح (`event.getAction() == KeyEvent.ACTION_DOWN && event.getRepeatCount() == 0`، لأن إبقاء Enter مضغوطاً يكرر النزول)، وأعد `true` لأحداث Enter الأخرى أيضاً. وهذا يصلح الأمر أيضاً لمن يستخدم لوحة مفاتيح فعلية. أما `SearchView` فلا يمرر `event` إلى مستمع البحث، فاستخدم معه `tap`؛ ولا يظهر زر الإرسال فيه إلا إذا استدعى التطبيق `setSubmitButtonEnabled(true)`.

ولا يرسل فاحِص إجراء الحقل بدلاً من المفتاح، لأن بعض التطبيقات التي تستمع إلى مفتاح Enter نفسه، ونماذج الويب ذات الحقول المتعددة، لن تصلها ضغطة Enter عندئذ.

### وسائط التشغيل

تبدأ `launchApp: arguments` في Maestro التطبيق بخريطة قيم يستطيع قراءتها عند الإقلاع. وتقبل الخطوة `launch` في فاحِص الخريطة نفسها:

- تطابق المفاتيح النمط `[A-Za-z_][A-Za-z0-9_.]*` وطولها 128 بايتاً كحد أقصى، فيصح `com.example.EXTRA_ID`. والعدد من 1 إلى 32 مدخلاً.
- القيمة نص (4096 بايتاً كحد أقصى، بلا محارف تحكم) أو عدد صحيح (64 بتاً، بلا كسر) أو قيمة منطقية أو `{secret: name}`.
- يُستبدل `${}` في القيم النصية.
- يُوقَف التطبيق أولاً إن كان يعمل (و`launchApp` في Maestro توقفه أيضاً)، فتصل القيم دائماً إلى بدء جديد.
- يمرّرها Android إضافاتِ Intent. اقرأها بـ `getIntent().getStringExtra(key)` و`getIntExtra` (أو `getLongExtra` للقيم التي تتجاوز 32 بتاً) و`getBooleanExtra`.
- وتمرّرها محاكيات iOS وسائطَ تشغيل. اقرأها بـ `UserDefaults.standard.string(forKey:)` و`integer(forKey:)` و`bool(forKey:)`، أو من `ProcessInfo.processInfo.arguments` (`-key` ثم `value`).

يفتح فاحِص دائماً نشاط الإطلاق في التطبيق: ولا يُدعم تسمية نشاط آخر في Android، لأن `allowedApps` تسمح بتطبيقات لا بأنشطة، ولا مقابل لذلك في iOS.

لا تقبل `setup` الحقل `arguments`: اكتب `setup: { launch: false }` وابدأ بخطوة `launch`.

لا تظهر القيم أبداً في `run.json` ولا في السجلات ولا في رسائل الخطأ؛ ويُقرأ السر عند تنفيذ الخطوة ويُزال من سجل التشغيل. وعلى الجهاز والمضيف تكون القيم وسائط أوامر (`adb shell` و`xcrun simctl`) ما دام التشغيل جارياً.

```yaml fahis
schemaVersion: 1
name: Open a feed by id
status: validated
platforms: [android, ios]
app:
  android: com.example.podcasts
  ios: com.example.podcasts
variables:
  feedId: "42"
secrets:
  apiToken: PODCASTS_API_TOKEN
setup:
  launch: false
steps:
  - id: open-feed
    launch:
      appId: "$app"
      arguments:
        com.example.EXTRA_FEED_ID: "${feedId}"
        page: 2
        offline: true
        token:
          secret: apiToken
  - id: feed-title
    assert:
      predicate:
        kind: visible
        selector:
          accessibilityId: feed-title
```

## لغة التطبيق (`setup.locale`)

يضبط `setup.locale` لغة التطبيق (وسم BCP-47 مثل `ar` أو `ar-SA` أو `en`) قبل تشغيل التطبيق. يطبّقها فاحِص بعد `setup.reset: clear_data` وقبل `launch`، فيبدأ التطبيق الذي مُسحت بياناته بتلك اللغة. وهي تعمل على `android` (Android 13 / API 33 أو أحدث، عبر إعداد لغة التطبيق) وعلى محاكيات `ios`؛ وعلى Android أقدم تفشل بالرمز `UNSUPPORTED_CAPABILITY` مع رسالة تذكر مستوى API، ويرفضها `validate` لأي منصة أخرى.

على Android تبقى اللغة مضبوطة للتطبيق بعد انتهاء الاختبار (استعمل `locale: en` للعودة)، وعلى iOS تسري على ذلك التشغيل فقط. ومع `start_session` في MCP و`launch: false` تسري اللغة على التشغيل التالي.

الفحص نفسه بالإنجليزية وبالعربية، في ملف لكل لغة:

```yaml fahis
schemaVersion: 1
name: Settings title in English
status: validated
platforms: [android]
app:
  android: de.danoeh.antennapod.debug
setup:
  reset: clear_data
  locale: en
steps:
  - id: open-settings
    tap:
      target:
        selector:
          text:
            value: "Settings"
  - id: settings-title
    assert:
      predicate:
        kind: text
        selector:
          resourceId: toolbar-title
        expected: "Settings"
```

```yaml fahis
schemaVersion: 1
name: Settings title in Arabic
status: validated
platforms: [android]
app:
  android: de.danoeh.antennapod.debug
setup:
  reset: clear_data
  locale: ar
steps:
  - id: open-settings
    tap:
      target:
        selector:
          text:
            value: "الإعدادات"
  - id: settings-title
    assert:
      predicate:
        kind: text
        selector:
          resourceId: toolbar-title
        expected: "الإعدادات"
```

عبر MCP تأتي اللغة نفسها من `start_session` مع `locale` ([خادم MCP](mcp.md)).

## تدفق التحكم

تدفق التحكم متاح في اختبارات YAML فقط، وليس في MCP: الجلسة استكشاف لوكيل واحد، أما الملف فيجب أن يبقى قابلاً للفحص قبل تشغيله. كل كتلة محدودة، وما تفعله مسجَّل خطوة بخطوة.

### التدفقات (`run_flow`)

يشغّل `run_flow` قائمة خطوات، إما داخلية (`steps`) أو من ملف تدفق (`file` مع `params`). واحد بالضبط من `file` و`steps`. ويجعل الشرطُ `when` الكتلةَ مشروطة.

يُسمّى ملف التدفق `*.fahis-flow.yaml` (أو `.yml`). يُحلَّل بالصرامة نفسها كالاختبار، ولا يجمعه `fahis run` اختباراً أبداً:

```yaml
schemaVersion: 1
kind: flow
name: Log in
params:
  user: {}                 # required
  password: {default: ""}  # optional, with a default
steps:
  - id: type-user
    fill:
      target:
        selector:
          accessibilityId: user-name
      text: "${user}"
```

ويستدعيه اختبار هكذا:

```yaml
- id: login
  run_flow:
    file: flows/login.fahis-flow.yaml
    params:
      user: "${userName}"
    when:
      absent:
        resourceId: home-title
```

- `file` نسبي للملف المستدعي ويجب أن يبقى داخل مجلد المشروع (فالروابط الرمزية و`..` لا تخرجه). ويجوز لملف أن يستدعي آخر؛ والدورة مرفوضة مع سلسلة الأسماء. بحد أقصى 100 ملف تدفق لكل اختبار.
- `params` نصوص. المعامل بلا `default` مطلوب؛ والاسم الذي لا يعلنه التدفق مرفوض. داخل التدفق يكون `${name}` المعامل أولاً، ثم متغيرات الاختبار والتقاطاته. ولا يجوز لمعامل أن يعيد اسم متغير أو التقاط أو `app`. ولا يُسمح بـ `params` مع `steps` الداخلية.
- لـ `when` مفتاح واحد بالضبط: `visible: <selector>` (العنصر على الشاشة الآن)، أو `absent: <selector>` (لا عنصر يطابق الآن)، أو `platform: [android]` (يعمل الاختبار على إحدى هذه المنصات). يُفحص الشرط مرة واحدة، على مراقبة جديدة، بلا انتظار. والشرط الكاذب يجعل الكتلة `skipped` (السبب `when_false`).
- معرّفات الخطوات فريدة داخل كل قائمة، لا عبر الملف كله.

### `repeat`

```yaml
- id: open-closet
  repeat:
    times: 5                 # required, 1 to 100
    while:                   # optional predicate, checked before each pass
      kind: absent
      selector:
        resourceId: closet-fab
    steps:
      - id: tap-tab
        tap:
          target:
            selector:
              text:
                value: "دولابي"
```

يشغّل `repeat` خطواته حتى `times` مرة. ومع `while` يفحص الشرط على مراقبة جديدة قبل كل تمريرة ويتوقف حين لا يعود متحققاً. والخطوة الفاشلة في الداخل تنهي الكتلة فاشلة. وتسجّل نتيجة الكتلة `iterations` و`stopReason` (`while_false` أو `times`). نفاد `times` والشرط ما زال قائماً ليس خطأً: أضف تحققاً بعده لإثبات النتيجة.

### `skipIfAbsent`: تحمل عنصر غائب

```yaml
- id: dismiss-sheet
  tap:
    target:
      selector:
        text:
          regex: "Cancel|إلغاء"
  skipIfAbsent: true
  absentTimeoutMs: 1500
```

مع `skipIfAbsent: true` تنتهي الخطوة التي لا يطابق محدّدها شيئاً طوال `absentTimeoutMs` (من 0 إلى 120000، الافتراضي 3000) بالحالة `skipped` (السبب `absent`) ويستمر الاختبار. وكل ما عدا ذلك يفشل كالمعتاد: محدّد ملتبس، أو هدف معطّل، أو انتهاء مهلة والعنصر موجود. والحقل `state` في المحدّد جزء من المطابقة: المحدّد الذي فيه `state: {enabled: false}` ولا يجد إلا عناصر مفعّلة لا يطابق شيئاً، فتُتخطّى الخطوة. ويستخدم `wait` مهلته `timeoutMs` ([الانتظار والتحقق](waits-assertions.md#تخطّي-انتظار-لا-يجد-شيئاً)). وما دام حارس الواجهة الأمامية مفعّلاً (وهو الافتراضي) فشاشة تطبيق آخر ليست أبداً غياباً للعنصر: الخطوة التي كانت ستُتخطّى لكن انتهت مهلتها وفي الواجهة تطبيق ليس التطبيق قيد الاختبار ولا من `allowedApps` تفشل بالرمز `PRECONDITION_FAILED` ([الاختبارات السلبية](negative-tests.md#حارس-الواجهة-الأمامية)). ومع `defaults.foregroundGuardMs: 0` تُتخطّى هذه الخطوة كما كانت. وهو غير مسموح في `assert` ولا في الإجراءات الأخرى.

`optional` لم يتغيّر: يتخطى الخطوة فقط حين يفتقد الهدف القدرة ويُمرَّر `--allow-optional`، ولا يتجاهل فشلاً وقت التشغيل أبداً. أما `skipIfAbsent` فيتحمل وحده محدّداً (مع `state` فيه) لا يطابق أي عنصر.

### `copy_text` والالتقاط

```yaml
captures: [workOutfit]
steps:
  - id: remember-work-outfit
    copy_text:
      target:
        selector:
          resourceId: piece-top
      from: text           # or name
      into: workOutfit
  - id: outfit-changed
    assert:
      predicate:
        kind: text
        selector:
          resourceId: piece-top
        expected: "${workOutfit}"
        negate: true
```

ينتظر `copy_text` حتى يصبح هدفه عنصراً واحداً مستقراً كما يفعل الإجراء، ويخزّن نصه الكامل (أو اسمه) في الالتقاط المعلن. ثم يمكن استخدام `${workOutfit}` في الخطوات اللاحقة في كل موضع يعمل فيه `${}`. ولا يُقرأ عنصر حساس أبداً (`POLICY_DENIED`). والالتقاط المستخدم قبل ضبطه يُفشل تلك الخطوة بـ `INVALID_INPUT` (`capture ${workOutfit} is not set yet`). وتُسجَّل القيمة الملتقطة في `value` لخطوتها في `run.json`، فلا تلتقط نصاً لا ينبغي أن يظهر في تقرير.

### التوسيع

تُوسَّع المتغيرات والأسرار ومعاملات التدفق عند تحميل الملف، في تمريرة واحدة، كما كان. أما `${name}` الذي يسمّي التقاطاً فيُترك في مكانه، وتُعلَّم الخطوة بأنها تحمل التقاطاً؛ وقبيل إرسال الخطوة يجري التوسيع نفسه في تمريرة واحدة بقيم الالتقاطات، وعندها فقط تُترجم التعابير النمطية ويُتحقق من المحدّدات. وتبقى `$${` هي `${` حرفياً.

### النتائج والمعرّفات

أبناء الكتلة معرّفهم `parent/child`؛ وكل تمريرة في `repeat` هي `parent[2]/child` (العد من 1)؛ والتدفق داخل التدفق يعطي `a/b/c`. تستخدم `expect.step` والتقارير هذه المعرّفات. وللكتلة نتيجة خاصة بها: `passed` أو `skipped` (`when_false`) أو `failed` (فشل ابن)، مع `iterations` و`stopReason` لـ `repeat`. وخطوة `skipIfAbsent` التي لم تجد شيئاً هي `skipped` بالسبب `absent`.

### احتساب التحققات

- ساكناً (`status: validated` و`fahis validate`): يُحتسب `assert` داخل `run_flow` غير مشروط تحققاً مطلوباً للمنصة. ولا يُحتسب `assert` داخل كتلة `when` أو `repeat`، لأنه قد لا يُنفَّذ أبداً.
- وقت التشغيل: يُحتسب كل `assert` مطلوب نُفِّذ، أينما كان. وهذه هي [قاعدة النجاح](#قاعدة-النجاح).
- تُحتسب خطوة `measure_response` التي فيها `limitMs`، وخطوة `measure_layers` التي فيها `maxLayers`، تحققاً مطلوباً، مثل `assert`، ما لم تكن الخطوة `optional`. وبدون ذلك الحقل لا تُحتسب.

### الحدود

| الحد | القيمة |
|---|---|
| تداخل `run_flow` و`repeat` | 8 مستويات |
| `repeat.times` | من 1 إلى 100 |
| الخطوات المنفَّذة في محاولة واحدة | 10 000 (ثم `INVALID_INPUT`: `step limit 10000 reached`) |
| ملفات التدفق لكل اختبار | 100 |
| موقع ملف التدفق | داخل مجلد المشروع |

تغطي البصمات و`fahis heal` الخطوات في المستوى الأعلى فقط؛ ولا تُصلَح خطوة داخل كتلة.

### مثال على تدفق التحكم

يبدأ هذا الاختبار التطبيق ببيانات نظيفة مع إذن الموقع، ويفتح رابطاً، ويختار مدينة فقط حين تغيب الشارة، وينقر تبويباً حتى يظهر زر، ويغلق ورقة إن وُجدت، ويقارن بين طقمين عبر التقاط.

```yaml fahis
schemaVersion: 1
name: Closet with a loop, a skippable tap and a capture
status: validated
platforms: [android]
app:
  android: com.example.closet
variables:
  city: jeddah
captures: [workOutfit]
steps:
  - id: start
    launch:
      appId: "$app"
      clearState: true
      permissions:
        location: allow

  - id: open-city-link
    open_link:
      url: "https://example.com/app/city/${city}"

  - id: pick-city
    run_flow:
      when:
        absent:
          resourceId: city-pill
      steps:
        - id: tap-city
          tap:
            target:
              selector:
                resourceId: "city-${city}"

  - id: open-closet
    repeat:
      times: 5
      while:
        kind: absent
        selector:
          resourceId: closet-fab
      steps:
        - id: tap-tab
          tap:
            target:
              selector:
                text:
                  value: "دولابي"
        - id: settle
          wait:
            predicate:
              kind: visible
              selector:
                resourceId: closet-grid
            timeoutMs: 1000
          skipIfAbsent: true

  - id: dismiss-sheet
    tap:
      target:
        selector:
          text:
            regex: "Cancel|إلغاء"
    skipIfAbsent: true
    absentTimeoutMs: 1500

  - id: remember-work-outfit
    copy_text:
      target:
        selector:
          resourceId: piece-top
      from: text
      into: workOutfit

  - id: pick-sport
    tap:
      target:
        selector:
          resourceId: occ-sport

  - id: outfit-changed
    assert:
      predicate:
        kind: text
        selector:
          resourceId: piece-top
        expected: "${workOutfit}"
        negate: true
```

## المسودة والمُتحقَّق منه

`status: validated` وعد: يجب ألا يجد التحقق الساكن شيئاً وإلا رُفض الملف. القواعد الساكنة:

1. تحتاج كل منصة معلنة إلى تحقق مطلوب واحد على الأقل: خطوة `assert` ليست `optional` وتنطبق على تلك المنصة. ولا يُحتسب الانتظار تحققاً أبداً. ومنصة بلا تحقق مطلوب تُبلَّغ بالرسالة `platform android has no required assertion: add an assert step that always runs on android and is not optional (a wait does not count)`.
2. `setup.reset: clear_data` غير مدعوم على `tvos`.

`status: draft` يُحلَّل حتى لو وجدت هذه القواعد شيئاً، ليتمكن المصدِّر من تسليمك ملفاً تكمله:

```yaml fahis
schemaVersion: 1
name: Checkout, exported draft
status: draft
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
steps:
  - id: step-001
    tap:
      target:
        selector:
          accessibilityId: add-to-cart
```

`fahis validate` صارم افتراضياً (`--strict=true`): تفشل المسودة برسالة `the test is a draft` ورمز الخروج `2`. ومع `--strict=false` تُذكر المسودة ولا تفشل. ولا يقبل `fahis run` إلا الاختبارات المُتحقَّق منها: تُرفض المسودة أو الملف غير الصالح بالرمز `INVALID_INPUT` (رمز الخروج `2`)، وإن رُفض أي ملف فلا يُنفَّذ شيء.

```sh
fahis validate --strict=false tests/
```

المسودة التي لا ملاحظة فيها تصير مُتحقَّقاً منها بالأمر `fahis validate --promote tests/` الذي لا يغيّر إلا سطر `status: draft` فيها (ويطبع `promoted: <file>`)؛ فراجع تأكيداتها أولاً. يطبع `fahis validate` الحالة `ok` أو `draft` أو `invalid` لكل ملف مع كل ملاحظة (ويعطي `--json` الكائن `{"files": [...]}` بالحقول `path` و`status` و`valid` و`issues`).

## ما ينتجه التصدير

تحوّل `save_test` و`fahis save` سجل الجلسة إلى YAML. السجل منقَّح: لا يُسجَّل أبداً النص المكتوب في عنصر حساس. أما النص العادي في `fill` فيُكتب في الملف عن قصد: فهو ما يكتبه الاختبار. ولإبقاء قيمة خارج الملف استخدم `secretEnv` في `fill`: فلا يذكر الملف حينئذ إلا اسم المتغير.

- تُسمّى الخطوات `step-001` و`step-002` وهكذا بحسب ترتيب تنفيذها.
- لا يضيف المصدِّر أي تحقق أبداً. إن لم تتضمن الجلسة تحققاً فالنتيجة مسودة مع التحذير `no assertion step survived; add one before validating`.
- الاستدعاءات التي لم تبدأ، والانتظارات أو التحققات التي فشلت، تُترك مع تحذير. أما التعديل الذي فشل أو كانت نتيجته غير مؤكدة فيبقى ويجعل الملف مسودة.
- الانتظارات المتتالية التي تختلف في مهلتها فقط تُدمج في واحد بأطول مهلة.
- يأخذ الهدف أول محدّد ثابت طابق عنصراً واحداً: `accessibilityId` ثم `resourceId` ثم `role` مع `name`، ثم `role` مع `text`؛ وحقل الإدخال لا يأخذ نصه أبداً لأنه يتغير بحسب ما يُكتب فيه، بل يأخذ مكانه: `role` وحده، أو `role` مع `within` أقرب أصل له معرّف. وإذا لم يوجد محدّد فريد يصبح الملف مسودة، ويذكر التحذير السبب.
- يصبح `fill` الذي استخدم `secretEnv` مدخلاً في `secret` باسم المتغير بأحرف صغيرة؛ والمتغير خارج `allowedSecretEnv` أو `fill` تعذّر حل سره يجعل الملف مسودة. ويُهرَّب النص الحرفي الذي يحوي `${` إلى `$${`.
- إن كان التصدير سيفشل في التحقق الساكن فإنه يُكتب مسودة مع السبب في التحذيرات.

يجب أن ينتهي ملف الخرج بـ `.fahis.yaml` أو `.fahis.yml` (أو بـ `.fahis.ts` مع `--format typescript`) وأن يكون داخل المشروع. يُكتب كاملاً أو لا يُكتب. ويُرفض الملف الموجود ما لم يُمرَّر `--overwrite`. و`--format typescript` يكتب ملف `.fahis.ts` بدلاً من ذلك ([حزمة TypeScript SDK](typescript.md)). يطبع الأمر المسار والحالة والتحذيرات.

## تشغيل الاختبارات

```sh
fahis run tests/ --target android-dev --retries 1 --report json,junit
```

تُحلَّل كل الملفات وتُفحص قبل لمس أي جهاز. يعمل الاختبار على كل هدف مختار تعلن منصته. بدون `--target` يُستخدم الهدف الوحيد المهيّأ من نوع `android` أو `android-tv` أو `ios` أو `tizen`؛ ومع عدة أهداف يلزم `--target` (`INVALID_INPUT`). والاختبار الذي لا يستطيع أي هدف مختار تشغيله فشل (رمز الخروج `3`) وليس تخطياً.

| الخيار | الافتراضي | المعنى |
|---|---|---|
| `--target NAME` | الهدف الوحيد المتوافق | قابل للتكرار. |
| `--timeout DURATION` | `2m` | مهلة محاولة واحدة. |
| `--retries N` | `0` | إعادات بعد محاولة فاشلة، من 0 إلى 5. |
| `--tag TAG` | الكل | قابل للتكرار؛ يعمل الاختبار الذي له أي وسم منها. إذا لم يُختر أي اختبار: `INVALID_INPUT` (رمز الخروج `2`)؛ والوسم الذي لا يختار شيئاً بينما يختار غيره: تحذير. |
| `--var NAME=VALUE` | لا شيء | قابل للتكرار؛ يستبدل متغيراً معلناً ([مرجع سطر الأوامر](cli.md#fahis-run---var)). |
| `--fail-fast` | `false` | لا يُقبل أي اختبار جديد بعد أول اختبار غير ناجح. |
| `--allow-optional` | `false` | تخطّي خطوات `optional` التي قدرتها غير مدعومة. |
| `--report FORMAT` | `json,junit` | `json` أو `junit` أو `html` ([التقارير](reports.md)). |
| `--output DIR` | `.fahis/runs` | تذهب سجلات التشغيل إلى `DIR/<runId>/`. |

الخيار `--headed` يعيد `UNAVAILABLE_FEATURE` (رمز الخروج `3`)؛ وسيصل في مرحلة لاحقة. والخيارات `--workers` و`--record-baselines` و`--healing` و`--report html` موصوفة في [الجدولة والموارد](scheduling.md) و[الخطوط الأساسية البصرية](baselines.md) و[إصلاح المحدّدات](repair.md) و[التقارير](reports.md).

### كيف تُنفَّذ الخطوة

- تراقب خطوة `wait` أو `assert` الشاشة وتقيّم الشرط؛ ولا تغيّر التطبيق أبداً.
- الخطوة المعدِّلة ذات المحدّد تنتظر أولاً حتى يحدّد المحدّد عنصراً واحداً بالضبط حدوده متطابقة في مراقبتين متتاليتين (ضمن `defaults.actionTimeoutMs`)، ثم ترسل الإجراء مرة واحدة بالضبط.
- على iOS تنجح خطوة `tap` على عنصر لا تتغيّر بعدها شجرة التطبيق خلال ثانية تقريباً، مع التحذير `the screen did not change within about 1 s of the tap`: ربما أخذت النقرةَ طبقةٌ تستقبل اللمس وليست في شجرة إمكانية الوصول ([حدود إمكانية الوصول](accessibility-limits.md)).
- تُوقف الخطوة الفاشلة المحاولة؛ وتُسجَّل بقية الخطوات `not_run`. ويبقى التنظيف يعمل.
- الخطوة التي لا يدعم الهدف قدرتها تُفشل المحاولة قبل تنفيذ أي خطوة، إلا إن كانت `optional` ومُرِّر `--allow-optional`: عندها تُتخطّى.

### قاعدة النجاح

تنجح المحاولة فقط إذا نجحت كل الخطوات ونُفِّذ تحقق مطلوب واحد على الأقل (خطوة `assert` ليست `optional` وليست في `finally`). الاختبار الذي لم ينفّذ أي تحقق يفشل بالرمز `ASSERTION_FAILED` وخطوة `pass-rule`. الانتظار مزامنة وليس إثباتاً. وبعد الخطوة الأخيرة يتحقق فاحِص مرة أخرى أن التطبيق قيد الاختبار لم ينهَر؛ والانهيار يُفشل الاختبار عند الخطوة `end-check` ([حارس الواجهة الأمامية](negative-tests.md#حارس-الواجهة-الأمامية)).

### النتائج

| النتيجة | المعنى | رمز الخروج |
|---|---|---|
| `passed` | نجحت المحاولة الأولى، أو أعلن الاختبار `expect` وفشل تماماً كما أعلن (تقول الطرفية `passed (expected failure at STEP: CODE)`). | `0` |
| `flaky` | فشلت محاولة سابقة ونجحت لاحقة. لا تُعرض أبداً كنجاح عادي. | `1` |
| `failed` | فشل الاختبار أو التطبيق: تحقق أو انتهاء مهلة انتظار أو عنصر غير موجود أو محدّد ملتبس أو سياسة أو قدرة غير مدعومة ونحوها. | `1` |
| `infrastructure_error` | فشل الجهاز أو المشغّل أو الجلسة، أو نتيجة تعديل غير معروفة. | `4` |
| `skipped` | لم يُشغَّل، لأن `--fail-fast` أوقف القبول أو أُلغي التشغيل. التخطي ليس تغطية أبداً. | `0` |

الفشل الذي خطؤه مدخل غير صالح أو متطلب مفقود أو رفض أمني يحتفظ برمز خروج فئته (`2` و`3` و`5`). والاختبار الذي نتيجة تعديله `unknown` لا يُعاد أبداً. رمز خروج التشغيل هو التجميع الموصوف في [مرجع سطر الأوامر](cli.md#رموز-الخروج). وإلغاء التشغيل بـ Ctrl+C يعطي `130`.

### الاختبارات السلبية (`expect`)

الاختبار الذي فيه كتلة `expect` يجب أن يفشل، عند الخطوة وبرمز الخطأ اللذين يسمّيهما. بهذا تثبت أن عطلاً مزروعاً يُكتشف، دون أن ينجح الاختبار لسبب خاطئ. الحقل `result: failed` مطلوب؛ و`step` (معرّف خطوة، أو `parent/child` داخل كتلة) و`errorCode` و`messageContains` تضيّق الشرط. تُجرَّب المحاولة مرة واحدة مهما قال `--retries`. والاختبار الذي ينجح، أو يفشل في موضع آخر، يفشل. انظر [الاختبارات السلبية وأدلة الفشل](negative-tests.md) لكل حقل والرموز المسموحة وما لا يُعدّ فشلاً متوقعاً أبداً ولقطة الفشل وحارس الواجهة الأمامية.

## التقارير

يكتب `fahis run` دائماً `run.json` وهو سجل التشغيل القانوني، ويضيف افتراضياً `junit.xml` و`report.html` (ويختار `--report json,junit,html,md` الصيغ؛ وتضيف `md` ملف `report.md` قصيراً). يُنشأ المجلد `DIR/<runId>/` بصلاحية `0700` والملفات بصلاحية `0600`؛ وسجل التشغيل غير قابل للتعديل ولا يُستبدل ملف موجود أبداً. وتُزال قيم الأسرار من كل نص.

يحوي `run.json` الحقول `schemaVersion` و`runId` و`fahisVersion` و`startedAt` و`durationMs` و`exitCode` و`privacy`، وملخصاً `summary` (`total` و`passed` و`failed` و`flaky` و`skipped` و`infrastructureError`)، و`tests` وفي كل منها الهدف والجهاز والتطبيق والنتيجة ورمز الخروج و`requiredAssertionsExecuted` والقدرات والمحاولات مع كل خطوة (`status` و`errorCode` و`outcome` و`check`) والملفات الناتجة.

يحوي `junit.xml` مجموعة `testsuite` واحدة لكل هدف. الاختبار المتقلب `failure` من النوع `FLAKY`، وخطأ البنية التحتية `error`، والاختبار المتخطّى يبقى `skipped`؛ وتحمل كل حالة الخصائص `fahis.result` و`fahis.attempts` و`fahis.requiredAssertionsExecuted`.

لإعادة توليد تقرير من تشغيل منتهٍ:

```sh
fahis report RUN_ID --format junit --out report.xml
```

قيمة `--format` هي `html` (الافتراضية) أو `md` أو `json` أو `junit`، و`--out` مطلوب ولا يُستبدل. أما `--open` فغير متاح بعد (`UNAVAILABLE_FEATURE`). انظر [التقارير](reports.md).
