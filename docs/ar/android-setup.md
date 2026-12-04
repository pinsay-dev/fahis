---
topic: android-setup
title: إعداد Android
---

# إعداد Android

تستهدف المرحلة 1 محاكيات Android باستخدام `adb` وملفات APK المقفلة لخادم `appium-uiautomator2-server`. لا يتطلب تشغيل فاحِص وجود خادم Appium مبني على Node.js أو بيئة Java على الجهاز المضيف.

## حزمة SDK وأداة `adb`

يستخدم فاحِص أداة `adb` المتوفرة في `PATH` أو داخل مسار Android SDK المهيّأ (`ANDROID_HOME` أو `ANDROID_SDK_ROOT` أو `--sdk-root`).

يمكنك تثبيت حزمة Android SDK platform-tools والمحاكي بنفسك، أو ترك `fahis doctor --fix` يثبّت SDK مُداراً: مثبّت بلغة Go يضع الأرشيفات المقفلة داخل `$FAHIS_HOME/android-sdk` دون الحاجة إلى `sdkmanager` أو `avdmanager` أو Java (راجع [doctor --fix وتراخيص SDK](doctor-licenses.md)).

## أجهزة AVD والوضع بلا واجهة

- تستخدم أجهزة AVD المُدارة (مع `doctor --fix`) المسار `ANDROID_AVD_HOME=$FAHIS_HOME/android-sdk/avd`.
- تبقى أجهزة AVD الخاصة بالمستخدم في مواقعها الحالية ولا يعدّلها فاحِص.
- افتراضياً، سيشغّل `fahis device start` المحاكي في الوضع بلا واجهة:

```text
emulator -avd NAME -no-window -no-audio -no-boot-anim
```

مرّر الخيار `--headed` لإزالة `-no-window`.

## تسريع العتاد حسب نظام التشغيل

لا يعطّل فاحِص تسريع العتاد بصمت أبداً. إذا لم يتوفر التسريع، يبلّغ `fahis doctor` عن ذلك صراحةً.

- **macOS:** يستخدم Apple Hypervisor.framework تلقائياً على معالجات Apple Silicon (`arm64`) وIntel (`amd64`).
- **Linux:** يتطلب KVM (إمكانية وصول المستخدم إلى `/dev/kvm`، عادةً عبر مجموعة `kvm`) وتفعيل المحاكاة الافتراضية للمعالج في BIOS/UEFI.
- **Windows:** يتطلب تفعيل Windows Hypervisor Platform (WHPX) أو Intel HAXM/AEHD في ميزات Windows وفي BIOS/UEFI.

## الحاويات والآلات الافتراضية (`ADB_SERVER_SOCKET`)

عند تشغيل فاحِص داخل حاوية Linux Docker أو آلة Windows افتراضية لا تدعم المحاكاة المتداخلة، اتصل بخادم `adb` يعمل على الجهاز المضيف.

على الجهاز المضيف (مثل macOS)، شغّل `adb` للاستماع على جميع الواجهات على المنفذ `5037`:

```sh
adb -a nodaemon server
```

داخل حاوية Linux:

```sh
export ADB_SERVER_SOCKET=tcp:host.docker.internal:5037
fahis devices --platform android
```

داخل آلة Windows افتراضية (استبدل العنوان بعنوان بوابة المضيف لديك):

```powershell
$env:ADB_SERVER_SOCKET="tcp:192.168.64.1:5037"
fahis devices --platform android
```

ملاحظة: لا تكشف خادم `adb` إلا على شبكات افتراضية محلية موثوقة. راجع [استكشاف الأخطاء وإصلاحها](troubleshooting.md) إذا ظهر الجهاز بحالة `unauthorized` أو تعذّر الوصول إليه.
