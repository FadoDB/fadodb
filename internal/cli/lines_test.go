package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The commands of the program, as the list of what 1.0 promises reads
// them (ADR-0150, item 9): each the help names, with the flags it
// declares, and a command that the help leaves to a command of its own.
// Asking every command for its help makes nothing.
func TestTheLinesOfTheProgram(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	lines := Lines([]string{userUsage, "as fadodb user invite olga --db books.fado does, and fadodb serve listens"})
	flags := map[string][]string{}
	for _, line := range lines {
		var names []string
		for _, f := range line.Flags {
			names = append(names, f.Name+": "+f.Kind)
		}
		flags[line.Words] = names
	}
	for words, want := range map[string][]string{
		"serve":       {"listen: text", "plain-http: true or false", "settings: text"},
		"user add":    {"db: text", "group: text, once or more", "kind: text"},
		"user invite": {"db: text", "url: text"},
		"file put":    {"class: text", "version: whole number"},
		"file get":    {"hash: text", "out: text"},
		"exec":        {"key-file: text", "url: text"},
		"init":        {"max-blob: whole number"},
		"check":       nil,
		"version":     nil,
		"help":        nil,
	} {
		got, is := flags[words]
		if !is {
			t.Errorf("fadodb %s is no command of the list: %v", words, flags)
			continue
		}
		for _, flag := range want {
			if !slices.Contains(got, flag) {
				t.Errorf("fadodb %s has no flag %s: %v", words, flag, got)
			}
		}
		if want == nil && len(got) != 0 {
			t.Errorf("fadodb %s has the flags %v", words, got)
		}
	}
	// A sentence is no command, nor the first words of one.
	for _, none := range []string{"user", "user invite olga", "serve listens", "file"} {
		if _, is := flags[none]; is {
			t.Errorf("fadodb %s is a command of the list", none)
		}
	}
	if !slices.IsSortedFunc(lines, func(a, b Line) int { return strings.Compare(a.Words, b.Words) }) {
		t.Error("the commands are not in the order of their words")
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 0 {
		t.Errorf("asking the commands for their help left %d files behind: %v", len(left), err)
	}
	if made != nil {
		t.Error("the flags of a command are still collected after Lines")
	}
}

// Every list of names a settings file may hold is in SettingsMembers,
// so that a place the file gains is a place the list of what 1.0
// promises has.
func TestEveryPlaceOfTheSettingsIsNamed(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "settings.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	named := SettingsMembers()
	found := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if len(vs.Names) != 1 || len(vs.Values) != 1 || !strings.HasSuffix(vs.Names[0].Name, "Members") {
				continue
			}
			lit, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				continue
			}
			var names []string
			for _, e := range lit.Elts {
				name, err := strconv.Unquote(e.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				names = append(names, name)
			}
			found++
			is := false
			for _, at := range named {
				is = is || slices.Equal(at, names)
			}
			if !is {
				t.Errorf("%s is a list of names the settings may hold, and SettingsMembers does not have it", vs.Names[0].Name)
			}
		}
	}
	if found != len(named) || found < 10 {
		t.Errorf("settings.go has %d lists of names, and SettingsMembers %d places", found, len(named))
	}
}
