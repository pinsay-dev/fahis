package reporter

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"os"
	"strings"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// HTMLFile is the report file name inside a run directory.
const HTMLFile = "report.html"

const maxInlineImage = 10 << 20

var (
	//go:embed templates/report.html.tmpl
	htmlTemplateSrc string
	//go:embed templates/report.css
	reportCSS string

	// cspPolicy allows only the embedded stylesheet (by hash) and data: images (SPEC §17.4).
	cspPolicy = func() string {
		sum := sha256.Sum256([]byte(reportCSS))
		return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) +
			"'; img-src data:; base-uri 'none'; form-action 'none'"
	}()

	pngSignature = []byte("\x89PNG\r\n\x1a\n")
)

// RenderOptions are the options of every format; only html reads them.
type RenderOptions struct {
	Lang i18n.Lang // ar (default when empty) or en: the HTML UI language and direction
	// LoadArtifact returns an artifact's bytes for inline images; nil means "no images" (artifacts are listed only).
	// See RunDirLoader for the loader that reads from a run directory.
	LoadArtifact func(a runner.Artifact) ([]byte, error)
}

// Category is a §18 report category.
type Category string

const (
	CatAssertionFailure   Category = "assertion_failure"
	CatSelectorFailure    Category = "selector_failure"
	CatCapabilityOmission Category = "capability_omission"
	CatInfrastructure     Category = "infrastructure_failure"
	CatOptionalSkip       Category = "optional_skip"
	CatFlakyPass          Category = "flaky_pass"
	CatUnappliedRepair    Category = "unapplied_repair"
	CatBaselineCandidate  Category = "baseline_candidate"
)

var categoryOrder = []Category{CatAssertionFailure, CatSelectorFailure, CatCapabilityOmission, CatInfrastructure,
	CatOptionalSkip, CatFlakyPass, CatUnappliedRepair, CatBaselineCandidate}

// Categorize returns the categories of one test, deduplicated, in the order of the constants above.
func Categorize(t Test) []Category {
	has := map[Category]bool{}
	for _, a := range t.Attempts {
		for _, s := range a.Steps {
			waitOrAssert := s.Op == "wait" || s.Op == "assert"
			switch s.ErrorCode {
			case "ASSERTION_FAILED":
				has[CatAssertionFailure] = true
			case "WAIT_TIMEOUT":
				if waitOrAssert {
					has[CatAssertionFailure] = true
				} else {
					has[CatSelectorFailure] = true
				}
			case "ACTION_TIMEOUT":
				if !waitOrAssert {
					has[CatSelectorFailure] = true
				}
			case "ELEMENT_NOT_FOUND", "AMBIGUOUS_SELECTOR", "STALE_REFERENCE":
				has[CatSelectorFailure] = true
			case "UNSUPPORTED_CAPABILITY":
				if s.Status == runner.StepFailed {
					has[CatCapabilityOmission] = true
				}
			case "BASELINE_NOT_FOUND":
				has[CatBaselineCandidate] = true
			}
			if s.Status == runner.StepSkipped {
				has[CatOptionalSkip] = true
			}
		}
	}
	for _, a := range t.Artifacts {
		if a.Kind == "baseline_candidate" {
			has[CatBaselineCandidate] = true
		}
	}
	switch t.Result {
	case runner.InfrastructureError:
		has[CatInfrastructure] = true
	case runner.Skipped:
		has[CatOptionalSkip] = true
	case runner.Flaky:
		has[CatFlakyPass] = true
	}
	if t.Repair.Status != "" && t.Repair.Status != "none" {
		has[CatUnappliedRepair] = true
	}
	var out []Category
	for _, c := range categoryOrder {
		if has[c] {
			out = append(out, c)
		}
	}
	return out
}

