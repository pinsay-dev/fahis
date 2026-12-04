package doctor

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	nsRepo = "http://schemas.android.com/sdk/android/repo/repository2/03"
	nsImg  = "http://schemas.android.com/sdk/android/repo/sys-img2/03"
)

func repoDoc(body string) string {
	return `<sdk:sdk-repository xmlns:sdk="` + nsRepo + `">` + body + `</sdk:sdk-repository>`
}

func pkgXML(path, major string) string {
	return `<remotePackage path="` + path + `"><revision><major>` + major + `</major></revision></remotePackage>`
}

func parseWant(t *testing.T, doc, ns string, code errcode.Code, msg string) {
	t.Helper()
	_, err := ParseRepository(strings.NewReader(doc), ns)
	if err == nil {
		t.Fatalf("parsed, want %s %q", code, msg)
	}
	e, ok := errcode.As(err)
	if !ok || e.Code != code || !strings.Contains(err.Error(), msg) {
		t.Fatalf("error = %v, want %s containing %q", err, code, msg)
	}
}

func TestRepositoryFixtureStillParses(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "doctor", "android-repo", "repository2-3.xml"))
	if err != nil {
		t.Fatal(err)
	}
	doc := regexp.MustCompile(`\{\{PT_SIZE\}\}|\{\{[A-Z_]*SIZE\}\}`).ReplaceAllString(string(b), "10")
	doc = strings.ReplaceAll(doc, "{{LICENSE_SDK}}", "sdk terms")
	doc = regexp.MustCompile(`\{\{[A-Z_0-9]*\}\}`).ReplaceAllString(doc, "abc")
	repo, err := ParseRepository(strings.NewReader(doc), nsRepo)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Licenses["android-sdk-license"] != "sdk terms" || repo.Licenses["android-sdk-preview-license"] != "Preview terms." {
		t.Errorf("licenses = %v", repo.Licenses)
	}
	got := repo.find("platform-tools")
	if len(got) != 2 || got[0].Revision != (Revision{37, 0, 3}) || got[0].Channel != "channel-0" ||
		got[0].License != "android-sdk-license" || len(got[0].Archives) != 1 || got[0].Archives[0].HostOS != "linux" ||
		got[0].Archives[0].URL != "platform-tools_r37.0.3-linux.zip" || got[0].Archives[0].Size != 10 {
		t.Errorf("platform-tools = %+v", got)
	}
}

func TestRepositoryDeepUnknownNestingIsBounded(t *testing.T) {
	n := 20000
	doc := repoDoc(strings.Repeat("<a>", n) + strings.Repeat("</a>", n))
	start := time.Now()
	parseWant(t, doc, nsRepo, errcode.ResourceLimit, "exceeds")
	if d := time.Since(start); d >= time.Second {
		t.Errorf("took %v, want under 1s", d)
	}
}

func TestRepositoryDepthLimitOnKnownLookingNesting(t *testing.T) {
	// the root is level 1, so 32 more levels is level 33
	doc := repoDoc(strings.Repeat("<remotePackage>", 32) + strings.Repeat("</remotePackage>", 32))
	parseWant(t, doc, nsRepo, errcode.ResourceLimit, "exceeds depth 32")
	ok := repoDoc(strings.Repeat("<a>", 30) + strings.Repeat("</a>", 30))
	if _, err := ParseRepository(strings.NewReader(ok), nsRepo); err != nil {
		t.Errorf("depth 31 refused: %v", err)
	}
}

func TestRepositoryTokenLimit(t *testing.T) {
	doc := repoDoc(strings.Repeat("<a/>", maxManifestTokens/2+1))
	parseWant(t, doc, nsRepo, errcode.ResourceLimit, "tokens")
}

func TestRepositoryContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	doc := repoDoc(strings.Repeat("<a/>", 5000))
	if _, err := ParseRepositoryContext(ctx, strings.NewReader(doc), nsRepo); err == nil {
		t.Error("cancelled context not noticed")
	}
}

func TestRepositoryRootRules(t *testing.T) {
	msg := "repository manifest must have one root element"
	wrong := `<sdk:other xmlns:sdk="` + nsRepo + `"></sdk:other>`
	parseWant(t, wrong, nsRepo, errcode.InvalidInput, msg)
	parseWant(t, repoDoc(""), nsImg, errcode.PrerequisiteMissing, "schema changed")
	img := `<x:sdk-repository xmlns:x="` + nsImg + `"></x:sdk-repository>`
	parseWant(t, img, nsImg, errcode.InvalidInput, msg)
	parseWant(t, repoDoc("")+repoDoc(""), nsRepo, errcode.InvalidInput, msg)
	parseWant(t, repoDoc("")+"trailing", nsRepo, errcode.InvalidInput, msg)
	parseWant(t, "junk"+repoDoc(""), nsRepo, errcode.InvalidInput, msg)
	if _, err := ParseRepository(strings.NewReader("\n"+repoDoc("")+"\n  \n"), nsRepo); err != nil {
		t.Errorf("whitespace around the root refused: %v", err)
	}
	ok := `<x:sdk-sys-img xmlns:x="` + nsImg + `"></x:sdk-sys-img>`
	if _, err := ParseRepository(strings.NewReader(ok), nsImg); err != nil {
		t.Errorf("sys-img root refused: %v", err)
	}
}

func TestRepositoryForeignNamespaceFieldsAreIgnored(t *testing.T) {
	doc := repoDoc(`<license xmlns="urn:unknown" id="evil">text</license>` +
		`<license id="good">ok</license>` +
		`<remotePackage path="p"><revision><major xmlns="urn:unknown">9</major><minor>2</minor></revision></remotePackage>` +
		`<remotePackage u:path="q" xmlns:u="urn:unknown"/>`)
	repo, err := ParseRepository(strings.NewReader(doc), nsRepo)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := repo.Licenses["evil"]; ok || repo.Licenses["good"] != "ok" || len(repo.Licenses) != 1 {
		t.Errorf("licenses = %v", repo.Licenses)
	}
	if len(repo.Packages) != 2 || repo.Packages[0].Revision != (Revision{0, 2, 0}) || repo.Packages[1].Path != "" {
		t.Errorf("packages = %+v", repo.Packages)
	}
}

func TestRepositoryDuplicateRecords(t *testing.T) {
	parseWant(t, repoDoc(`<license id="a">1</license><license id="a">2</license>`), nsRepo, errcode.InvalidInput, "duplicate license a")
	parseWant(t, repoDoc(pkgXML("p", "1")+pkgXML("p", "1")), nsRepo, errcode.InvalidInput, "duplicate package p 1.0.0")
	repo, err := ParseRepository(strings.NewReader(repoDoc(pkgXML("p", "1")+pkgXML("p", "2")+pkgXML("q", "1"))), nsRepo)
	if err != nil || len(repo.Packages) != 3 {
		t.Errorf("distinct records refused: %v", err)
	}
}

func TestRepositoryDTDInsideUnknownSubtreeIsRefused(t *testing.T) {
	doc := repoDoc(`<unknown><deeper><!DOCTYPE x [<!ENTITY e "v">]></deeper></unknown>`)
	parseWant(t, doc, nsRepo, errcode.PrerequisiteMissing, "DTD")
}
