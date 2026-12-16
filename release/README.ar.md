# دليل إصدار فاحص (Fahis)

يوضّح هذا الدليل كيفية بناء إصدارات **فاحص** وتوقيعها والتحقق منها ونشرها عبر فريق العمليات (`devops`).

## المتطلبات الأساسية

يجب تثبيت الأدوات التالية على جهاز الإصدار قبل تنفيذ أي إصدار:

- **Go** (بنفس الإصدار المحدد في `go.mod`)
- **GoReleaser** الإصدار 2 (`goreleaser --version`، مختبَر على v2.20.3)
- **Syft** (`brew install syft` أو من إصدارات Anchore) -- مطلوب لتوليد ملفات SBOM لكل أرشيف وفق إعداد `sboms: artifacts: archive` في `.goreleaser.yaml`.
- **OpenSSL** بالإصدار 1.1.1 أو أحدث مع دعم Ed25519 (`-rawin`) للتحقق من التواقيع.
- **GitHub CLI** (`gh`) مسجَّل الدخول بصلاحيات النشر على مستودعَي `pinsay-dev/fahis` و`pinsay-dev/homebrew-tap`.

## قواعد حفظ مفاتيح التوقيع

1. **فصل مفاتيح التطوير عن مفاتيح الإنتاج.** يحتوي المستودع على المفتاح العام الإنتاجي (Ed25519، المعرّف `0349674986ee2885`، وُلّد في 2026-12-04) مضمَّناً في `internal/trust/keys.go` و`scripts/install.sh` و`scripts/install.ps1`. تشغيلات الاختبار التي توقّع بمفتاح تطوير مؤقت يجب أن تبني الملف التنفيذي والمثبّتات بالمفتاح العام لذلك المفتاح.
2. **يُمنع إدراج المفاتيح الخاصة في Git.** لا يجوز أبداً إضافة ملفات المفاتيح الخاصة إلى المستودع أو سجلات CI أو صور الحاويات أو أرشيفات الإصدار.
3. **التخزين والصلاحيات.** يُولَّد المفتاح الخاص الإنتاجي دون اتصال على جهاز إصدار موثوق أو مخزن عتادي بصلاحيات `0600`:
   ```sh
   go run ./release/signmanifest --generate-key /secure/path/fahis-release-signing.key
   ```
   وتُحفظ نسخة احتياطية مشفَّرة في خزنة الأسرار المعتمدة مع تقييد الوصول للمشغّلين المخوّلين فقط.
4. **عدم التوقيع التلقائي داخل GoReleaser.** جرى استبعاد خطوة توقيع البيان (`manifest.json`) عمداً من خطافات `after` في `.goreleaser.yaml` حتى لا يُتداول المفتاح الخاص إلا في خطوة التوقيع الصريحة.
5. **تدوير المفاتيح.** عند تدوير المفاتيح، يُحتفظ بالمفتاح العام السابق في `internal/trust/keys.go` خلال فترة الانتقال لتمكين العملاء الحاليين من التحقق من الإصدارات السابقة، مع تحديث معرّف المفتاح ومفتاح PEM العام الفعّال في `scripts/install.sh`.

## خطوات تنفيذ الإصدار

تتطلب جميع عمليات النشر موافقة صريحة من المشرفين. لا يجوز دفع الوسوم (tags) أو نشر أي إصدار دون موافقة.

### 1. التحقق من الإعدادات وبناء لقطة محلية

قبل إنشاء وسم الإصدار، نفّذ فحص الإعدادات واختبار التثبيت المحلي:

```sh
goreleaser check
sh scripts/install_test.sh
```

تأكّد من وجود جميع الأرشيفات الستة داخل `dist/` (`darwin` و`linux` و`windows` لكل من `arm64` و`amd64`).

### 2. إنشاء الوسم وبناء مسودة الإصدار

ينقل التزام الإصدار عنوان «غير مُصدَر بعد» في `CHANGELOG.md` وعنوان `Unreleased` في `CHANGELOG.en.md` إلى `X.Y.Z (date)`. تقرأ صفحات النتائج الإصدار الحالي من `CHANGELOG.en.md`، لذا أعد توليد الموقع في الالتزام نفسه وشغّل البوابة قبل إنشاء الوسم، وإلا فشل `go test ./...` في `before.hooks` الخاصة بـ GoReleaser (`TestSiteUpToDate`):

```sh
go run ./internal/benchsite/gen
sh scripts/check.sh
```

نفّذ الالتزام، ثم شغّل بوابة الإصدار على ذلك الالتزام. لا تُنشئ الوسم إذا طبعت سطر `FAIL`:

```sh
sh scripts/release-readiness.sh
```

أنشئ وسماً موثّقاً `vX.Y.Z` على الالتزام المعتمد في فرع `main`، ثم شغّل GoReleaser لبناء الأرشيفات وقيم التحقق وملفات SBOM ومسودة إصدار GitHub (`release.draft: true`):