var htmlText = map[i18n.Lang]map[string]string{
	i18n.AR: {
		"title": "تقرير فحص", "run_id": "معرّف التشغيل", "version": "إصدار فحص", "started": "البدء", "duration": "المدة",
		"ms": "مللي ثانية", "exit_code": "رمز الخروج", "privacy": "الخصوصية", "screenshots": "لقطات الشاشة", "video": "الفيديو", "video.note": "الفيديو غير منقّح.",
		"yes": "نعم", "no": "لا", "summary": "الملخص", "total": "الإجمالي",
		"result.passed": "نجح", "result.failed": "فشل", "result.flaky": "متقلب (نجح عند الإعادة)",
		"result.skipped": "تم التخطي", "result.infrastructure_error": "خطأ في البنية",
		"path": "المسار", "target": "الهدف", "platform": "المنصة", "device": "الجهاز", "cloud": "جهاز سحابي", "cloud_dashboard": "لوحة TestingBot", "app": "التطبيق",
		"required_assertions": "التحققات المطلوبة المنفذة", "categories": "التصنيفات", "cleanup_error": "خطأ التنظيف",
		"repair": "الإصلاح", "attempt": "المحاولة", "step_id": "الخطوة", "op": "العملية", "status": "الحالة",
		"error_code": "رمز الخطأ", "message": "الرسالة", "outcome": "النتيجة", "check": "التحقق",
		"status.passed": "نجحت", "status.failed": "فشلت", "status.skipped": "تم تخطيها", "status.not_run": "لم تُنفذ",
		"cat.assertion_failure": "فشل تحقق", "cat.selector_failure": "فشل محدد", "cat.capability_omission": "قدرة غير مدعومة",
		"cat.infrastructure_failure": "فشل في البنية", "cat.optional_skip": "تخطٍّ اختياري", "cat.flaky_pass": "نجاح متقلب",
		"cat.unapplied_repair": "إصلاح غير مطبّق", "cat.baseline_candidate": "مرشح للمرجع",
		"ev.expected": "المتوقع", "ev.actual": "الفعلي", "ev.warning": "تحذير", "ev.screenshot": "لقطة الفشل",
		"expected_failure": "فشل متوقع", "failed_as_expected": "فشل كما هو متوقع عند الخطوة",
		"artifacts": "الملفات المرفقة", "note.privacy": "الصورة غير معروضة (سياسة الخصوصية)",
		"note.unavailable": "الملف غير متاح أو منتهي الصلاحية",
		"note.expired":     "انتهت صلاحية الملف وحُذف (سياسة الاحتفاظ)", "note.not_embedded": "الملف مدرج فقط",
		"note.invalid": "الصورة لم تجتز فحوص السلامة ولم تُعرض",
		"md.title":     "تشغيل فحص", "md.test": "الاختبار", "md.result": "النتيجة", "md.step": "الخطوة",
		"rt.title": "زمن الاستجابة", "rt.key": "المفتاح", "rt.round": "الجولة", "rt.median": "الوسيط", "rt.range": "الأسرع إلى الأبطأ",
		"rt.middle": "الـ80% الوسطى", "rt.none": "بلا استجابة", "rt.of": "%d من %d",
		"rt.notimes": "لا تُعرض أزمنة لهذه الجولة: ضغطةٌ بقيت بلا استجابة، وقد يعود تغيير متأخر إلى ضغطة أخرى.",
		"rt.limit":   "الحد", "rt.nolimit": "لا يوجد", "rt.slow": "إبطاء المعالج: المطلوب %d×، والمقيس %.1f×", "rt.slowasked": "إبطاء المعالج: المطلوب %d×",
		"rt.in": "العنصر المراقَب", "rt.browser": "المتصفح",
		"rt.note":  "قيس هذا في متصفح على حاسوب. استخدمه للمقارنة بين نسخ التطبيق؛ فهو ليس سرعة التلفاز.",
		"ly.title": "الطبقات", "ly.all": "كل الطبقات", "ly.draw": "الطبقات التي تُرسم", "ly.mem": "الذاكرة (تقدير)", "ly.max": "الحد الأقصى",
		"ly.size": "المقاس", "ly.why": "سبب المتصفح", "ly.el": "العنصر", "ly.noel": "لا عنصر", "ly.largest": "أكبر الطبقات",
		"ly.note": "عدد الطبقات خاص بإصدار هذا المتصفح. لا تقارنه بإصدار آخر ولا تستخدم الحد الأقصى نفسه معه.",
		"unit.mb": "ميغابايت", "unit.kb": "كيلوبايت",
		"tl.title": "قبل الفشل", "tl.time": "الوقت (UTC)", "tl.before": "قبل الفشل بـ", "tl.what": "ما حدث", "tl.step": "الخطوة",
		"tl.kind.step": "بدأت الخطوة: %s", "tl.kind.key": "أُرسل المفتاح: %s", "tl.key.no": "المفتاح %s: غير مؤكَّد",
		"tl.kind.fill": "أُرسل نص (لا يُعرض)", "tl.kind.erase": "أُرسل طلب مسح", "tl.text.no": "إدخال نص: غير مؤكَّد",
		"tl.kind.measure": "measure_response: \u200f%s، عدد الضغطات المقيسة %d", "tl.measure.none": "measure_response: \u200f%s",
		"tl.reply.browser": "ردّ المتصفح خلال %d مللي ثانية", "tl.reply.device": "ردّ الجهاز خلال %d مللي ثانية",
		"tl.reply.browser.fast": "ردّ المتصفح في أقل من مللي ثانية", "tl.reply.device.fast": "ردّ الجهاز في أقل من مللي ثانية",
		"tl.note":  "«أُرسل» تعني أن فاحِص أرسل المفتاح وأن المتصفح أو الجهاز ردّ. ولا يُعرف هل استلمته الصفحة أو التطبيق أو تعامل معه.",
		"tl.count": "المفاتيح المرسلة: %d؛ غير المؤكَّدة: %d", "tl.none": "لم يُرسل press_dpad ولا press_key قبل الفشل.",
		"tl.unavailable": "المفاتيح المرسلة غير متاحة على هدف يعمل عبر worker.",
		"tl.cut.keys":    "لم يُعرض %d من المفاتيح وعمليات الإدخال والقياسات الأقدم", "tl.cut.steps": "لم يُعرض %d من بدايات الخطوات الأقدم",
		"tl.last":      "آخر %d من %d صفاً؛ وكلها في run.json وتقرير HTML.",
		"tl.last.more": "آخر %d من %d صفاً، وقبلها آخر مفتاح أو نص أُرسل وأول خطأ بعده إن لم يكونا بينها؛ وكلها في run.json وتقرير HTML.",
		"tl.gap":       "… لم يُعرض %d من الصفوف", "tl.gap.one": "… لم يُعرض %d من الصفوف",
		"tl.page_start": "بدأ تحميل الصفحة", "tl.page_loaded": "اكتمل تحميل الصفحة",
		"tl.src.console": "الكونسول، %s", "tl.src.exception": "خطأ غير مُعالَج",
		"tl.src.rejection": "رفض وعد (promise) غير مُعالَج", "tl.src.browser": "رسالة من المتصفح، %s",
		"tl.lvl.error": "خطأ", "tl.lvl.warning": "تحذير", "tl.lvl.info": "معلومة", "tl.lvl.log": "سجل", "tl.lvl.debug": "تصحيح",
		"tl.short": "مختصَر", "tl.order": "الترتيب غير مؤكَّد",
		"tl.c.count":       "أخطاء الصفحة: %d؛ أسطر الكونسول: %d",
		"tl.c.off":         "كونسول الصفحة غير مسجَّل. لتسجيله بعد الفشل اضبط \"privacy\": {\"failureConsole\": \"errors\"} في fahis.config.json.",
		"tl.c.none":        "لا يحتفظ المتصفح بأي رسائل كونسول من هذا الاختبار.",
		"tl.c.none.errors": "لا يحتفظ المتصفح بأي أخطاء من هذا الاختبار (تُسجَّل الأخطاء فقط).",
		"tl.c.failed":      "تعذّرت قراءة الكونسول: %s.",
		"tl.r.no_answer":   "لم تردّ الصفحة أو المتصفح في الوقت المحدد", "tl.r.refused": "رفض المتصفح اتصالاً ثانياً بالصفحة",
		"tl.r.no_command": "هذا المتصفح لا يدعم الأوامر اللازمة", "tl.r.closed": "انقطع الاتصال قبل الاكتمال",
		"tl.r.too_many_values": "عدد القيم الخاصة التي يجب إخفاؤها كبير جداً",
		"tl.c.unsupported":     "يُسجَّل الكونسول على أهداف التلفاز في المتصفح فقط.",
		"tl.c.keeps":           "يحتفظ المتصفح بآخر الأسطر فقط (نحو 1000، وأقل إن كانت طويلة)؛ وقد تنقص أسطر أقدم، ومنها الأخطاء.",
		"tl.c.full":            "كانت قائمة المتصفح ممتلئة: أسطر أقدم، ومنها الأخطاء، ناقصة أو قد تكون ناقصة.",
		"tl.c.reloaded":        "حُمّلت الصفحة أثناء هذا الاختبار: فُقدت الأسطر السابقة لذلك.",
		"tl.c.clock":           "أوقات الصفحة دقيقة في حدود ±%d مللي ثانية.",
		"tl.c.approx":          "أوقات الصفحة تقريبية.",
		"tl.c.cut":             "لم يُعرض %d من الأسطر الأقدم",
		"tl.c.earlier":         "لم يُعرض %d من الأسطر السابقة، منها %d أخطاء: قد تخص اختباراً آخر",
		"tl.c.long":            "لم يُقرأ %d من الأسطر الأطول من 1 ميغابايت",
		"tl.c.cut.one":         "لم يُعرض %d من الأسطر الأقدم",
		"tl.c.earlier.one":     "لم يُعرض %d من الأسطر السابقة، منها %d أخطاء: قد تخص اختباراً آخر",
		"tl.c.long.one":        "لم يُقرأ %d من الأسطر الأطول من 1 ميغابايت",
		"tl.c.private":         "أخفى فاحِص ما يعرف أنه خاص. ولا يمكنه التعرف على كل اسم أو رمز أو قيمة مرمّزة: اقرأ هذه الأسطر قبل مشاركتها.",
		"tl.c.uncertain":       "«الترتيب غير مؤكَّد» تعني أن السطر قد يكون سبق المفتاح المجاور له أو تلاه.",
		"tl.joined":            "%s، وآخرها %s، قبل الفشل بـ %s ث",
		"tl.c.incomplete":      "لم يتّسع الوقت لإخفاء القيم الخاصة في كل الأسطر: قد تكون الأعداد وأوقات البداية ناقصة.",
	},
	i18n.EN: {
		"title": "Fahis report", "run_id": "Run ID", "version": "Fahis version", "started": "Started", "duration": "Duration",
		"ms": "ms", "exit_code": "Exit code", "privacy": "Privacy", "screenshots": "Screenshots", "video": "Video", "video.note": "Video is not redacted.",
		"yes": "yes", "no": "no", "summary": "Summary", "total": "Total",
		"result.passed": "passed", "result.failed": "failed", "result.flaky": "flaky (passed on retry)",
		"result.skipped": "skipped", "result.infrastructure_error": "infrastructure error",
		"path": "Path", "target": "Target", "platform": "Platform", "device": "Device", "cloud": "Cloud device", "cloud_dashboard": "TestingBot dashboard", "app": "App",
		"required_assertions": "Required assertions executed", "categories": "Categories", "cleanup_error": "Cleanup error",
		"repair": "Repair", "attempt": "Attempt", "step_id": "Step", "op": "Operation", "status": "Status",
		"error_code": "Error code", "message": "Message", "outcome": "Outcome", "check": "Check",
		"status.passed": "passed", "status.failed": "failed", "status.skipped": "skipped", "status.not_run": "not run",
		"cat.assertion_failure": "assertion failure", "cat.selector_failure": "selector failure", "cat.capability_omission": "capability omission",
		"cat.infrastructure_failure": "infrastructure failure", "cat.optional_skip": "optional skip", "cat.flaky_pass": "flaky pass",
		"cat.unapplied_repair": "unapplied repair", "cat.baseline_candidate": "baseline candidate",
		"ev.expected": "expected", "ev.actual": "actual", "ev.warning": "warning", "ev.screenshot": "failure screenshot",
		"expected_failure": "expected failure", "failed_as_expected": "failed as expected at",
		"artifacts": "Artifacts", "note.privacy": "image not shown (privacy policy)",
		"note.unavailable": "artifact unavailable or expired",
		"note.expired":     "artifact expired and was pruned (retention policy)", "note.not_embedded": "artifact listed only",
		"note.invalid": "image failed integrity checks and is not shown",
		"md.title":     "Fahis run", "md.test": "Test", "md.result": "Result", "md.step": "Step",
		"rt.title": "Response time", "rt.key": "Key", "rt.round": "Round", "rt.median": "Median", "rt.range": "Fastest to slowest",
		"rt.middle": "Middle 80%", "rt.none": "No response", "rt.of": "%d of %d",
		"rt.notimes": "No times are shown for this round: a press had no response, and a late change could belong to another press.",
		"rt.limit":   "Limit", "rt.nolimit": "none", "rt.slow": "CPU slowdown: asked %dx, measured %.1fx", "rt.slowasked": "CPU slowdown: asked %dx",
		"rt.in": "Watched element", "rt.browser": "Browser",
		"rt.note":  "Measured in a desktop browser. Use it to compare builds; it is not the TV's speed.",
		"ly.title": "Layers", "ly.all": "All layers", "ly.draw": "Layers that draw", "ly.mem": "Memory (estimate)", "ly.max": "Maximum",
		"ly.size": "Size", "ly.why": "Browser's reason", "ly.el": "Element", "ly.noel": "no element", "ly.largest": "Largest layers",
		"ly.note": "Layer counts belong to this browser version. Do not compare them, or reuse a maximum, with another version.",
		"unit.mb": "MB", "unit.kb": "KB",
		"tl.title": "Before the failure", "tl.time": "Time (UTC)", "tl.before": "Before the failure", "tl.what": "What happened", "tl.step": "Step",
		"tl.kind.step": "step started: %s", "tl.kind.key": "key sent: %s", "tl.key.no": "key %s: not confirmed",
		"tl.kind.fill": "text sent (not shown)", "tl.kind.erase": "erase sent", "tl.text.no": "text entry: not confirmed",
		"tl.kind.measure": "measure_response: %s, %d measured presses", "tl.measure.none": "measure_response: %s",
		"tl.reply.browser": "the browser replied in %d ms", "tl.reply.device": "the device replied in %d ms",
		"tl.reply.browser.fast": "the browser replied in under 1 ms", "tl.reply.device.fast": "the device replied in under 1 ms",
		"tl.note":  `"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.`,
		"tl.count": "Keys sent: %d; not confirmed: %d", "tl.none": "No press_dpad or press_key was sent before the failure.",
		"tl.unavailable": "Sent keys are not available on a worker target.",
		"tl.cut.keys":    "%d older keys, text entries and measurements not shown", "tl.cut.steps": "%d older step starts not shown",
		"tl.last":      "The last %d of %d rows; all are in run.json and the HTML report.",
		"tl.last.more": "The last %d of %d rows, and before them the last key or text sent and the first error after it, where they are not among those; all are in run.json and the HTML report.",
		"tl.gap":       "… %d rows not shown", "tl.gap.one": "… %d row not shown",
		"tl.page_start": "the page started loading", "tl.page_loaded": "the page finished loading",
		"tl.src.console": "console, %s", "tl.src.exception": "uncaught error",
		"tl.src.rejection": "unhandled promise rejection", "tl.src.browser": "browser message, %s",
		"tl.lvl.error": "error", "tl.lvl.warning": "warning", "tl.lvl.info": "info", "tl.lvl.log": "log", "tl.lvl.debug": "debug",
		"tl.short": "shortened", "tl.order": "order uncertain",
		"tl.c.count":       "Page errors: %d; console lines: %d",
		"tl.c.off":         "The page's console is not recorded. To record it after a failure, set \"privacy\": {\"failureConsole\": \"errors\"} in fahis.config.json.",
		"tl.c.none":        "The browser holds no console messages from this test.",
		"tl.c.none.errors": "The browser holds no errors from this test (only errors are recorded).",
		"tl.c.failed":      "The console could not be read: %s.",
		"tl.r.no_answer":   "the page or the browser did not answer in time", "tl.r.refused": "the browser refused a second connection to the page",
		"tl.r.no_command": "this browser does not have the commands", "tl.r.closed": "the connection ended early",
		"tl.r.too_many_values": "there were too many private values to mask",
		"tl.c.unsupported":     "The console is recorded only on browser TV targets.",
		"tl.c.keeps":           "The browser keeps only its last lines (about 1,000, fewer when they are long); older ones, errors included, may be missing.",
		"tl.c.full":            "The browser's list was full: older lines, errors included, are missing or may be.",
		"tl.c.reloaded":        "The page loaded during this test: lines from before that are lost.",
		"tl.c.clock":           "Page times are exact to ±%d ms.",
		"tl.c.approx":          "Page times are approximate.",
		"tl.c.cut":             "%d older lines not shown",
		"tl.c.earlier":         "%d earlier lines, %d of them errors, not shown: they may belong to another test",
		"tl.c.long":            "%d lines longer than 1 MB were not read",
		"tl.c.cut.one":         "%d older line not shown",
		"tl.c.earlier.one":     "%d earlier line, %d of them errors, not shown: it may belong to another test",
		"tl.c.long.one":        "%d line longer than 1 MB was not read",
		"tl.c.private":         "Fahis masked what it knows to be private. It cannot recognise every name, token or encoded value: read these lines before you share them.",
		"tl.c.uncertain":       `"Order uncertain" means that the line may have come before or after the key next to it.`,
		"tl.joined":            "%s, last at %s, %s s before the failure",
		"tl.c.incomplete":      "Not every line could be masked in time: counts and first times may be incomplete.",
	},
}

