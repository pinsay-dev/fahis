---
topic: typescript
title: حزمة TypeScript SDK
---

# حزمة TypeScript SDK

تتيح الحزمة `@pinsay/fahis-sdk` لبرنامج TypeScript أو JavaScript أن يقود جهازاً عبر فاحِص. وتشغّل الحزمة الملف الثنائي `fahis` كعملية فرعية، وتتكلم معه عبر بروتوكول سياق النماذج (MCP). والأدوات نفسها التي يستخدمها الوكيل متاحة كدوال.

تُبنى الحزمة من `sdk/typescript` في هذا المستودع. ولم تُنشر على npm بعد: يأتي النشر مع الإصدار. وحتى ذلك الحين تُثبَّت من نسخة المستودع.

الحزمة من المرحلة 3 ومنفّذة على فرع الدمج (ولم تُصدر بعد).

## بدء عميل

```ts
import { FahisClient } from "@pinsay/fahis-sdk";

const client = await FahisClient.start();
// ... استخدم العميل ...
await client.close();
```

تقبل `FahisClient.start(options)` هذه الخيارات:

| الخيار | المعنى |
|---|---|
| `bin` | مسار الملف الثنائي `fahis`. يتقدّم على كل ما سواه. |
| `args` | وسائط إضافية لـ `fahis mcp`. |
| `cwd` | مجلد العمل للعملية. |
| `env` | متغيرات بيئة إضافية للعملية. |
| `callTimeoutMs` | مهلة الاستدعاء الواحد. والافتراضي 180000 ms. |
| `allowVersionMismatch` | يتخطى فحص الإصدار. استخدمه للتصحيح فقط. |

## إيجاد الملف الثنائي

يبحث `start` عن الملف الثنائي بهذا الترتيب، ويستخدم أول ما يجده:

1. الخيار `bin`.
2. متغير البيئة `FAHIS_BIN`.
3. الملف الثنائي في حزمة المنصة `@pinsay/fahis-<platform>-<arch>`، عندما تكون تلك الحزمة مثبتة.
4. الأمر `fahis` في `PATH`.

## قاعدة الإصدار

بعد إيجاد الملف الثنائي، تشغّل الحزمة `fahis version --json` وتقارن الإصدار بإصدارها. ويجب أن يتساويا. والاستثناء الوحيد هو بناء التطوير: الحزمة بإصدار `0.0.0` تقبل ملفاً ثنائياً يبدأ إصداره بـ `0.0.0-`. وأي فرق آخر يفشل `start` بالرمز `PREREQUISITE_MISSING`.

كما تتحقق الحزمة من إصدار بروتوكول MCP. وتحتاج إلى `2025-11-25`.

## الواجهة

للعميل دالة عامة واحدة هي `call`. وتغلّف الدوال أدناه أدواته. وتأخذ كل دالة العميل وسيطها الأول.

| الدالة | الأداة | ما تفعله |
|---|---|---|
| `startSession(client, input)` | `start_session` | تفتح جلسة على هدف. وتعيد `sessionId` و`capabilities` وأول `snapshot`. |
| `getScreen(client, input)` | `get_screen` | تعيد اللقطة الحالية للشاشة. |
| `executeBatch(client, input)` | `execute_batch` | تشغّل قائمة من الإجراءات (`tap` و`fill` و`swipe` وغيرها) بالترتيب. |
| `waitFor(client, input)` | `wait_for` | تنتظر حتى يصبح محدّد منطقي صحيحاً، أو تنتهي المهلة. |
| `assertState(client, input)` | `assert_state` | تتحقق من محدّد منطقي على مراقبة جديدة. |
| `pressDpad(client, input)` | `press_dpad` | ترسل مفتاح التحكم عن بُعد. |
| `saveTest(client, input)` | `save_test` | تحفظ الجلسة المسجّلة كملف اختبار YAML أو TypeScript. |
| `endSession(client, input)` | `end_session` | تغلق الجلسة. |
| `runTest(client, test, options)` | لا شيء | تشغّل اختباراً مُصدَّراً بصيغة TypeScript عبر عميل مفتوح. |

