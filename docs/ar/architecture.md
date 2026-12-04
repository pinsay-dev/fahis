---
topic: architecture
title: البنية المعمارية
---

# البنية المعمارية

يفصل فاحِص (Fahis) بين طبقة النقل ودورة حياة الأجهزة الخاصة بكل منصة وبين دلالات الأتمتة المشتركة (استخلاص الشجرة، التنقيح، مراجع اللقطات، المحدّدات، التحققات، إعادة التشغيل، والتقارير). حزم المرحلة 3 (`orchestrator` و`healer` و`artifact` ومُصدّر HTML) منفّذة على فرع الدمج، وليست مُصدرة بعد.

## مخطط المكونات

```text
CLI / MCP / TypeScript client
              |
       Application services
              |
     Sessions and device leases
              |
 Runner / Compiler / Healer
              |
 Observation / Selector / Assertion engine
              |
       Driver interfaces
       /       |        \
 Android     Apple     TV web
 adb/UIA2    WDA       CDP
              |
        macOS worker where remote

Shared: configuration, privacy, artifacts, reports,
downloads, trust, diagnostics, resource scheduling
```

## حزم Go

| الحزمة | المسؤولية |
|---|---|
| `cmd/fahis` | نقطة دخول البرنامج |
| `internal/cli` | أوامر Cobra ومعالجة رموز الخروج |
| `internal/config` | التحميل الصارم وأولوية التكوين |
| `internal/errcode` | فهرس رموز الأخطاء وتجميع رموز الخروج |
| `internal/strictjson` | فك ترميز JSON الصارم (رفض المفاتيح المكررة والمتشابهة) |
| `internal/session` | عقود الجلسات، التسلسل، والاسترداد |
| `internal/orchestrator` | القبول وجدولة الموارد (المرحلة 3) |
| `internal/driver` | واجهات المشغّلات وأنواع القدرات |
| `internal/driver/android` | محوّل `adb` وUIA2 وIME |
| `internal/driver/apple` | WDA وأدوات Xcode وتحويل المنافذ (المرحلة 4) |
| `internal/driver/webtv` | طبقة CDP المشتركة واستخراج DOM (المرحلة 5) |
| `internal/driver/tizen` | دورة حياة Tizen واكتشاف التصحيح (المرحلة 5) |
| `internal/driver/webos` | دورة حياة webOS واكتشاف التصحيح (المرحلة 5) |
| `internal/distiller` | تحويل الشجرة وتقليمها |
| `internal/snapshot` | المراجع والترقيم والتسلسل والفروق |
| `internal/selector` | المطابقة الصارمة والعددية |
| `internal/arabic` | ملفات المطابقة العربية وتشخيص الاتجاه |
| `internal/action` | الإجراءات المعيارية |
| `internal/assertion` | شروط التحقق والمقارنة البصرية (المرحلة 2–3) |
| `internal/testspec` | ملفات YAML والتمثيل الوسيط للاختبارات (المرحلة 2) |
| `internal/compiler` | تصدير اليوميات (المرحلة 2) |
| `internal/runner` | إعادة التشغيل (المرحلة 2) |
| `internal/healer` | أدلة الإصلاح والترقيعات (المرحلة 3) |
| `internal/mcp` | الأدوات والموارد وطرق النقل (المرحلة 2) |
| `internal/worker` | خدمة العامل البعيد وعميله (المرحلة 4) |
| `internal/doctor` | الفحوصات ومثبّت Android |
| `internal/artifact` | التخزين والاحتفاظ (المرحلة 3) |
| `internal/redact` | تنقيح النصوص والسجلات والشجرة والصور |
| `internal/reporter` | تقارير JSON وJUnit وHTML (المرحلة 2–3) |
| `internal/download` | التنزيلات المحدودة والمتحقق منها |
| `internal/trust` | المصادقة والتواقيع |
| `internal/i18n` | الرسائل العربية والإنجليزية |
| `internal/buildinfo` | بيانات الإصدار والاعتماديات |
| `pkg/client` | أنواع عميل Go العامة المستقرة عند الإصدار |

تستورد حزم التلفاز الخاصة بالشركات حزمة `webtv`، ولا تستورد `webtv` أي حزمة خاصة بشركة. وتبقى الاستيرادات خالية من الدورات، ولا توجد حزمة `utils` عامة.