// valueText translates the raw machine values the reports show (results, outcomes, repair status, privacy
// policy). Unknown values stay raw; English is always raw.
var valueText = map[i18n.Lang]map[string]string{
	i18n.AR: {
		"passed": "نجح", "failed": "فشل", "flaky": "متذبذب", "skipped": "متخطّى", "infrastructure_error": "خطأ في البيئة",
		"confirmed": "مؤكَّد", "uncertain": "غير مؤكَّد", "none": "لا يوجد", "repaired": "أُصلح", "proposed": "مقترَح",
		"off": "متوقفة", "on": "مفعّلة", "failures": "عند الفشل فقط", "all": "كلها",
		"unknown": "غير معروف", "not_started": "لم تبدأ", "available": "متاح", "masked": "مُقنَّعة", "explicit": "عند الطلب الصريح فقط",
	},
}

// Value returns the display form of a raw report value in lang.
func Value(lang i18n.Lang, raw string) string {
	if v, ok := valueText[lang][raw]; ok {
		return v
	}
	return raw
}

type stepView struct {
	Step
	StatusLabel string
	ShotSrc     template.URL // failure screenshot, embedded like every artifact image
	ShotNote    string
	Measures    []measureView // the step's response times and layers; nil for any other step
	Timeline    *timelineView // the attempt's timeline, on its failed step; nil otherwise
}