`runTest` مُصدَّرة من الحزمة. تأخذ اختباراً مُصدَّراً (انظر أدناه) و`{ target, appId? }`. تفتح جلستها الخاصة، وتشغّل كل الخطوات، وتشغّل خطوات التنظيف، ثم تنهي الجلسة. يستبدل `appId` القيمة `$app` في خطوات launch وterminate، والاختبار الذي يستخدم `$app` دون هذا الخيار يفشل بالرمز `INVALID_INPUT`. متغيرات البيئة الخاصة بالأسرار تُمرَّر إلى `FahisClient.start({ env })`.

أنواع الإدخال والإخراج مُولَّدة من مخططات الأدوات ومُصدَّرة من الحزمة، فيستطيع المحرر إكمال حقولها.

## الأخطاء

كل فشل هو `FahisError`. ولها هذه الحقول:

| الحقل | المعنى |
|---|---|
| `code` | رمز خطأ فاحِص، مثل `ELEMENT_NOT_FOUND` أو `PREREQUISITE_MISSING`. |
| `message` | رسالة مقروءة. |
| `retryable` | هل يمكن أن ينجح الاستدعاء نفسه لاحقاً. |
| `outcome` | `not_started` (لم يُنفَّذ الإجراء)، أو `failed`، أو `unknown`. |
| `completedCount` | في الدفعة، عدد الإجراءات المكتملة. |
| `failedIndex` | في الدفعة، ترتيب الإجراء الذي فشل. |
| `snapshotId` | اللقطة التي يشير إليها الخطأ، عندما تكون هناك لقطة. |

تحقق من `outcome` قبل إعادة استدعاء يغيّر الحالة: القيمة `unknown` تعني أن الإجراء ربما حدث.

## مثال قصير

```ts
import { FahisClient, startSession, executeBatch, endSession } from "@pinsay/fahis-sdk";

const client = await FahisClient.start();
try {
  // "android-phone" اسم هدف من fahis.config.json.
  const session = await startSession(client, { target: "android-phone" });
  await executeBatch(client, {
    sessionId: session.sessionId,
    actions: [{ op: "tap", target: { selector: { accessibilityId: "login-submit" } } }],
  });
  await endSession(client, { sessionId: session.sessionId });
} finally {
  await client.close();
}
```

## تصدير اختبار إلى TypeScript

يمكن تصدير اختبار من جلسة مسجّلة كملف TypeScript بدلاً من YAML:

```
fahis save SESSION_ID --format typescript --out login.fahis.ts
```

يجب أن ينتهي الخرج بـ `.fahis.ts` وأن يبقى داخل المشروع. ويُرفض إذا كان الملف موجوداً، ما لم يُعطَ `--overwrite`. وتقبل أداة MCP المسماة `save_test` القيمة `format: "typescript"` مع مسار `.fahis.ts` بالطريقة نفسها.

يحتوي الملف المُصدَّر على الاختبار كـ `export const test` وكتصدير افتراضي. شغّله بالحزمة:

```ts
import { FahisClient, runTest } from "@pinsay/fahis-sdk";
// الملف المُصدَّر؛ استورده بالطريقة التي تتطلبها إعدادات الوحدات في مشروعك.
import test from "./login.fahis.ts";

const client = await FahisClient.start();
try {
  await runTest(client, test, { target: "android-phone" });
} finally {
  await client.close();
}
```

لا تُوسّع `runTest` المتغيرات (`${name}`). ويجب تشغيل الاختبار الذي يستخدم متغيرات بـ `fahis run`. تُرسل الأسرار باسم متغير البيئة فقط: تقرأ عملية `fahis` القيمة من بيئتها هي.

صيغة YAML هي الصيغة المعتمدة. وملف TypeScript تصدير للاختبار نفسه. ويقرأ `fahis run` ملفات YAML، وملف YAML هو الذي تراجعه وتحتفظ به في المستودع.

## انظر أيضاً

- [خادم MCP](mcp.md) للأدوات التي تغلّفها الحزمة.
- [اختبارات YAML](yaml-tests.md) لصيغة الاختبار التي يعكسها التصدير.
- [مرجع الأوامر](cli.md) للأمر `fahis save`.
