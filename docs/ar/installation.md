---
topic: installation
title: التثبيت
---

# التثبيت

يُوزّع فاحِص (Fahis) كملف ثنائي واحد بلغة Go دون الحاجة إلى Node.js أو Python أو بيئة Java على الجهاز المضيف (إعادة تشغيل YAML وخادم MCP و`doctor --fix` مدمجة فيه). المتطلبات الخارجية الخاصة بكل منصة (مثل `adb` ومحاكي Android) موضحة في [إعداد Android](android-setup.md).

> **ملاحظة:** فاحِص 0.1.21 منشور: npm وإصدارات GitHub Releases ومثبّت POSIX ومثبّت PowerShell متاحة الآن. أما مستودع Homebrew (`pinsay-dev/tap`) وScoop وWinget فلم تُنشر بعد. ويمكنك أيضاً البناء من المصدر بـ `go build -o fahis ./cmd/fahis` (إصدار Go كما في `go.mod`).

## القنوات

### Homebrew (macOS وLinux)

لم يُنشر بعد. عند نشر المستودع:

```sh
brew install pinsay-dev/tap/fahis
```

يتحقق Homebrew من الأرشيف مقابل بصمة SHA-256 الموجودة في الـ cask ويثق بالـ tap؛ ولا يتحقق من توقيع إصدار Fahis. يزيل الـ cask حجر التنزيل (quarantine) الخاص بنظام macOS من الملف الثنائي fahis بعد تثبيته. للتحقق من التوقيع استخدم مثبّت POSIX، أو تحقق من التنزيل اليدوي كما هو موضح في إصدارات GitHub Releases.

### مثبّت POSIX (macOS وLinux)

يتطلب مثبّت POSIX (`scripts/install.sh`) تمرير رقم إصدار محدد عبر `--version <X.Y.Z>` (دون حرف `v` في البداية؛ والقيمة `latest` غير مسموح بها)، كما يتطلب توفر **OpenSSL >= 1.1.1** مع دعم Ed25519 (`-rawin`) (مثلاً `brew install openssl@3` على macOS أو `apt-get install openssl` / `apk add openssl` على Linux).

التحقق من التوقيع والبصمة تلقائي ولا يمكن تخطّيه: يقوم المثبّت بتنزيل `manifest.json` و`manifest.json.sig` للإصدار المطلوب، والتحقق من توقيع Ed25519 باستخدام المفتاح العام المدمج، ومطابقة بصمة SHA-256 للأرشيف مع البيان الموقّع، ثم تثبيت الملف الثنائي `fahis` فقط.

**التنزيل والفحص والتشغيل (موصى به):**

استبدل `0.1.0` برقم الإصدار المحدد:

```sh
curl -fsSLO https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh
less install.sh
sh install.sh --version 0.1.0
```

**خيار السطر الواحد:**

```sh
curl -fsSL https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh | sh -s -- --version 0.1.0
```

**مجلد التثبيت ومتغير `PATH`:**

يُثبّت `install.sh` الملف `fahis` افتراضياً في `$HOME/.local/bin` (يمكن تغييره عبر `--dir <DIR>`). إذا لم يكن `$HOME/.local/bin` ضمن `PATH` لديك، أضفه إلى ملف تهيئة الصدفة:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

### macOS: تحذير Gatekeeper

الملفات الثنائية لإصدارات Fahis على macOS غير موقّعة بمعرّف Apple Developer ID وغير موثّقة (notarized). يتحقق مثبّت POSIX تلقائياً من توقيع Ed25519 لبيان إصدار Fahis، بينما يعتمد npm وHomebrew على السجل الخاص بكل منهما وعلى البصمة (checksum).

طرق التثبيت التالية لا تضع علامة الحجر (quarantine) وتعمل دون التحذير، وهي الموصى بها على macOS:

- npm: `npm install -g @pinsay/fahis`
- الـ cask الخاص بـ Homebrew بعد نشر المستودع (يزيل العلامة بعد التثبيت)
- مثبّت POSIX (`install.sh`، الذي ينزّل الملفات بـ curl أو wget)

أما أرشيف الإصدار الذي يُنزَّل من المتصفح فيحصل على علامة الحجر، ويعرض macOS الرسالة "Apple could not verify "fahis" is free of malware that may harm your Mac or compromise your privacy." وللإصلاح، تحقق أولاً من الأرشيف مقابل البيان الموقّع كما هو موضح في إصدارات GitHub Releases (التحقق اليدوي)، ثم:

```sh
xattr -d com.apple.quarantine /path/to/fahis
```

أو افتح System Settings > Privacy & Security > Open Anyway.

يُبلغ `fahis doctor` عن ذلك في الفحص `host.gatekeeper`.

### إصدارات GitHub Releases (التحقق اليدوي)

تُنشر الأرشيفات الجاهزة لأنظمة macOS (`arm64` و`amd64`) وLinux (`arm64` و`amd64`) وWindows (`arm64` و`amd64`) على صفحة [GitHub Releases](https://github.com/pinsay-dev/fahis/releases) إلى جانب `manifest.json` و`manifest.json.sig` و`checksums.txt`.

تحقق دائماً من صحة `manifest.json` باستخدام مفتاح Ed25519 العام الموثوق لفاحِص قبل الوثوق ببصمة أي أرشيف:

1. نزّل `manifest.json` و`manifest.json.sig` والأرشيف المناسب لنظام التشغيل والمعمارية من وسم الإصدار المحدد (مثلاً `v0.1.0`).
2. احفظ مفتاح Ed25519 العام الموثوق لإصدارات فاحِص في `pub.pem`، ثم فك ترميز توقيع base64 (الحقل الثالث في `manifest.json.sig`) وتحقق من `manifest.json` باستخدام OpenSSL >= 1.1.1:

```sh
awk '{ print $3 }' manifest.json.sig | openssl base64 -d -A > manifest.sig.bin
openssl pkeyutl -verify -pubin -inkey pub.pem -rawin -in manifest.json -sigfile manifest.sig.bin
```

3. تحقق من مطابقة بصمة SHA-256 للأرشيف مع القيمة المقابلة في `manifest.json` الموثّق (باستخدام `sha256sum` على Linux أو `shasum -a 256` على macOS).
4. استخرج `fahis` (أو `fahis.exe` على Windows) في مجلد ضمن `PATH`.
5. تأكد من التثبيت:

```sh
fahis version
```

## npm

```sh
npm install -g @pinsay/fahis
# or, without installing:
npx @pinsay/fahis version
```

يثبّت الغلاف `@pinsay/fahis` حزمة المنصة المطابقة (`@pinsay/fahis-<os>-<arch>`) ويشغّل ملفها التنفيذي. يتحقق npm من بصمة السلامة في السجل، لكنه لا يتحقق من توقيع إصدار فاحِص.

## مثبّت PowerShell (ويندوز)

يتطلب `scripts/install.ps1` قيمة `-Version` دقيقة، ويتحقق من البيان الموقَّع ومن SHA-256 للأرشيف كما يفعل مثبّت POSIX. ويثبّت في `%LOCALAPPDATA%\Programs\fahis` (غيّره بـ `-InstallDir`):

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.ps1 -OutFile install.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 -Version 0.1.0
```

## لم يُنشر بعد

- **Homebrew**: المستودع `pinsay-dev/tap`
- **Scoop** (ويندوز)
- **Winget** (ويندوز)

بعد التثبيت شغّل `fahis doctor --platform android`؛ ويمكن لـ `fahis doctor --fix` تثبيت Android SDK مُدار (راجع [doctor --fix وتراخيص SDK](doctor-licenses.md)).

راجع [مصفوفة الدعم](support-matrix.md) و[سياسة الإصدار](release-policy.md) لتفاصيل التسليم المرحلي.