type attemptView struct {
	A           Attempt
	ResultClass string
	ResultLabel string
	Steps       []stepView
	After       *timelineView // a timeline with no matching failed step, after the attempt's table
}

type artifactView struct {
	A    runner.Artifact
	Note string
	Src  template.URL
}

type testView struct {
	T           Test
	ResultClass string
	ResultLabel string
	Cats        []string
	Attempts    []attemptView
	Artifacts   []artifactView
}

type pageView struct {
	Lang, Dir      string
	CSPMeta        template.HTML // constant, built from the embedded CSS hash; never app text
	CSS            template.CSS
	Run            *Record
	Started, Video string
	Tests          []testView
}

// RenderHTML renders the bilingual offline HTML report: one self-contained file, no scripts, no external URL.
func RenderHTML(rec *Record, o RenderOptions) ([]byte, error) {
	lang := o.Lang
	if lang == "" {
		lang = i18n.AR
	}
	tbl, ok := htmlText[lang]
	if !ok {
		lang, tbl = i18n.AR, htmlText[i18n.AR]
	}
	tr := func(k string) string { return tbl[k] }
	resultClass := func(r runner.Result) string { return strings.ReplaceAll(string(r), "-", "_") }
	resultLabel := func(r runner.Result) string {
		if l := tbl["result."+string(r)]; l != "" {
			return l
		}
		return string(r)
	}
	pv := pageView{Lang: string(lang), Dir: "rtl", CSPMeta: template.HTML(`<meta http-equiv="Content-Security-Policy" content="` + cspPolicy + `">`), CSS: template.CSS(reportCSS), Run: rec,
		Started: rec.StartedAt.UTC().Format("2006-01-02T15:04:05Z07:00"), Video: tr("no")}
	if lang == i18n.EN {
		pv.Dir = "ltr"
	}
	if rec.Privacy.Video {
		pv.Video = tr("yes")
	}
	showImages := rec.Privacy.Screenshots == "masked" || rec.Privacy.Screenshots == "explicit"
	showFailures := rec.Privacy.FailureScreenshots == "masked" || rec.Privacy.FailureScreenshots == "explicit"
	for _, t := range rec.Tests {
		tv := testView{T: t, ResultClass: resultClass(t.Result), ResultLabel: resultLabel(t.Result)}
		for _, c := range Categorize(t) {
			tv.Cats = append(tv.Cats, tr("cat."+string(c)))
		}
		for _, a := range t.Attempts {
			av := attemptView{A: a, ResultClass: resultClass(a.Result), ResultLabel: resultLabel(a.Result)}
			var tl *timelineView
			match := -1
			if a.Evidence != nil {
				browser := t.Device != nil && t.Device.Mode == "devtools"
				tl = timelineViewOf(tbl, lang, browser, a.Evidence)
				for i, s := range a.Steps {
					if s.ID == a.Evidence.StepID && s.Status == runner.StepFailed {
						match = i
					}
				}
			}
			for i, s := range a.Steps {
				l := tr("status." + s.Status)
				if l == "" {
					l = s.Status
				}
				sv := stepView{Step: s, StatusLabel: l, Measures: measureViews(tbl, s)}
				if i == match {
					sv.Timeline = tl
				}
				if shot, ok := FailureShot(t, s.ID); ok {
					sv.ShotNote, sv.ShotSrc = artifactImage(shot, showFailures, o, tr)
				}
				av.Steps = append(av.Steps, sv)
			}
			if tl != nil && match < 0 {
				av.After = tl
			}
			tv.Attempts = append(tv.Attempts, av)
		}
		for _, a := range t.Artifacts {
			note, src := artifactImage(a, showImages || (showFailures && a.Kind == "failure_screenshot"), o, tr)
			tv.Artifacts = append(tv.Artifacts, artifactView{A: a, Note: note, Src: src})
		}
		pv.Tests = append(pv.Tests, tv)
	}
	tpl, err := template.New("report").Funcs(template.FuncMap{"t": tr, "v": func(raw string) string { return Value(lang, raw) }}).Parse(htmlTemplateSrc)
	if err != nil {
		return nil, fmt.Errorf("report template: %w", err)
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, pv); err != nil {
		return nil, fmt.Errorf("render html report: %w", err)
	}
	return buf.Bytes(), nil
}

