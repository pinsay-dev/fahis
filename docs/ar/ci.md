---
topic: ci
title: التكامل المستمر
---

# التكامل المستمر

لا تحتاج إعادة تشغيل اختبارات YAML في بيئة التكامل المستمر إلا إلى الملف الثنائي `fahis` وتطبيقك ومحاكي Android أو جهاز تصل إليه البيئة. تقدّم هذه الصفحة مثالاً على GitHub Actions. هو **نقطة انطلاق تُكيَّف وليس قالباً مختبَراً**: لا يشغّله التكامل المستمر الخاص بهذا المشروع.

## اقرأ هذا أولاً

- **يجب أن تكون بيئة التكامل المستمر المستضافة قادرة على تشغيل محاكي Android.** هذا يعتمد على المعالج في المشغّل ودعمه للمحاكاة الافتراضية؛ وبدون تسريع العتاد يكون المحاكي بطيئاً جداً أو لا يبدأ (راجع [استكشاف الأخطاء وإصلاحها](troubleshooting.md)). إن لم تستطع مشغّلاتك المستضافة ذلك فاستخدم مشغّلاً مستضافاً ذاتياً أو جهازاً فعلياً متصلاً.
- لا يشغّل فاحِص المحاكي في المثال أدناه. يستخدم المثال إجراء محاكٍ من طرف ثالث لتشغيله ثم يشغّل فاحِص داخله. اختر إجراءً تثق به مؤسستك وثبّته على بصمة commit كاملة، كما تفعل مع أي إجراء من طرف ثالث.
- استبدل `0.1.0` بإصدار فاحِص الذي تثبّته، وراجع [التثبيت](installation.md) للمثبّت الموثّق.

## الخطوات

1. ثبّت `fahis` (يتحقق المثبّت من البيان الموقّع ومن بصمة الأرشيف).
2. `fahis validate tests/`: يحلّل كل اختبار دون الحاجة إلى جهاز. المسودة أو الملف غير الصالح يفشل هنا برمز الخروج `2` قبل إنفاق أي وقت على المحاكي.
3. شغّل المحاكي وثبّت التطبيق، ثم `fahis run tests/ --target android-ci --report json,junit`.
4. ارفع مجلد التشغيل (`.fahis/runs`) وانشر `junit.xml`، حتى لو فشل التشغيل.

## التكوين

أضف إلى المستودع `fahis.config.json` بهدف للتكامل المستمر. المحاكي المستضاف عادة هو `emulator-5554`؛ ويجب أن يكون التطبيق في `allowedApps` وكل متغير سري في `allowedSecretEnv`.

```json fahis-config
{
  "schemaVersion": 1,
  "language": "ar",
  "targets": {
    "android-ci": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "artifactsDir": ".fahis/artifacts",
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"],
  "privacy": {
    "screenshots": "off",
    "video": false
  }
}
```

## مثال GitHub Actions

```yaml
name: fahis
on: [pull_request]

jobs:
  android:
    runs-on: ubuntu-latest        # must be able to run an Android emulator
    steps:
      - uses: actions/checkout@v4

      - name: Build the app
        run: ./gradlew assembleDebug       # your own build; produces app/build/outputs/apk/debug/app-debug.apk

      - name: Install Fahis
        run: |
          curl -fsSLO https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh
          sh install.sh --version 0.1.0
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"

      - name: Validate the tests
        run: fahis validate tests/

      - name: Run the tests on an emulator
        # Replace with the emulator action you trust, pinned to a commit SHA.
        uses: <owner>/<android-emulator-action>@<commit-sha>
        env:
          FAHIS_DEMO_PASSWORD: ${{ secrets.FAHIS_DEMO_PASSWORD }}
        with:
          api-level: 35
          script: |
            fahis app install app/build/outputs/apk/debug/app-debug.apk --target android-ci --replace
            fahis run tests/ --target android-ci --report json,junit

      - name: Upload the run folder
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: fahis-runs
          path: .fahis/runs
```

مدخلات إجراء المحاكي (`api-level` و`script`) هي ما يعرّفه ذلك الإجراء؛ اتبع توثيقه. ينفَّذ `script` هناك على المشغّل والمحاكي قيد التشغيل، فيجد `fahis` المحاكي عبر `adb`.

## رموز الخروج في التكامل المستمر

يخرج `fahis run` بالرمز `0` فقط عندما نجحت كل الاختبارات المختارة. وتفشل المهمة بغير ذلك:

| الرمز | المعنى |
|---|---|
| `0` | نجحت كل الاختبارات. |
| `1` | فشل اختبار أو كان متقلباً (نجح عند إعادة المحاولة فقط). |
| `2` | ملف اختبار أو تكوين أو مدخل غير صالح (ويفشل `fahis validate` بالطريقة نفسها)، أو خيارات `--tag` لا تختار معاً أي اختبار (أما `--tag` لا يطابق شيئاً بجانب آخر يطابق فيكتفي بتحذير). |
| `3` | متطلب مفقود أو قدرة غير مدعومة. |
| `4` | فشل في الجهاز أو المشغّل أو البنية التحتية، ويشمل تعديلاً نتيجته غير معروفة. |
| `5` | رفض سياسة أمنية أو ترخيص. |
| `130` | أُلغي. |

الاختبار المتقلب فشل وليس نجاحاً عادياً أبداً. يتيح `--retries N` (من 0 إلى 5) لفاحِص إعادة محاولة اختبار فاشل؛ ويعرض سجل التشغيل كل محاولة.

## مجلد التشغيل

يكتب `--report json,junit` (الافتراضي) الملفين `.fahis/runs/<runId>/run.json` و`junit.xml`. الملف `run.json` هو السجل الكامل مع كل محاولة وخطوة؛ و`junit.xml` فيه مجموعة واحدة لكل هدف ويقرؤه أي نظام تكامل مستمر يفهم تقارير JUnit. وكلاهما بلا قيم أسرار. لكن المفاتيح المرسلة قبل الخطوة الفاشلة تبقى فيهما: فإذا كان الاختبار يكتب رقم PIN أو كلمة مرور على لوحة مفاتيح على الشاشة، فاضبط [`privacy.failureKeys`](privacy.md) على `off` قبل رفع التقارير. ويغيّر `--output DIR` المجلد. ولإنتاج تقرير آخر من تشغيل محفوظ:

```sh
fahis report <runId> --format junit --out report.xml
```

ولكتابة صفحة HTML أيضاً استخدم `--report json,junit,html`: تُكتب باسم `report.html` في مجلد التشغيل نفسه ([التقارير](reports.md)).

## المشغّلات المستضافة ذاتياً

على مشغّل مستضاف ذاتياً يمكنك ترك فاحِص يثبّت الـ SDK بنفسه، ببصمات التراخيص التي راجعتها مرة واحدة (خيار `--accept-license` واحد لكل ترخيص تذكره الخطة):

```sh
fahis doctor --fix --platform android --yes --accept-license android-sdk-license=<sha256-from-the-plan>
fahis device start fahis-api-35 --platform android
```

راجع [doctor --fix وتراخيص SDK](doctor-licenses.md) للخطة والتراخيص و`--offline`.
