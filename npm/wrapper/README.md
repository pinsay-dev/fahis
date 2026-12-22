<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/pinsay-dev/fahis/main/docs/brand/fahis-lockup-white.png">
    <img src="https://raw.githubusercontent.com/pinsay-dev/fahis/main/docs/brand/fahis-lockup.png" alt="Fahis (فاحِص)" width="360">
  </picture>
</p>

# @pinsay/fahis

## العربية

فاحص (Fahis): أداة سطر أوامر لاختبار واجهات الجوال والتلفاز، عربية أولا ومهيأة للوكلاء.

التثبيت (يكتب `init` `fahis.config.json`؛ ولـ Claude Code الملفات `CLAUDE.md` و`.mcp.json` و`.claude/skills/`؛ ولـ Cursor الملفان `.cursor/mcp.json` و`.cursor/rules/fahis.mdc`؛ ولـ Copilot الملفان `.vscode/mcp.json` و`.github/copilot-instructions.md`. يكتب `--agents claude` لوكيل واحد؛ ويكتب `--agents=` الملف `fahis.config.json` وحده.):

```
npm install --save-dev @pinsay/fahis
npx @pinsay/fahis init
```

تصل الثنائية الجاهزة عبر حزمة المنصة (`@pinsay/fahis-<os>-<cpu>`) وهي اعتماد اختياري (optionalDependency).
لا يحمّل فاحص أي ثنائية أثناء التثبيت أو التشغيل، ولا يوجد بديل للتنزيل.

إذا ظهرت رسالة أن حزمة المنصة غير مثبتة، فأعد التثبيت دون `--omit=optional` أو `--no-optional`،
مثلا `npm install --include=optional`، وتأكد أن إصدار حزمة المنصة يطابق إصدار `@pinsay/fahis`.

## الاستخدام مع وكيل ذكاء اصطناعي

1. ثبّت: `npm install --save-dev @pinsay/fahis` (أو `npm i -g @pinsay/fahis`).
2. شغّل `npx fahis init`: يكتب التكوين والمهارات وتعليمات الوكيل ويربط خادم MCP.
3. وافق على خادم MCP المسمّى `fahis` حين يطلب وكيلك ذلك.
4. اطلب من وكيلك أن يستكشف تطبيقك ويكتب الاختبارات ويشغّلها. المرجع كاملاً بالأمر `npx fahis docs` (و`npx fahis docs yaml-tests` لصيغة الاختبار).

## English

Fahis: an Arabic-first, agent-native CLI for mobile and TV UI testing.

Install (`init` writes `fahis.config.json`; for Claude Code `CLAUDE.md`, `.mcp.json` and `.claude/skills/`; for Cursor `.cursor/mcp.json` and `.cursor/rules/fahis.mdc`; for Copilot `.vscode/mcp.json` and `.github/copilot-instructions.md`. `--agents claude` writes for one agent; `--agents=` writes only `fahis.config.json`.):

```
npm install --save-dev @pinsay/fahis
npx @pinsay/fahis init
```

The prebuilt binary arrives in a platform package (`@pinsay/fahis-<os>-<cpu>`), an optionalDependency of this
package. Fahis never downloads a binary at install time or run time; there is no download fallback.

If you see "the platform package ... is not installed", reinstall without `--omit=optional` or `--no-optional`
(for example `npm install --include=optional`) and make sure the platform package version matches `@pinsay/fahis`.

## Use it with an AI agent

1. Install: `npm install --save-dev @pinsay/fahis` (or `npm i -g @pinsay/fahis`).
2. Run `npx fahis init`: it writes the config, the skills and the agent instructions, and connects the MCP server.
3. Approve the `fahis` MCP server when your agent asks.
4. Ask your agent to explore your app, write the tests and run them. The full reference is `npx fahis docs` (`npx fahis docs yaml-tests` for the test format).
