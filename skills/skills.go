// Package skills hands out the guide every agent is given by the
// server: the designer's skill, whose core says how to work with an
// organisation and build what it needs, its parts, and the other hats'
// skills. The pages are those of this folder, carried in the program,
// so that an agent that reaches the server through its door reads the
// guide of the version it talks to, and the skills an agent reads from
// a checkout are the same text.
package skills

import (
	"embed"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

//go:embed fadodb-*/SKILL.md fadodb-design/parts/*.md fadodb-design/shapes/*.md
var pages embed.FS

// The core is the designer's skill; its parts and its shapes are named
// by their file, the other hats by their folder.
const (
	core   = "fadodb-design/SKILL.md"
	hats   = "fadodb-"
	parts  = "fadodb-design/parts/"
	shapes = "fadodb-design/shapes/"
)

// Part is one page of the guide, as an agent reads it.
type Part struct {
	// Name is how the guide names it: "core" for the core, "look" for a
	// part, "shapes/children" for a shape, "operate" for another hat.
	Name string
	// Text is the page in Markdown, without its front matter, its links
	// to other pages of the guide written guide:NAME and its links to
	// the rest of the repository written as addresses on GitHub.
	Text string
}

// Parts names every part of the guide but the core, in order: the
// parts of the method, the shapes, then the other hats.
func Parts() []string {
	var names []string
	for _, dir := range []string{parts, shapes} {
		entries, _ := pages.ReadDir(strings.TrimSuffix(dir, "/"))
		for _, e := range entries {
			names = append(names, nameOf(dir+e.Name()))
		}
	}
	entries, _ := pages.ReadDir(".")
	var others []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), hats) && e.Name()+"/SKILL.md" != core {
			others = append(others, strings.TrimPrefix(e.Name(), hats))
		}
	}
	sort.Strings(others)
	return append(names, others...)
}

// Guide answers a part of the guide by its name, the core for "" or
// "core". The
// links into the repository point at the version the program was built
// from, or at main for a build that is no release.
func Guide(name, version string) (Part, error) {
	file, ok := fileOf(name)
	if !ok {
		return Part{}, fmt.Errorf("the guide has no part %q: its parts are %s", name, strings.Join(Parts(), ", "))
	}
	text, err := pages.ReadFile(file)
	if err != nil {
		return Part{}, fmt.Errorf("the guide has no part %q: its parts are %s", name, strings.Join(Parts(), ", "))
	}
	if name = nameOf(file); name == "" {
		name = "core"
	}
	return Part{Name: name, Text: linked(file, body(string(text)), ref(version))}, nil
}

// fileOf is the file of a part's name.
func fileOf(name string) (string, bool) {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".md")
	switch {
	case name == "", name == "core":
		return core, true
	case strings.Contains(name, "..") || strings.HasPrefix(name, "/"):
		return "", false
	case strings.HasPrefix(name, "shapes/"):
		return shapes + strings.TrimPrefix(name, "shapes/") + ".md", true
	case !strings.Contains(name, "/"):
		if _, err := pages.Open(parts + name + ".md"); err == nil {
			return parts + name + ".md", true
		}
		if dir := hats + name; dir+"/SKILL.md" != core {
			return dir + "/SKILL.md", true
		}
	}
	return "", false
}

// nameOf is the name of a file of the guide, "" when it is none.
func nameOf(file string) string {
	switch {
	case file == core:
		return ""
	case strings.HasPrefix(file, parts):
		return strings.TrimSuffix(strings.TrimPrefix(file, parts), ".md")
	case strings.HasPrefix(file, shapes):
		return "shapes/" + strings.TrimSuffix(strings.TrimPrefix(file, shapes), ".md")
	case strings.HasPrefix(file, hats) && path.Base(file) == "SKILL.md":
		return strings.TrimPrefix(path.Dir(file), hats)
	}
	return ""
}

// body is a page without its front matter.
func body(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if _, after, found := strings.Cut(rest, "\n---\n"); found {
			return strings.TrimLeft(after, "\n")
		}
	}
	return text
}

// link is a link of Markdown to a place that is no address: a file
// relative to its page, with an anchor or none.
var link = regexp.MustCompile(`\]\(([^)#\s:]+)(#[^)\s]*)?\)`)

// linked writes the links of a page so that an agent with no checkout
// follows them: to a page of the guide as guide:NAME, to any other file
// of the repository as its address on GitHub at ref.
func linked(file, text, ref string) string {
	dir := path.Dir(file)
	return link.ReplaceAllStringFunc(text, func(m string) string {
		sub := link.FindStringSubmatch(m)
		target, anchor := path.Join(dir, sub[1]), sub[2]
		if _, err := pages.Open(target); err == nil {
			if target == core {
				return "](guide:core" + anchor + ")"
			}
			if name := nameOf(target); name != "" {
				return "](guide:" + name + anchor + ")"
			}
		}
		// The pages of this folder lie under skills/ in the repository.
		where := path.Join("skills", target)
		kind := "blob"
		if strings.HasSuffix(sub[1], "/") {
			kind = "tree"
		}
		return "](https://github.com/FadoDB/fadodb/" + kind + "/" + ref + "/" + where + anchor + ")"
	})
}

// release is a version a release is tagged with.
var release = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

// ref is the tag of a release's version, or main for any other build.
func ref(version string) string {
	if release.MatchString(version) {
		return "v" + strings.TrimPrefix(version, "v")
	}
	return "main"
}
