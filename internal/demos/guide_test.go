package demos

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The guide (docs/guide.md) shows pictures that exist, uses all there are,
// links to headings it has, names every circuit, and its BASIC runs.
func TestGuide(t *testing.T) {
	b, err := os.ReadFile("../../docs/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	guide := string(b)
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:\]\(|src=")([^)"#:]+)(?:#[^)"]*)?[)"]`).FindAllStringSubmatch(guide, -1) {
		used[filepath.Base(m[1])] = true
		if _, err := os.Stat("../../docs/" + m[1]); err != nil {
			t.Errorf("no file %s", m[1])
		}
	}
	pics, _ := filepath.Glob("../../docs/guide/*")
	for _, p := range pics {
		if !used[filepath.Base(p)] {
			t.Errorf("%s isn't used", filepath.Base(p))
		}
	}
	heads := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^#+ (.+)$`).FindAllStringSubmatch(guide, -1) {
		s := regexp.MustCompile(`[^a-z0-9 -]`).ReplaceAllString(strings.ToLower(m[1]), "")
		heads[strings.ReplaceAll(s, " ", "-")] = true
	}
	for _, m := range regexp.MustCompile(`\]\(#([^)]+)\)`).FindAllStringSubmatch(guide, -1) {
		if !heads[m[1]] {
			t.Errorf("no heading #%s", m[1])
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
