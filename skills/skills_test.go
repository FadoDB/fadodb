package skills

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestGuide reads every part of the guide, and follows every link of
// it: one to a part names a part the guide has, and one into the
// repository names a file there.
func TestGuide(t *testing.T) {
	names := append([]string{"core"}, Parts()...)
	for _, want := range []string{"organisation", "look", "ask", "shapes", "plan", "class", "works-today", "automation", "status", "screens", "prove", "hand-over", "watch", "shapes/children", "shapes/lines", "shapes/a-decision", "operate", "mine", "simulate", "own-work"} {
		if !contains(names, want) {
			t.Errorf("the guide has no part %s: %v", want, names)
		}
	}
	guided := regexp.MustCompile(`\]\(guide:([^)#\s]*)`)
	github := regexp.MustCompile(`\]\(https://github\.com/FadoDB/fadodb/(?:blob|tree)/main/([^)#\s]+)`)
	for _, name := range names {
		part, err := Guide(name, "dev")
		if err != nil {
			t.Fatal(err)
		}
		if part.Name != name {
			t.Errorf("the part %s answers as %s", name, part.Name)
		}
		if strings.HasPrefix(part.Text, "---") {
			t.Errorf("the part %s keeps its front matter", name)
		}
		for _, m := range guided.FindAllStringSubmatch(part.Text, -1) {
			if _, err := Guide(m[1], "dev"); err != nil {
				t.Errorf("the part %s links to guide:%s: %v", name, m[1], err)
			}
		}
		for _, m := range github.FindAllStringSubmatch(part.Text, -1) {
			if _, err := os.Stat(filepath.Join("..", filepath.FromSlash(m[1]))); err != nil {
				t.Errorf("the part %s links to %s, which is not in the repository", name, m[1])
			}
		}
		if regexp.MustCompile(`\]\(\.\.?/`).MatchString(part.Text) {
			t.Errorf("the part %s keeps a relative link", name)
		}
	}
	if part, _ := Guide("", "0.10.0"); !strings.Contains(part.Text, "/blob/v0.10.0/docs/manual/class.md") || part.Name != "core" {
		t.Errorf("a release's guide links to its own version: %.300s", part.Text)
	}
	for _, name := range []string{"nothing", "../SKILL", "/etc/passwd", "shapes/../../x", "design"} {
		if _, err := Guide(name, "dev"); err == nil || !strings.Contains(err.Error(), "its parts are") {
			t.Errorf("the guide answers a part %q: %v", name, err)
		}
	}
}

// TestCoreIsShort keeps the core a page an agent reads at once.
func TestCoreIsShort(t *testing.T) {
	part, _ := Guide("", "dev")
	if len(part.Text) > 14_000 {
		t.Errorf("the core is %d bytes; it should stay under 14,000, and the rest go into parts", len(part.Text))
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