```sh
git tag -a vX.Y.Z -m "Release vX.Y.Z"
git push origin vX.Y.Z
goreleaser release --clean
```

ينفّذ `.goreleaser.yaml` أمري `go mod tidy` و`go test ./...` في `before.hooks`، ويبني ملفات تنفيذية ساكنة (`CGO_ENABLED=0` و`-trimpath`)، وينشئ الأرشيفات الستة متضمنة `LICENSE` و`NOTICE` و`THIRD_PARTY_NOTICES.md` و`README.md` و`README.en.md` و`drivers.lock.json` (عند وجوده)، ويولّد `checksums.txt` بخوارزمية SHA-256، ويفهرس ملفات SBOM عبر `syft`، وينشئ **مسودة** إصدار على `pinsay-dev/fahis`، ويحدّث Homebrew tap (`pinsay-dev/homebrew-tap`) للإصدارات غير التجريبية (`skip_upload: auto`).

### 3. بناء وتوقيع `manifest.json`

وقّع مخرجات الإصدار في `dist/` باستخدام المفتاح الخاص الإنتاجي Ed25519:

```sh
go run ./release/signmanifest \
  --key /secure/path/fahis-release-signing.key \
  --dist dist \
  --version X.Y.Z
```

تكتب هذه الخطوة ملفات `dist/manifest.json` و`dist/manifest.json.sig` (`fahis-signature-v1 <keyid> <base64-sig>`) و`dist/manifest.json.sshsig`. تحمل الملفات الثلاثة بياناً موقَّعاً واحداً بصيغتين: `.sig` توقيع Ed25519 خام يتحقق منه `scripts/install.sh` و`fahis update` بالمفتاح المضمَّن؛ و`.sshsig` توقيع OpenSSH بصيغة SSHSIG (النطاق `fahis-release`، والتجزئة `sha512`) لبايتات البيان نفسها وبالمفتاح نفسه، يتحقق منه `scripts/install.ps1` عبر `ssh-keygen -Y verify` في ويندوز (لا يملك ويندوز مدقّق Ed25519 من OpenSSL). يطبع الأمر `go run ./release/signmanifest --key <key> --print-allowed-signer` سطر `allowed_signers` الذي يضمّنه `install.ps1`؛ ارفع الملفات الثلاثة مع الإصدار، وعند استبدال المفتاح حدّث `scripts/install.ps1` أيضاً. لا تتحقق حزم npm من أي من التوقيعين: فهي تحمل الملفات التنفيذية من أرشيفات الإصدار، وقد تحقق بانيها من SHA-256 لكل أرشيف مقابل `checksums.txt` وقت التعبئة، ثم تسري سلامة سجل npm نفسه بعد النشر. فحص المجاميع ليس مصادقة للناشر (SPEC §19.4).

### 4. التحقق قبل النشر

1. تحقّق من `dist/manifest.json.sig` مقابل `dist/manifest.json` باستخدام OpenSSL >= 1.1.1 والمفتاح العام الإنتاجي بصيغة PEM:
   ```sh
   awk '{print $3}' dist/manifest.json.sig | openssl base64 -d -A > /tmp/manifest.sig.bin
   openssl pkeyutl -verify -pubin -inkey /path/to/pub.pem -rawin \
     -in dist/manifest.json -sigfile /tmp/manifest.sig.bin
   rm -f /tmp/manifest.sig.bin
   ```
2. تحقّق من تطابق جميع قيم SHA-256 في `dist/checksums.txt` مع ما ورد في `dist/manifest.json`.
3. اختبر `scripts/install.sh` محلياً مقابل `dist/` (باستخدام `FAHIS_INSTALL_BASE_URL=http://127.0.0.1:8799`) وفي حاوية Linux نظيفة (`alpine:3.21`).
4. ابنِ حزم npm داخل `dist/npm` (`sh scripts/npm-pack.sh dist X.Y.Z`)، ثم شغّل البوابة على كل ما سيُنشر. يجب ألا تطبع أي سطر `FAIL`:
   ```sh
   sh scripts/release-readiness.sh --dist dist
   ```

### 5. رفع البيان الموقَّع والنشر

ارفع ملفات `dist/manifest.json` و`dist/manifest.json.sig` و`dist/manifest.json.sshsig` إلى مسودة إصدار GitHub، وراجع ملاحظات الإصدار وقائمة الملفات، ثم انشر الإصدار:

```sh
gh release upload vX.Y.Z dist/manifest.json dist/manifest.json.sig dist/manifest.json.sshsig --repo pinsay-dev/fahis
gh release edit vX.Y.Z --draft=false --repo pinsay-dev/fahis
```

بعد النشر، أجرِ فحصاً أخيراً على جهاز نظيف باستخدام `scripts/install.sh --version X.Y.Z` مقابل رابط إصدار GitHub المباشر.
