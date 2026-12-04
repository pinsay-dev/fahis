package docs_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var mdLinkRe = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)

// requiredTopics is the SPEC §21.1 topic list. Each stem must exist in both docs/en and docs/ar.
var requiredTopics = []string{
	"installation", "quick-start", "android-setup", "android-tv", "apple-setup", "tv-setup", "signing",
	"tv-compatibility", "doctor", "doctor-licenses", "cli", "mcp", "yaml-tests", "typescript", "unicode-input",
	"arabic-profiles", "rtl-geometry", "baselines", "accessibility-limits", "repair", "ci", "workers", "privacy",
	"benchmarks", "troubleshooting", "architecture", "contributing", "release-policy", "schema-policy",
	"support-matrix", "distribution-matrix",
}

func TestRequiredTopics(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, lang := range []string{"en", "ar"} {
		dir := filepath.Join(root, "docs", lang)
		for _, stem := range requiredTopics {
			path := filepath.Join(dir, stem+".md")
			if _, err := os.Stat(path); err != nil {
				t.Errorf("required topic %q missing from docs/%s: %v", stem, lang, err)
			}
		}
	}
}

type frontMatter struct {
	topic string
	title string
}

func parseFrontMatter(t *testing.T, path string, data []byte) frontMatter {
	t.Helper()
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		t.Fatalf("%s: missing YAML front matter", path)
	}
	rest := text[len("---\n"):]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		t.Fatalf("%s: unterminated YAML front matter", path)
	}
	var fm frontMatter
	for _, line := range strings.Split(rest[:idx], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("%s: malformed front matter line %q", path, line)
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "topic":
			fm.topic = v
		case "title":
			fm.title = v
		}
	}
	if fm.topic == "" {
		t.Fatalf("%s: missing topic in front matter", path)
	}
	if fm.title == "" {
		t.Fatalf("%s: missing title in front matter", path)
	}
	return fm
}

func listMarkdown(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

func extractRelativeLinks(content string) []string {
	var links []string
	for _, m := range mdLinkRe.FindAllStringSubmatch(content, -1) {
		target := strings.TrimSpace(m[1])
		if target == "" ||
			strings.HasPrefix(target, "http://") ||
			strings.HasPrefix(target, "https://") ||
			strings.HasPrefix(target, "mailto:") ||
			strings.HasPrefix(target, "#") {
			continue
		}
		if hash := strings.IndexByte(target, '#'); hash >= 0 {
			target = target[:hash]
		}
		if target != "" {
			links = append(links, target)
		}
	}
	return links
}

func TestDocsTopicsParityAndLinks(t *testing.T) {
	root := filepath.Join("..", "..")
	arDir := filepath.Join(root, "docs", "ar")
	enDir := filepath.Join(root, "docs", "en")

	arFiles := listMarkdown(t, arDir)
	enFiles := listMarkdown(t, enDir)

	if len(arFiles) == 0 {
		t.Fatal("docs/ar has no markdown files")
	}
	if len(arFiles) != len(enFiles) {
		t.Fatalf("file count mismatch: docs/ar=%d docs/en=%d", len(arFiles), len(enFiles))
	}

	arSet := make(map[string]bool, len(arFiles))
	for _, f := range arFiles {
		arSet[f] = true
	}
	for _, f := range enFiles {
		if !arSet[f] {
			t.Errorf("docs/en/%s has no matching docs/ar/%s", f, f)
		}
	}

	enSet := make(map[string]bool, len(enFiles))
	for _, f := range enFiles {
		enSet[f] = true
	}
	for _, f := range arFiles {
		if !enSet[f] {
			t.Errorf("docs/ar/%s has no matching docs/en/%s", f, f)
		}
	}

	seenAr := make(map[string]string, len(arFiles))
	seenEn := make(map[string]string, len(enFiles))
	var topics []string

	for _, f := range arFiles {
		stem := strings.TrimSuffix(f, ".md")
		arPath := filepath.Join(arDir, f)
		enPath := filepath.Join(enDir, f)

		arBytes, err := os.ReadFile(arPath)
		if err != nil {
			t.Fatalf("read %s: %v", arPath, err)
		}
		enBytes, err := os.ReadFile(enPath)
		if err != nil {
			t.Fatalf("read %s: %v", enPath, err)
		}

		arFM := parseFrontMatter(t, arPath, arBytes)
		enFM := parseFrontMatter(t, enPath, enBytes)

		if arFM.topic != stem {
			t.Errorf("%s: topic %q != filename stem %q", arPath, arFM.topic, stem)
		}
		if enFM.topic != stem {
			t.Errorf("%s: topic %q != filename stem %q", enPath, enFM.topic, stem)
		}
		if arFM.topic != enFM.topic {
			t.Errorf("%s: ar topic %q != en topic %q", f, arFM.topic, enFM.topic)
		}

		if prev, dup := seenAr[arFM.topic]; dup {
			t.Errorf("duplicate ar topic %q in %s and %s", arFM.topic, prev, arPath)
		}
		seenAr[arFM.topic] = arPath

		if prev, dup := seenEn[enFM.topic]; dup {
			t.Errorf("duplicate en topic %q in %s and %s", enFM.topic, prev, enPath)
		}
		seenEn[enFM.topic] = enPath

		if stem != "index" {
			topics = append(topics, stem)
		}
	}

	// Verify every topic is linked from both index.md files.
	for _, langDir := range []string{arDir, enDir} {
		idxPath := filepath.Join(langDir, "index.md")
		data, err := os.ReadFile(idxPath)
		if err != nil {
			t.Fatalf("read %s: %v", idxPath, err)
		}
		linked := make(map[string]bool)
		for _, target := range extractRelativeLinks(string(data)) {
			linked[target] = true
		}
		for _, topic := range topics {
			want := topic + ".md"
			if !linked[want] {
				t.Errorf("%s: missing link to %s", idxPath, want)
			}
		}
	}

	// Verify every relative link in all docs and root READMEs resolves to an existing file.
	var allDocs []string
	allDocs = append(allDocs, filepath.Join(root, "README.md"), filepath.Join(root, "README.en.md"))
	for _, f := range arFiles {
		allDocs = append(allDocs, filepath.Join(arDir, f))
	}
	for _, f := range enFiles {
		allDocs = append(allDocs, filepath.Join(enDir, f))
	}

	for _, docPath := range allDocs {
		data, err := os.ReadFile(docPath)
		if err != nil {
			t.Fatalf("read %s: %v", docPath, err)
		}
		dir := filepath.Dir(docPath)
		for _, target := range extractRelativeLinks(string(data)) {
			resolved := filepath.Join(dir, filepath.FromSlash(target))
			if _, err := os.Stat(resolved); err != nil {
				t.Errorf("%s: broken relative link %q (resolved %s): %v", docPath, target, resolved, err)
			}
		}
	}
}
