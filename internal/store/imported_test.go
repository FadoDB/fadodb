package store

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// acmeAt opens the database of openAcme at a path the test keeps, so that
// it can close it and open it again.
func acmeAt(t *testing.T, path string, fresh bool) *Store {
	t.Helper()
	s := openUsers(t, path, &still{now: time.Date(2026, 12, 5, 14, 2, 0, 0, time.UTC)})
	if !fresh {
		return s
	}
	ctx := context.Background()
	if _, err := s.CreateUser(ctx, User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}}, machine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineApp(ctx, []byte(expensesApp), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(expenseV1), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	return s
}

// cameIn says, for each version of a thing, the package an import brought
// it in, by the first eight letters of its hash, or "-" for a version
// somebody defined: "1:9f2c41aa 2:-".
func cameIn(t *testing.T, s *Store, what, name string, as Option) string {
	t.Helper()
	versions, err := s.Definitions(context.Background(), what, name, as)
	if err != nil {
		t.Fatalf("the versions of the %s %s: %v", what, name, err)
	}
	var parts []string
	for _, v := range versions {
		in := "-"
		if v.Imported != nil {
			in = v.Imported.Package[:8]
		}
		if v.By != "olga" {
			t.Errorf("version %d of the %s %s was defined by %q", v.Version, what, name, v.By)
		}
		parts = append(parts, strconv.Itoa(v.Version)+":"+in)
	}
	return strings.Join(parts, " ")
}

