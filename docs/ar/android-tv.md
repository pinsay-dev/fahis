---
topic: android-tv
title: Android TV
---

# Android TV

يقود فاحِص Android TV على المحاكي بالأدوات نفسها المستخدمة مع الهاتف: `adb` وUIA2 وMCP. والإدخال هو لوحة الاتجاهات في جهاز التحكم (DPAD) والعنصر الذي عليه التركيز بدلاً من اللمس. محاكي API 34 وحده مُختبَر؛ راجع [الاختبار](#الاختبار).

## تثبيت صورة التلفاز والجهاز الافتراضي

يثبّت `fahis doctor --fix` صورة Android TV المقفلة (API 34) والجهاز الافتراضي `fahis-tv-34` في الـ SDK المُدار (تشرح [doctor --fix وتراخيص SDK](doctor-licenses.md) الخطة والتراخيص):

```sh
fahis doctor --fix --platform android --yes \
  --image 'system-images;android-34;android-tv;arm64-v8a' \
  --avd fahis-tv-34 \
  --accept-license android-sdk-license=<sha256-from-the-plan> \
  --accept-license android-sdk-arm-dbt-license=<sha256-from-the-plan>
```

خذ معرّف كل ترخيص وبصمته من الخطة التي يطبعها فاحِص لمضيفك، لا من هذه الصفحة. ولا يقبل فاحِص أي ترخيص نيابة عنك. الصورة المقفلة للتلفاز هي `arm64-v8a`؛ وللجهاز الافتراضي شاشة 1920x1080 ولوحة اتجاهات. الصورة كبيرة: تتسع عند فكّها إلى نحو 8.7 غيغابايت. ويحسب تقدير المساحة في الخطة الأرشيفات والحزم المفكوكة ومساحة بيانات الجهاز الافتراضي، أي نحو 15.6 غيغابايت لتثبيت التلفاز على macOS بمعالج arm64، فاترك 16 غيغابايت حرة على الأقل.

يعمل `--image` و`--avd` مع `--fix` فقط (وإلا `INVALID_INPUT`)، وبأسماء موجودة في `drivers.lock.json` فقط: الجهازان الافتراضيان `fahis-api-35` (الافتراضي) و`fahis-tv-34`، وصورة نظام بمستوى API والوسم نفسيهما للجهاز الافتراضي.

## تشغيل المحاكي

```sh
fahis device start fahis-tv-34 --platform android-tv
```

أضف `--headed` لترى نافذة المحاكي. ويسرد `fahis devices --platform android-tv` الأجهزة العاملة.

## هدف التلفاز

اجعل `"platform": "android-tv"` في هدف داخل `fahis.config.json`:

```json
{
  "targets": {
    "tv-dev": {
      "platform": "android-tv",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    }
  }
}
```

## كيف تُكتشف المنصة

عند فتح الجلسة يقرأ فاحِص `ro.build.characteristics` للجهاز. فإذا حوت القائمة `tv` فالجهاز Android TV. وتبلّغ صور Google لمحاكي Android TV عن `emulator` فقط هناك، فيفحص فاحِص بعدها `pm list features` بحثاً عن `android.hardware.type.television`؛ والجهاز الذي يعلنها هو Android TV. وما عدا ذلك هاتف أو جهاز لوحي.

- هدف يقول `android-tv` على جهاز ليس تلفازاً يفشل بالرمز `PREREQUISITE_MISSING`.
- هدف يقول `android` على تلفاز يُفتح كـ `android-tv` مع تحذير.

## القدرات على التلفاز

| القدرة | Android TV |
|---|---|
| `dpad` | مدعومة. |
| `focus` | مدعومة. |
| `tap` و`long_press` | محدودة: اللمس موجود في المحاكيات فقط؛ استخدم DPAD. |
| `physical_swipe` | غير مدعومة: لا شاشة لمس في التلفاز. |
| `logical_navigation` | غير مدعومة: استخدم DPAD. |

باقي القدرات كما في Android. والاختبار الذي يذكر قدرة غير مدعومة في `requires` يفشل قبل أي خطوة.

## تحريك التركيز وقراءته

- تضغط `press_dpad` على `UP` أو `DOWN` أو `LEFT` أو `RIGHT` أو `SELECT` أو `BACK` أو `HOME`، مع `repeat` من 1 إلى 20 (حدث مفتاح واحد لكل ضغطة). والخطوة نفسها موجودة في [اختبارات YAML](yaml-tests.md) وفي `execute_batch` ([خادم MCP](mcp.md)).
- تعيد `get_focused_element` العنصر الوحيد الذي عليه التركيز (`ELEMENT_NOT_FOUND` إن لم يكن عليه تركيز) و`texts`، وهي النصوص الظاهرة في ذلك العنصر وفي ما بداخله (العنصر الذي لا نص فيه يعطي اسمه المتاح؛ 20 نصاً على الأكثر).
- يرسل `press_dpad` أيضاً مفاتيح الألوان `RED` و`GREEN` و`YELLOW` و`BLUE` (`KEYCODE_PROG_RED` … `KEYCODE_PROG_BLUE`). ومعظم التطبيقات تتجاهلها ما لم تعالج هذه المفاتيح.
- ويفحص الشرط `focused` في `wait` و`assert` الحالة نفسها ([الانتظار والتحقق](waits-assertions.md)).
- بعد ملء نموذج على محاكي تلفاز انقر زره بـ`tap` بدلاً من ضغط Enter: [قد ترسل ضغطة Enter النموذج مرتين](yaml-tests.md#ضغطة-enter-ترسل-مرتين-على-android).

### قاعدة التركيز على التلفاز

تبلّغ UIA2 عن كل عنصر عرض على مسار التركيز بأنه عليه التركيز: تبقى الحاوية كذلك بينما تملك بطاقة بداخلها التركيز. وعلى Android TV يُبقي فاحِص الأعمق فقط: العنصر الذي له سليل عليه التركيز لا يُعدّ هو نفسه عليه التركيز. وعندما لا يكون شيء أعمق عليه التركيز تكون الحاوية موضوع التركيز. فإذا بقي أكثر من عنصر عليه التركيز بعد ذلك تفشل `get_focused_element` بالرمز `DRIVER_ERROR` (`multiple focused elements`). أما الهواتف فتحتفظ بكل ما يُبلَّغ عنه.

### التخطيطات من اليمين إلى اليسار

في تخطيط RTL (مثل العربية) يتبع بحث التركيز اتجاه التخطيط، فقد لا يحرّك `RIGHT` التركيز حيث يحرّكه في تخطيط LTR. تحقق من اتجاه التخطيط أولاً، أو اضغط `LEFT` للانتقال إلى العنصر التالي في RTL.

## مثال

يبدأ المثال من تشغيل بارد لتطبيق Flutter التجريبي: يفتح بالعربية (RTL)، فيختار أولاً الإنجليزية (LTR) ويفتح Cards، ثم يحرّك التركيز بـ DOWN وRIGHT. وتعيد مجموعة الاختبارات الشاملة تشغيله على محاكي التلفاز.

<!-- fahis:example tv -->
```yaml fahis
schemaVersion: 1
name: TV focus moves to the next card
status: validated
platforms: [android-tv]

app:
  android-tv: dev.pinsay.fahis.demo

requires: [dpad, focus]

setup:
  reset: none
  launch: true

steps:
  # A cold launch opens Home in Arabic (RTL). Choose English (LTR) first, then open Cards: in an RTL layout
  # RIGHT does not reach the next card. Touch works on the emulator only; the buttons are selected by role and name.
  - id: choose-english
    tap:
      target:
        selector:
          role: button
          name:
            value: "EN"

  - id: open-cards
    tap:
      target:
        selector:
          role: button
          name:
            value: "Cards"

  - id: cards-visible
    wait:
      predicate:
        kind: exists
        selector:
          resourceId: card-1

  # Focus starts on the host view: DOWN reaches Back, the second DOWN reaches card-1.
  - id: focus-first-card
    press_dpad:
      key: DOWN
      repeat: 2

  - id: focus-next-card
    press_dpad:
      key: RIGHT

  - id: next-card-focused
    assert:
      predicate:
        kind: focused
        selector:
          resourceId: card-2
```


## الاختبار

Android TV مُختبَر على محاكي API 34 فقط (`system-images;android-34;android-tv;arm64-v8a` على مضيف macOS arm64). أما API 30 فهو هدف اختبار وليس مُختبَراً بعد. أما تلفاز فعلي فهو غير مُختبَر على العتاد الفعلي: يتطلب الاختبار على تلفاز Android TV فعلي قبل أي ادعاء بالاستقرار. راجع [مصفوفة الدعم](support-matrix.md).
