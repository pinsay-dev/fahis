package reporter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func cloudRecord(url string) *Record {
	tr := passedT()
	tr.Device = &runner.Device{Serial: "s1", OS: "Android 14", Model: "SM-S911B", Name: "Galaxy S23", Provider: "testingbot", SessionID: "sid1", DashboardURL: url}
	return BuildRecord(run(tr, failedT()))
}

func TestCloudLineHTMLAndMarkdown(t *testing.T) {
	const url = "https://testingbot.com/members/tests/sid1"
	rec := cloudRecord(url)
	for lang, want := range map[i18n.Lang][]string{
		i18n.EN: {"Cloud device", "TestingBot: <bdi>Galaxy S23</bdi> (<bdi>Android 14</bdi>) · <bdi>sid1</bdi> · <a href=\"" + url + "\" rel=\"noreferrer\">TestingBot dashboard</a>"},
		i18n.AR: {"جهاز سحابي", "لوحة TestingBot"},
	} {
		h, err := Render(rec, "html", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(h), w) {
				t.Errorf("%s html lacks %q", lang, w)
			}
		}
	}
	en, _ := Render(rec, "md", RenderOptions{Lang: i18n.EN})
	ar, _ := Render(rec, "md", RenderOptions{Lang: i18n.AR})
	if !strings.Contains(string(en), "- Cloud: TestingBot — Galaxy S23 (Android 14) · session sid1 · "+url+"\n") {
		t.Errorf("en md:\n%s", en)
	}
	if !strings.Contains(string(ar), "- السحابة: TestingBot — Galaxy S23 (Android 14) · الجلسة sid1 · "+url+"\n") {
		t.Errorf("ar md:\n%s", ar)
	}
	noURL, _ := Render(cloudRecord(""), "html", RenderOptions{Lang: i18n.EN})
	if strings.Contains(string(noURL), "TestingBot dashboard") {
		t.Error("dashboard link without a URL")
	}
}

func TestLocalDevicePrintsNoCloudLine(t *testing.T) {
	tr := passedT()
	tr.Device = &runner.Device{Serial: "emulator-5580", OS: "14", Model: "Pixel"}
	rec := BuildRecord(run(tr))
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		h, _ := Render(rec, "html", RenderOptions{Lang: lang})
		m, _ := Render(rec, "md", RenderOptions{Lang: lang})
		if strings.Contains(string(h), "TestingBot") || strings.Contains(string(m), "TestingBot") {
			t.Errorf("%s: cloud line for a local device", lang)
		}
	}
}

func TestRunJSONCarriesCloudDevice(t *testing.T) {
	b, err := json.Marshal(cloudRecord("https://x/y").Tests[0].Device)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"name":"Galaxy S23"`, `"provider":"testingbot"`, `"sessionId":"sid1"`, `"dashboardUrl":"https://x/y"`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("device json lacks %s: %s", k, b)
		}
	}
}