// Olga imports Travel requests into acme (ADR-0120): every version the
// import made says the package it came in and what the package says of
// where it was made; a version somebody defined, and a thing the import
// only found there or left unchanged, says nothing. The database closed
// and opened again says the same, to every caller.
func TestAVersionSaysTheImportThatMadeIt(t *testing.T) {
	ctx := context.Background()
	sandbox := openAcme(t, "acme-sandbox")
	path := filepath.Join(t.TempDir(), "acme.fado")
	acme := acmeAt(t, path, true)
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); return err },
		// On acme the logistics team keeps a table Destination of its own.
		func() error { _, err := acme.DefineApp(ctx, []byte(`{"name": "Logistics"}`), olgaDesigns); return err },
		func() error {
			_, err := acme.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Logistics", "columns": {"depot": "text"}, "key": ["depot"]}`), olgaDesigns)
			return err
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	first := exported(t, sandbox, "Travel_requests")
	read, err := ReadPackage(first)
	if err != nil || read.Made.By != "olga" || read.Made.At == "" {
		t.Fatalf("the package says where it was made: %+v %v", read, err)
	}
	if _, err := acme.ImportApp(ctx, first, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	one := packageHash(first)[:8]

	// Olga changes the class on acme herself, and then brings a changed
	// one from the sandbox: versions 2 and 3.
	own := strings.Replace(string(acme.classes["TRAVELREQUEST"].json), `"days":{"type":"int","required":true}`, `"days":{"type":"int","required":true},"note":{"type":"text"}`, 1)
	if _, err := acme.DefineClass(ctx, []byte(own), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(travelRequest, `"days": {"type": "int", "required": true},`, `"days": {"type": "int", "required": true}, "purpose": {"type": "text"},`, 1)
	if _, err := sandbox.DefineClass(ctx, []byte(changed), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	second := exported(t, sandbox, "Travel_requests")
	done, err := acme.ImportApp(ctx, second, olgaDesigns)
	if err != nil || !strings.Contains(says(done), "class TravelRequest version") || !strings.Contains(says(done), "table Destination unchanged as Destination_2") {
		t.Fatalf("the second import: %v %s", err, says(done))
	}
	two := packageHash(second)[:8]
	if one == two {
		t.Fatal("the two packages have one hash")
	}

	said := func(s *Store, as Option) {
		t.Helper()
		for _, c := range []struct{ what, name, want string }{
			{DefinitionApp, "Travel_requests", "1:" + one},
			{DefinitionTable, "Destination_2", "1:" + one},
			{DefinitionClass, "TravelRequest", "1:" + one + " 2:- 3:" + two},
			// What the import found there, and what another app holds.
			{DefinitionClass, "Expense", "1:-"},
			{DefinitionApp, "Expenses", "1:-"},
			{DefinitionTable, "Destination", "1:-"},
		} {
			if got := cameIn(t, s, c.what, c.name, as); got != c.want {
				t.Errorf("the %s %s came in %q, wanted %q", c.what, c.name, got, c.want)
			}
		}
		// A definition read back says it for the version it reads.
		for _, c := range []struct {
			what, name string
			version    int
			want       string
		}{
			{DefinitionClass, "TravelRequest", 0, two}, {DefinitionClass, "TravelRequest", 2, ""}, {DefinitionClass, "TravelRequest", 1, one},
			{DefinitionApp, "Travel_requests", 0, one}, {DefinitionTable, "Destination_2", 0, one},
			{DefinitionClass, "Expense", 0, ""}, {DefinitionTable, "Destination", 0, ""},
		} {
			def, err := s.Definition(ctx, c.what, c.name, c.version)
			if err != nil || def.Defined == nil || def.Defined.By != "olga" {
				t.Errorf("the %s %s, version %d, read back: %+v %v", c.what, c.name, c.version, def, err)
				continue
			}
			got := ""
			if def.Imported != nil {
				got = def.Imported.Package[:8]
				if def.Imported.Made.By != "olga" || def.Imported.Made.At == "" {
					t.Errorf("the %s %s says of its package: %+v", c.what, c.name, def.Imported.Made)
				}
			}
			if got != c.want {
				t.Errorf("the %s %s, version %d, read back, came in %q, wanted %q", c.what, c.name, c.version, got, c.want)
			}
		}
	}
	said(acme, olgaDesigns)
	// Every caller who reads who defined a version reads it (item 3).
	said(acme, annTravels)
	if versions, _ := acme.Definitions(ctx, DefinitionClass, "TravelRequest", annTravels); len(versions) != 3 || versions[0].Imported == nil ||
		versions[0].Imported.Package != packageHash(first) || versions[0].Imported.Made != read.Made {
		t.Errorf("the first version says: %+v", versions)
	}

	// Closed and opened again, the database says the same.
	if err := acme.Close(); err != nil {
		t.Fatal(err)
	}
	said(acmeAt(t, path, false), olgaDesigns)
}

// A database made before the record has no table for it: this engine
// makes one as it opens it, what was imported before says nothing, and
// what is imported from then on says its package (ADR-0120, item 4).
func TestADatabaseOfBeforeSaysItsImportsFromNowOn(t *testing.T) {
	ctx := context.Background()
	sandbox := openAcme(t, "acme-sandbox")
	path := filepath.Join(t.TempDir(), "acme.fado")
	acme := acmeAt(t, path, true)
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	// As an engine before the record left it: the versions, and no
	// table. On Postgres such a database also carries the mark of the
	// tables that engine made, which is not this engine's.
	for _, stmt := range []string{"DROP TABLE fado_imported", "DELETE FROM metadata WHERE key = '" + layoutKey + "'"} {
		if _, err := acme.writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := acme.Close(); err != nil {
		t.Fatal(err)
	}
	acme = acmeAt(t, path, false)
	if got := cameIn(t, acme, DefinitionClass, "TravelRequest", olgaDesigns); got != "1:-" {
		t.Errorf("a class imported before the record came in %q", got)
	}
	if def, err := acme.Definition(ctx, DefinitionClass, "TravelRequest", 0); err != nil || def.Defined == nil || def.Imported != nil {
		t.Errorf("a class imported before the record, read back: %+v %v", def, err)
	}
	changed := strings.Replace(travelRequest, `"days": {"type": "int", "required": true},`, `"days": {"type": "int", "required": true}, "purpose": {"type": "text"},`, 1)
	if _, err := sandbox.DefineClass(ctx, []byte(changed), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	pkg := exported(t, sandbox, "Travel_requests")
	if _, err := acme.ImportApp(ctx, pkg, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if got, want := cameIn(t, acme, DefinitionClass, "TravelRequest", olgaDesigns), "1:- 2:"+packageHash(pkg)[:8]; got != want {
		t.Errorf("after the next import the class came in %q, wanted %q", got, want)
	}
}

// An import that is refused writes nothing, and so no line of what it
// would have made (ADR-0120, item 1; ADR-0108, item 11).
func TestARefusedImportSaysNothing(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); return err },
		// acme has the app and its class, with a document in a state the
		// package's class does not have: the import is refused.
		func() error { _, err := acme.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := acme.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error {
			_, err := acme.DefineClass(ctx, []byte(strings.NewReplacer(`"list": ["asked", "approved"]`, `"list": ["asked", "checked", "approved"]`,
				`"transitions": [`, `"transitions": [{"name": "check", "from": "asked", "to": "checked"}, `).Replace(travelRequest)), olgaDesigns)
			return err
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := acme.Create(ctx, "TravelRequest", Values{"destination": "Oslo", "days": 3}, annTravels)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acme.Transition(ctx, "TravelRequest", doc.ID, "check", nil, annTravels); err != nil {
		t.Fatal(err)
	}
	// The sandbox's table changed too: the import would give it a version.
	if _, err := sandbox.DefineTable(ctx, []byte(strings.Replace(destination, `"code": "text",`, `"code": "text", "country": "text",`, 1)), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns); err == nil {
		t.Fatal("the import of a class without a state a document stands in was taken")
	}
	var lines int
	if err := acme.db.QueryRowContext(ctx, "SELECT count(*) FROM fado_imported").Scan(&lines); err != nil || lines != 0 {
		t.Errorf("a refused import left %d lines: %v", lines, err)
	}
	if got := cameIn(t, acme, DefinitionTable, "Destination", olgaDesigns); got != "1:-" {
		t.Errorf("the table after a refused import came in %q", got)
	}
}
