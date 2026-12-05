// Package docs serves the embedded user docs and agent skills by topic name.
package docs

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Topic is one readable doc or skill.
type Topic struct {
	Name  string `json:"name"`  // file name without .md, e.g. "yaml-tests", "fahis-planner"
	Kind  string `json:"kind"`  // "doc" or "skill"
	Title string `json:"title"` // text of the first "# " line, without "# "
}

var nameRe = regexp.MustCompile(`^[a-z0-9-]+$`)

const (
	kindSkill = "skill"
	kindDoc   = "doc"
)

func normLang(lang string) string {
	if lang == "ar" {
		return "ar"
	}
	return "en"
}

func dirOf(kind, lang string) string {
	if kind == kindSkill {
		return "skills/" + lang
	}
	return "docs/" + lang
}

// names lists the topic names of one kind: every en file, plus any ar-only file.
func names(fsys fs.FS, kind, lang string) ([]string, error) {
	set := map[string]bool{}
	for _, l := range []string{"en", lang} {
		entries, err := fs.ReadDir(fsys, dirOf(kind, l))
		if err != nil {
			if l != "en" {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			n, ok := strings.CutSuffix(e.Name(), ".md")
			if !e.IsDir() && ok && nameRe.MatchString(n) {
				set[n] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

// read returns the file of one topic in lang, falling back to en.
func read(fsys fs.FS, kind, name, lang string) ([]byte, error) {
	b, err := fs.ReadFile(fsys, dirOf(kind, lang)+"/"+name+".md")
	if err != nil && lang != "en" {
		return fs.ReadFile(fsys, dirOf(kind, "en")+"/"+name+".md")
	}
	return b, err
}

// title returns the first "# " line outside leading YAML front matter, or "" when there is none.
func title(md []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(md))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	first, inFront := true, false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if first {
			first = false
			if strings.TrimSpace(line) == "---" {
				inFront = true
				continue
			}
		}
		if inFront {
			if strings.TrimSpace(line) == "---" {
				inFront = false
			}
			continue
		}
		if t, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

// List returns every topic for lang ("en" or "ar"; anything else means "en"), skills first, then docs, each
// group sorted by name. A topic missing in "ar" falls back to its "en" file.
func List(fsys fs.FS, lang string) ([]Topic, error) {
	lang = normLang(lang)
	var out []Topic
	for _, kind := range []string{kindSkill, kindDoc} {
		ns, err := names(fsys, kind, lang)
		if err != nil {
			return nil, err
		}
		for _, n := range ns {
			b, err := read(fsys, kind, n, lang)
			if err != nil {
				return nil, err
			}
			t := title(b)
			if t == "" {
				t = n
			}
			out = append(out, Topic{Name: n, Kind: kind, Title: t})
		}
	}
	return out, nil
}

// Get returns the markdown of one topic in lang (falling back to "en"). An unknown name is
// errcode.InvalidInput: "unknown docs topic %q; available: <comma-separated names>".
func Get(fsys fs.FS, name, lang string) (string, error) {
	lang = normLang(lang)
	if nameRe.MatchString(name) {
		for _, kind := range []string{kindSkill, kindDoc} {
			if b, err := read(fsys, kind, name, lang); err == nil {
				return string(b), nil
			}
		}
	}
	topics, _ := List(fsys, lang)
	avail := make([]string, 0, len(topics))
	for _, t := range topics {
		avail = append(avail, t.Name)
	}
	return "", errcode.New(errcode.InvalidInput, "unknown docs topic "+fmt.Sprintf("%q", name)+"; available: "+strings.Join(avail, ", "))
}

// Body returns markdown without a leading YAML front matter block (a first line `---` up to and including the
// next `---` line, plus the blank lines right after it). Text with no front matter is returned unchanged.
func Body(markdown string) string {
	lines := strings.SplitAfter(markdown, "\n")
	if strings.TrimRight(lines[0], "\r\n") != "---" {
		return markdown
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r\n") != "---" {
			continue
		}
		j := i + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) == "" && lines[j] != "" {
			j++
		}
		return strings.Join(lines[j:], "")
	}
	return markdown
}
