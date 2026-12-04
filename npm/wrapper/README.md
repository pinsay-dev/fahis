# @pinsay/fahis

## العربية

فاحص (Fahis): أداة سطر أوامر لاختبار واجهات الجوال والتلفاز، عربية أولا ومهيأة للوكلاء.

التثبيت:

```
npm install --save-dev @pinsay/fahis
npx @pinsay/fahis init
```

تصل الثنائية الجاهزة عبر حزمة المنصة (`@pinsay/fahis-<os>-<cpu>`) وهي اعتماد اختياري (optionalDependency).
لا يحمّل فاحص أي ثنائية أثناء التثبيت أو التشغيل، ولا يوجد بديل للتنزيل.

إذا ظهرت رسالة أن حزمة المنصة غير مثبتة، فأعد التثبيت دون `--omit=optional` أو `--no-optional`،
مثلا `npm install --include=optional`، وتأكد أن إصدار حزمة المنصة يطابق إصدار `@pinsay/fahis`.

## English

Fahis: an Arabic-first, agent-native CLI for mobile and TV UI testing.

Install:

```
npm install --save-dev @pinsay/fahis
npx @pinsay/fahis init
```

The prebuilt binary arrives in a platform package (`@pinsay/fahis-<os>-<cpu>`), an optionalDependency of this
package. Fahis never downloads a binary at install time or run time; there is no download fallback.

If you see "the platform package ... is not installed", reinstall without `--omit=optional` or `--no-optional`
(for example `npm install --include=optional`) and make sure the platform package version matches `@pinsay/fahis`.
