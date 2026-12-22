package i18n

var arPlatforms = map[string]string{
	"doctor.apple.status.pass":             "%s: سليم.",
	"doctor.apple.status.warn":             "%s: يعمل مع تحذير.",
	"doctor.apple.status.fail":             "%s: فشل.",
	"doctor.apple.status.not_applicable":   "%s: غير منطبق.",
	"doctor.apple.xcode_select.fix":        "ثبّت Xcode بنفسك واخترْه بالأمر `sudo xcode-select -s /Applications/Xcode.app`؛ فاحِص لا يثبّت Xcode أبدًا ولا يقبل اتفاقيات Apple.",
	"doctor.apple.xcodebuild.fix":          "الإصدار المُختبَر هو Xcode 27.2 (27B52)؛ قد تعمل إصدارات أخرى لكنها غير مُختبَرة.",
	"doctor.apple.simctl_runtimes.fix":     "ثبّت بيئة محاكي iOS 27.2 أو tvOS 27.2 من Xcode (Settings ثم Components).",
	"doctor.apple.wda_source.fix":          "إصدار فاحِص هذا غير متسق: أعد تثبيت فاحِص من إصدار رسمي.",
	"doctor.apple.physical_signing.fix":    "أجهزة iPhone وApple TV الفعلية غير مُختبَرة؛ استخدم محاكيات أسماؤها fahis-*.",
	"doctor.tv.status.pass":                "%s: سليم.",
	"doctor.tv.status.warn":                "%s: يعمل مع تحذير.",
	"doctor.tv.status.fail":                "%s: فشل.",
	"doctor.tv.status.not_applicable":      "%s: غير منطبق.",
	"doctor.tizen.tools.install":           "لاختبار تطبيق الويب في متصفح لا تحتاج إلى أيٍّ منهما: أضف هدف متصفح (fahis target add NAME --platform tizen --app ID --devtools http://127.0.0.1:9222) ثم شغّل doctor مرة أخرى. للتلفاز: ثبّت Tizen Studio مع إضافة التلفاز بنفسك وضع sdb وtizen في PATH؛ فاحِص لا يثبّتهما ولا يضمّنهما أبدًا.",
	"doctor.tizen.devtools.start":          "شغّل المتصفح مع --remote-debugging-port=<port> (المنفذ المذكور في targets.NAME.devtools) وافتح صفحة التطبيق فيه.",
	"doctor.tizen.tools.unqualified":       "أتمتة Tizen TV غير مُختبَرة على أجهزة فعلية؛ قد تختلف النتائج على تلفازك.",
	"doctor.webos.tools.install":           "ثبّت @webos-tools/cli بالإصدار 3.2.6 بنفسك (npm install -g @webos-tools/cli@3.2.6)؛ فاحِص لا يثبّت Node.js ولا حزم npm العامة أبدًا.",
	"doctor.webos.tools.version":           "ثبّت @webos-tools/cli بالإصدار 3.2.6، وهو الإصدار المُختبَر.",
	"doctor.webos.inspector_transport.fix": "أتمتة webOS غير متاحة في هذا الإصدار: نفق المفتّش من الشركة المصنّعة غير مقصور على الحلقة المحلية.",
}

func init() {
	for k, v := range arPlatforms {
		if _, dup := ar[k]; dup {
			panic("i18n: duplicate key " + k)
		}
		ar[k] = v
	}
}
