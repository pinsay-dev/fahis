package docs_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/pinsay-dev/fahis/internal/testspec"
)

// fencedBlock is one fenced code block of a markdown file.
type fencedBlock struct {
	info string // the whole info string after the backticks, e.g. "yaml fahis"
	body string
	line int // 1-based line of the opening fence
}

// fencedBlocks returns every fenced block of text whose info string equals info.
func fencedBlocks(text, info string) []fencedBlock {
	var out []fencedBlock
	var cur *fencedBlock
	var body []string
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case cur == nil && strings.HasPrefix(trimmed, "```"):
			got := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			if got == info {
				cur = &fencedBlock{info: got, line: i + 1}
				body = nil
			} else {
				cur = &fencedBlock{} // a block of another kind: skip to its closing fence
			}
		case cur != nil && trimmed == "```":
			if cur.info != "" {
				cur.body = strings.Join(body, "\n") + "\n"
				out = append(out, *cur)
			}
			cur = nil
		case cur != nil:
			body = append(body, line)
		}
	}
	return out
}

func docFiles(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..")
	var files []string
	for _, lang := range []string{"ar", "en"} {
		dir := filepath.Join(root, "docs", lang)
		for _, f := range listMarkdown(t, dir) {
			files = append(files, filepath.Join(dir, f))
		}
	}
	return files
}

// TestYAMLExamplesValidate writes every ```yaml fahis block to a temporary x.fahis.yaml and requires it to parse
// (the same strict parser as `fahis validate`). A test that says status: validated must also have no static
// findings; Parse already refuses it otherwise, and Validate is checked again here. A draft only has to parse.
func TestYAMLExamplesValidate(t *testing.T) {
	counts := map[string]int{}
	for _, path := range docFiles(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range fencedBlocks(string(data), "yaml fahis") {
			counts[path]++
			file := filepath.Join(t.TempDir(), "x.fahis.yaml")
			if err := os.WriteFile(file, []byte(b.body), 0o600); err != nil {
				t.Fatal(err)
			}
			test, err := testspec.ParseFile(file, "")
			if err != nil {
				t.Errorf("%s:%d: yaml fahis block does not parse: %v", path, b.line, err)
				continue
			}
			if test.Status == testspec.StatusValidated {
				for _, is := range test.Validate(true) {
					t.Errorf("%s:%d: validated example has a finding: %s", path, b.line, is)
				}
			}
		}
	}
	requireParity(t, counts, "yaml fahis")
}

// TestConfigExamplesValidate validates every ```json fahis-config block against schemas/config.v1.schema.json.
func TestConfigExamplesValidate(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "schemas", "config.v1.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	sdoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("config.json", sdoc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("config.json")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, path := range docFiles(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range fencedBlocks(string(data), "json fahis-config") {
			counts[path]++
			doc, err := jsonschema.UnmarshalJSON(strings.NewReader(b.body))
			if err != nil {
				t.Errorf("%s:%d: fahis-config block is not JSON: %v", path, b.line, err)
				continue
			}
			if err := schema.Validate(doc); err != nil {
				t.Errorf("%s:%d: fahis-config block violates config.v1.schema.json: %v", path, b.line, err)
			}
		}
	}
	requireParity(t, counts, "json fahis-config")
}

// requireParity requires at least one checked block overall, and the same number of blocks in docs/ar/X.md and
// docs/en/X.md, so the Arabic and English topics show the same examples.
func requireParity(t *testing.T, counts map[string]int, kind string) {
	t.Helper()
	total := 0
	for path, n := range counts {
		total += n
		other := strings.Replace(path, filepath.Join("docs", "ar"), filepath.Join("docs", "en"), 1)
		if other == path {
			other = strings.Replace(path, filepath.Join("docs", "en"), filepath.Join("docs", "ar"), 1)
		}
		if counts[other] != n {
			t.Errorf("%s has %d %q blocks but %s has %d", path, n, kind, other, counts[other])
		}
	}
	if total == 0 {
		t.Errorf("no %q block found in docs/ar or docs/en", kind)
	}
}

// exampleBlock returns the yaml fahis block that follows the marker line "<!-- fahis:example NAME -->" in text,
// or "" when the marker is missing or is not directly above such a block.
func exampleBlock(text, name string) string {
	marker := "<!-- fahis:example " + name + " -->\n"
	text = strings.ReplaceAll(text, "\r\n", "\n")
	i := strings.Index(text, marker)
	if i < 0 {
		return ""
	}
	rest := text[i+len(marker):]
	if !strings.HasPrefix(rest, "```yaml fahis\n") {
		return ""
	}
	rest = strings.TrimPrefix(rest, "```yaml fahis\n")
	end := strings.Index(rest, "\n```\n")
	if end < 0 {
		return ""
	}
	return rest[:end+1]
}

// TestMarkedExamplesMatchAndValidate requires the marked doc examples (the ones the e2e suite replays live) to be
// identical in docs/ar and docs/en, and to parse and validate.
func TestMarkedExamplesMatchAndValidate(t *testing.T) {
	for name, file := range map[string]string{"login": "yaml-tests.md", "tv": "android-tv.md"} {
		var blocks [2]string
		for i, lang := range []string{"en", "ar"} {
			data, err := os.ReadFile(filepath.Join("..", "..", "docs", lang, file))
			if err != nil {
				t.Fatal(err)
			}
			blocks[i] = exampleBlock(string(data), name)
			if blocks[i] == "" {
				t.Fatalf("docs/%s/%s: no marker <!-- fahis:example %s --> directly above a yaml fahis block", lang, file, name)
			}
		}
		if blocks[0] != blocks[1] {
			t.Errorf("example %q differs between docs/en/%s and docs/ar/%s", name, file, file)
		}
		path := filepath.Join(t.TempDir(), name+".fahis.yaml")
		if err := os.WriteFile(path, []byte(blocks[0]), 0o600); err != nil {
			t.Fatal(err)
		}
		test, err := testspec.ParseFile(path, "")
		if err != nil {
			t.Errorf("example %q does not parse: %v", name, err)
			continue
		}
		for _, is := range test.Validate(true) {
			t.Errorf("example %q has a finding: %s", name, is)
		}
	}
}
