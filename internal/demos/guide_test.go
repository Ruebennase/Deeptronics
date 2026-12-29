package demos

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The guide (docs/guide.md) shows pictures that exist, uses all there are,
// names every circuit, and its BASIC runs. Its links, and those of
// docs/simulation.md, lead somewhere.
func TestGuide(t *testing.T) {
	guide, used := links(t, "guide.md")
	links(t, "simulation.md")
	pics, _ := filepath.Glob("../../docs/guide/*")
	for _, p := range pics {
		if !used[filepath.Base(p)] {
			t.Errorf("%s isn't used", filepath.Base(p))
		}
	}
	files, _ := filepath.Glob("../../circuits/[a-g][0-9]_*.json")
	for _, f := range files {
		if n := strings.TrimSuffix(filepath.Base(f), ".json"); !strings.Contains(guide, "`"+n+"`") {
			t.Errorf("%s isn't in the guide", n)
		}
	}
	programs := regexp.MustCompile("(?s)```basic\n(.+?)```").FindAllStringSubmatch(guide, -1)
	if len(programs) < 3 {
		t.Fatalf("%d BASIC programs", len(programs))
	}
	for _, p := range programs {
		t.Run("BASIC", func(t *testing.T) {
			t.Parallel()
			l := load(t, "e6_home_computer_1977")
			l.run(0.7)
			l.typed("HOME\n" + p[1])
			l.run(3)
			if s := l.screen(); strings.Contains(s, "ERROR") {
				t.Errorf("%s\n%s", p[1], s)
			} else {
				t.Logf("%s", s)
			}
		})
	}
}

// links reads a document in docs/ and checks its links to files and to its
// own headings; used holds the names of the files.
func links(t *testing.T, name string) (text string, used map[string]bool) {
	t.Helper()
	b, err := os.ReadFile("../../docs/" + name)
	if err != nil {
		t.Fatal(err)
	}
	text, used = string(b), map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:\]\(|src=")([^)"#:]+)(?:#[^)"]*)?[)"]`).FindAllStringSubmatch(text, -1) {
		used[filepath.Base(m[1])] = true
		if _, err := os.Stat("../../docs/" + m[1]); err != nil {
			t.Errorf("%s: no file %s", name, m[1])
		}
	}
	heads := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^#+ (.+)$`).FindAllStringSubmatch(text, -1) {
		s := regexp.MustCompile(`[^a-z0-9 -]`).ReplaceAllString(strings.ToLower(m[1]), "")
		heads[strings.ReplaceAll(s, " ", "-")] = true
	}
	for _, m := range regexp.MustCompile(`\]\(#([^)]+)\)`).FindAllStringSubmatch(text, -1) {
		if !heads[m[1]] {
			t.Errorf("%s: no heading #%s", name, m[1])
		}
	}
	return text, used
}

// The disclaimer says the same in the program as in DISCLAIMER.md.
func TestDisclaimer(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	page := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(read("web/index.html"), "")
	for _, p := range strings.Split(strings.ReplaceAll(read("DISCLAIMER.md"), "**", ""), "\n\n") {
		if p = strings.TrimSpace(p); !strings.HasPrefix(p, "#") && !strings.Contains(page, p) {
			t.Errorf("web/index.html lacks: %s", p)
		}
	}
	for _, name := range []string{"README.md", "docs/guide.md"} {
		if !strings.Contains(read(name), "DISCLAIMER.md") {
			t.Errorf("%s doesn't point to the disclaimer", name)
		}
	}
}
