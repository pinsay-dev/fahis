package docs

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func fixture() fstest.MapFS {
	return fstest.MapFS{
		"docs/en/yaml-tests.md":      {Data: []byte("# YAML tests\nbody")},
		"docs/en/mcp.md":             {Data: []byte("---\nname: x\n# not this\n---\n\n# MCP use\n")},
		"docs/ar/mcp.md":             {Data: []byte("# استخدام MCP\n")},
		"docs/en/notitle.md":         {Data: []byte("just text\n")},
		"skills/en/fahis-planner.md": {Data: []byte("# Planner\n")},
		"skills/ar/fahis-planner.md": {Data: []byte("# المخطط\n")},
		"skills/en/fahis-healer.md":  {Data: []byte("# Healer\n")},
		"docs/en/Bad_Name.md":        {Data: []byte("# ignored\n")},
	}
}

func TestListOrderAndKinds(t *testing.T) {
	got, err := List(fixture(), "en")
	if err != nil {
		t.Fatal(err)
	}
	want := []Topic{
		{"fahis-healer", "skill", "Healer"},
		{"fahis-planner", "skill", "Planner"},
		{"mcp", "doc", "MCP use"},
		{"notitle", "doc", "notitle"},
		{"yaml-tests", "doc", "YAML tests"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestArabicFallsBackToEnglish(t *testing.T) {
	got, err := List(fixture(), "ar")
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{}
	for _, tp := range got {
		titles[tp.Name] = tp.Title
	}
	if titles["mcp"] != "استخدام MCP" || titles["fahis-planner"] != "المخطط" || titles["yaml-tests"] != "YAML tests" || titles["fahis-healer"] != "Healer" {
		t.Fatalf("titles %v", titles)
	}
	text, err := Get(fixture(), "yaml-tests", "ar")
	if err != nil || !strings.HasPrefix(text, "# YAML tests") {
		t.Fatalf("fallback: %q %v", text, err)
	}
	if other, _ := List(fixture(), "fr"); !reflect.DeepEqual(other, mustList(t, "en")) {
		t.Fatal("unknown lang is not en")
	}
}

func mustList(t *testing.T, lang string) []Topic {
	t.Helper()
	l, err := List(fixture(), lang)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestGetUnknownAndMalformedRefused(t *testing.T) {
	for _, name := range []string{"nope", "", "../docs/en/mcp", "MCP", "mcp.md", "a/b", "Bad_Name"} {
		_, err := Get(fixture(), name, "en")
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.InvalidInput {
			t.Fatalf("%q: %v", name, err)
		}
		if !strings.Contains(e.Message, "unknown docs topic") || !strings.Contains(e.Message, "available: fahis-healer, fahis-planner, mcp, notitle, yaml-tests") {
			t.Fatalf("%q: message %q", name, e.Message)
		}
	}
}

func TestFrontMatterSkippedForTitle(t *testing.T) {
	if got := title([]byte("---\na: b\n# no\n---\n# Real\n")); got != "Real" {
		t.Fatalf("title %q", got)
	}
}

func TestBody(t *testing.T) {
	if got := Body("---\nname: x\n---\n\n\n# T\nbody\n"); got != "# T\nbody\n" {
		t.Fatalf("front matter: %q", got)
	}
	for _, in := range []string{"# T\nbody\n", "---\nname: x\n# T\n", "---", ""} {
		if got := Body(in); got != in {
			t.Fatalf("unchanged %q -> %q", in, got)
		}
	}
}