// artifactImage decides whether an artifact is embedded as a data URI; it returns the note to show otherwise.
func artifactImage(a runner.Artifact, show bool, o RenderOptions, tr func(string) string) (string, template.URL) {
	if a.Expired {
		return tr("note.expired"), ""
	}
	if !strings.HasPrefix(a.MimeType, "image/") {
		return "", ""
	}
	if !show {
		return tr("note.privacy"), ""
	}
	if o.LoadArtifact == nil {
		return tr("note.not_embedded"), ""
	}
	if a.MimeType != "image/png" || a.Size > maxInlineImage {
		return tr("note.invalid"), ""
	}
	b, err := o.LoadArtifact(a)
	if err != nil {
		return tr("note.unavailable"), ""
	}
	sum := sha256.Sum256(b)
	if len(b) > maxInlineImage || !bytes.HasPrefix(b, pngSignature) || fmt.Sprintf("%x", sum) != a.SHA256 {
		return tr("note.invalid"), ""
	}
	return "", template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(b))
}

// RunDirLoader returns a LoadArtifact that reads an artifact file confined to the run directory: no expired or
// path-less artifacts, no symlinks, regular files of at most maxInlineImage bytes.
func RunDirLoader(runDir string) func(runner.Artifact) ([]byte, error) {
	return func(a runner.Artifact) ([]byte, error) {
		if a.Path == "" || a.Expired {
			return nil, fmt.Errorf("artifact %s has no readable file", a.ArtifactID)
		}
		p, err := artifact.Confine(runDir, a.Path)
		if err != nil {
			return nil, err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() || st.Size() > maxInlineImage {
			return nil, fmt.Errorf("artifact %s is not a regular file within the size limit", a.ArtifactID)
		}
		return os.ReadFile(p)
	}
}
