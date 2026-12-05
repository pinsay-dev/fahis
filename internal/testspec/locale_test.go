package testspec

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func localeYAML(platforms, locale string) []byte {
	var app strings.Builder
	for _, p := range strings.Split(platforms, ",") {
		id := "com.example.app"
		if strings.TrimSpace(p) == "web" {
			id = "https://example.com"
		}
		app.WriteString("  " + strings.TrimSpace(p) + ": " + id + "\n")
	}
	return []byte("schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [" + platforms + "]\napp:\n" + app.String() +
		"setup:\n  locale: " + locale + "\n" +
		"steps:\n  - id: a\n    assert:\n      predicate:\n        kind: exists\n        selector:\n          accessibilityId: x\n")
}

func TestSetupLocaleAcceptedOnAndroidAndIOS(t *testing.T) {
	for _, loc := range []string{"ar", "ar-SA"} {
		tt, err := Parse(localeYAML("android, ios", loc), "d")
		if err != nil {
			t.Fatalf("%s: %v", loc, err)
		}
		if tt.Setup.Locale != loc {
			t.Fatalf("Locale = %q, want %q", tt.Setup.Locale, loc)
		}
	}
}

func TestSetupLocaleRefusedElsewhere(t *testing.T) {
	for _, p := range []string{"android-tv", "tvos", "webos"} {
		_, err := Parse(localeYAML(p, "ar"), "d")
		if err == nil || !strings.Contains(err.Error(), "setup.locale is supported on android and ios, not "+p) {
			t.Fatalf("%s: err = %v", p, err)
		}
	}
}

func TestSchemaSetupLocalePattern(t *testing.T) {
	schema := compileSchema(t)
	for loc, ok := range map[string]bool{"ar": true, "ar-SA": true, "en": true, "a": false, "ar_SA": false, "ar SA": false} {
		js, _, err := yamlToJSON(localeYAML("android", `"`+loc+`"`), "d")
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
		if err != nil {
			t.Fatal(err)
		}
		if got := schema.Validate(v) == nil; got != ok {
			t.Fatalf("locale %q: schema accepts = %v, want %v", loc, got, ok)
		}
	}
}

func TestValidateSetupLocaleTag(t *testing.T) {
	for loc, ok := range map[string]bool{"ar": true, "ar-SA": true, "zh-Hant-TW": true, "a": false, "ar_SA": false, "ar SA": false} {
		tt := &Test{Platforms: []driver.Platform{driver.Android}, Setup: Setup{Locale: loc}}
		bad := false
		for _, is := range tt.Validate(true) {
			bad = bad || strings.Contains(is.Message, "is not a BCP-47 language tag")
		}
		if bad == ok {
			t.Errorf("locale %q: bcp47 issue = %v, want %v", loc, bad, !ok)
		}
	}
}
