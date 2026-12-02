package store

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// otherForm writes a definition in another form of the same meaning: its
// members in the reverse order of their names, on lines of their own, and
// its texts escaped as a web page's encoder escapes them, & as \u0026.
func otherForm(t *testing.T, def string) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(def), &m); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	var b strings.Builder
	b.WriteString("{\n")
	for i, n := range names {
		var v any
		if err := json.Unmarshal(m[n], &v); err != nil {
			t.Fatal(err)
		}
		text, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString("    " + `"` + n + `" :  ` + string(text))
		if i < len(names)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("}")
	return []byte(b.String())
}

// ampEscaped and gtEscaped are & and > as an encoder for web pages
// escapes them in a JSON text, a backslash, u and four hex digits.
var (
	ampEscaped = string([]byte{'\\', 'u', '0', '0', '2', '6'})
	gtEscaped  = string([]byte{'\\', 'u', '0', '0', '3', 'e'})
)

// describedIn reads the package.json of a package.
func describedIn(t *testing.T, raw []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := z.Open(PackageEntry)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	text, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// A definition that says what the database's says is unchanged, whatever
// its form, and an import gives it no new version (ADR-0108, item 12): a
// database's own package imported back into it, as an engine of
// 2026-12-02 wrote it, with & as &; and a sandbox's, whose
// definitions say the same with their members in another order, other
// spaces and other escapes. A real change is still a new version.
func TestADefinitionInAnotherFormIsUnchanged(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	sandbox, acme := openForAnImport(t, filepath.Join(dir, "acme-sandbox.fado"), false), openForAnImport(t, filepath.Join(dir, "acme.fado"), false)
	defs := []struct {
		def    string
		define func(*Store, []byte) error
	}{
		{travelApp, func(s *Store, d []byte) error { _, err := s.DefineApp(ctx, d, olgaDesigns); return err }},
		{destination, func(s *Store, d []byte) error { _, err := s.DefineTable(ctx, d, olgaDesigns); return err }},
		{`{"name": "agency.book", "description": "Books a trip > 0 days & more.", "params": {"trip": "text"}}`, func(s *Store, d []byte) error {
			_, err := s.DefineAction(ctx, d, olgaDesigns)
			return err
		}},
		{bookedTravel, func(s *Store, d []byte) error { _, err := s.DefineClass(ctx, d, olgaDesigns); return err }},
	}
	for _, d := range defs {
		if err := d.define(acme, []byte(d.def)); err != nil {
			t.Fatal(err)
		}
		if err := d.define(sandbox, otherForm(t, d.def)); err != nil {
			t.Fatal(err)
		}
	}
	logged := func() string {
		t.Helper()
		return answered(t, acme.db, "SELECT what, name, version FROM definitions")
	}
	unchanged := func(how string, pkg []byte) {
		t.Helper()
		plan, err := acme.PreviewImport(ctx, pkg, olgaDesigns)
		if err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		for _, th := range plan.Things {
			if th.Kind != thingClass || th.Name == "TravelRequest" {
				if th.Status != ImportUnchanged && th.Status != ImportThere {
					t.Errorf("%s: the %s %s is %s", how, th.Kind, th.Name, th.Status)
				}
			}
		}
		before := logged()
		if _, err := acme.ImportApp(ctx, pkg, olgaDesigns); err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		if after := logged(); after != before {
			t.Errorf("%s: the import defined a new version:\n%s\nbefore\n%s", how, after, before)
		}
	}
	own := exported(t, acme, "Travel_requests")
	if text := describedIn(t, own); strings.Contains(text, ampEscaped) || !strings.Contains(text, `\"Trip to \" & destination`) {
		t.Errorf("the package escapes what a definition holds:\n%s", text)
	}
	unchanged("acme's own package back into acme", own)
	// As the engine of 2026-12-02 wrote a package: & as &, > as >.
	pkg, err := ReadPackage(own)
	if err != nil {
		t.Fatal(err)
	}
	escape := func(raw json.RawMessage) json.RawMessage {
		return json.RawMessage(strings.NewReplacer("&", ampEscaped, ">", gtEscaped).Replace(string(raw)))
	}
	pkg.Definitions.App = escape(pkg.Definitions.App)
	for _, list := range [][]json.RawMessage{pkg.Definitions.Tables, pkg.Definitions.Actions, pkg.Definitions.Classes} {
		for i := range list {
			list[i] = escape(list[i])
		}
	}
	var old bytes.Buffer
	if err := writePackage(&old, pkg, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(describedIn(t, old.Bytes()), ampEscaped) {
		t.Fatal("the package of 2026-12-02 is not escaped as it was")
	}
	unchanged("a package as the engine of 2026-12-02 wrote it", old.Bytes())
	unchanged("the sandbox's package, in another form", exported(t, sandbox, "Travel_requests"))
	for _, name := range []string{"Travel_requests"} {
		if a, _ := acme.App(name); a.Version != 1 {
			t.Errorf("the app has version %d", a.Version)
		}
	}
	if c, _ := acme.Class("TravelRequest"); c.Version != 1 {
		t.Errorf("the class has version %d", c.Version)
	}
	if tb, _ := acme.Table("Destination"); tb.Version != 1 {
		t.Errorf("the table has version %d", tb.Version)
	}

	// A real change is a new version.
	if _, err := sandbox.DefineClass(ctx, []byte(strings.Replace(bookedTravel, "A trip to a Destination", "A trip to one Destination", 1)), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	plan, err := acme.PreviewImport(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns)
	if err != nil || !strings.Contains(says(plan), "class TravelRequest version") || !strings.Contains(says(plan), "table Destination unchanged") {
		t.Errorf("a real change: %v %s", err, says(plan))
	}
}
