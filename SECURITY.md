# السياسة الأمنية / Security Policy

## النسخة العربية

### الإصدارات المدعومة

قبل الوصول إلى الإصدار `1.0`، يتلقى **أحدث إصدار ثانوي (latest minor)** فقط التحديثات الأمنية. يُرجى الترقية إلى أحدث إصدار متاح قبل الإبلاغ عن أي مشكلة أمنية.

### الإبلاغ عن ثغرة أمنية

يُرجى **عدم** الإبلاغ عن الثغرات الأمنية عبر بلاغات GitHub العامة أو طلبات السحب.

أبلغ عن الثغرات الأمنية بشكل سري عبر إحدى الطريقتين التاليتين:

1. **إشعارات GitHub الأمنية (GitHub Security Advisories):** استخدم زر **"Report a vulnerability"** في تبويب Security داخل المستودع.
2. **البريد الإلكتروني:** أرسل تفاصيل الثغرة إلى `security@pinsay.dev`.

نلتزم بالرد على جميع البلاغات الأمنية خلال **5 أيام عمل** (5 working days) لتأكيد الاستلام ومناقشة الخطوات التالية.

### ضمن النطاق (In Scope)

تشمل هذه السياسة الحدود والضوابط الأمنية التالية في فاحص:

- **حدود رمز ومقبس لوحة المفاتيح (IME token/socket boundary):** التحقق من الرمز المميز وعزل الاتصال بين المضيف ولوحة الإدخال.
- **مصادقة mTLS للعمال (Worker mTLS):** التحقق المتبادل من الشهادات وأمان الاتصال بين العقد والعمال.
- **تنقيح البيانات الحساسة (Redaction):** منع تسرب الأسرار والرموز والبيانات الشخصية في المخرجات والسجلات واللقطات.
- **تقييد المسارات (Path confinement):** منع الخروج من المسارات المصرح بها عند القراءة أو الكتابة أو استخراج الملفات.
- **التحقق من التنزيلات (Download verification):** التحقق من سلامة ومصدر الحزم والملفات الثنائية المنزّلة.
- **مصادقة خادم MCP عبر HTTP (MCP HTTP auth):** ضوابط المصادقة والوصول لنقاط نهاية MCP عبر HTTP.

### خارج النطاق (Out of Scope)

- **المضيف الموثوق والمصرّح له عبر ADB (Trusted ADB-authorized host):** يُعد المضيف الذي يمتلك صلاحية ADB موثوقة متميزاً بالتصميم (privileged by design، وفقاً للمواصفة SPEC §13.3). وبالتالي فإن السيناريوهات التي تفترض سيطرة المهاجم مسبقاً على مضيف ADB موثوق تقع خارج نطاق هذه السياسة.

---

## English

### Supported Versions

Before version `1.0`, only the **latest minor** release receives security updates. Please upgrade to the latest release before reporting a security issue.

### Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues or pull requests.

Report vulnerabilities privately using one of the following channels:

1. **GitHub Security Advisories:** Use the **"Report a vulnerability"** button in the repository's Security tab.
2. **Email:** Send a detailed report to `security@pinsay.dev`.

We will acknowledge and respond to security reports within **5 working days**.

### In Scope

The following security boundaries and controls in Fahis are in scope:

- **IME token/socket boundary:** token validation and isolation between the host and the input method endpoint.
- **Worker mTLS:** mutual TLS authentication and transport security for worker connections.
- **Redaction:** preventing leakage of secrets, tokens, and personal data in outputs, logs, and captures.
- **Path confinement:** preventing path traversal or escaping allowed directories during file operations.
- **Download verification:** integrity and authenticity checks for downloaded binaries and artifacts.
- **MCP HTTP auth:** authentication and access controls for MCP HTTP endpoints.

### Out of Scope

- **Trusted ADB-authorized host:** A host with an authorized ADB connection is privileged by design (see SPEC §13.3). Scenarios that assume an attacker already controls a trusted ADB-authorized host are out of scope.
