package store

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The definitions of the case of ADR-0108: Olga builds Travel requests in
// acme-sandbox. A travel request names its destination, whose daily
// allowance a table holds, and once approved it makes an expense of the
// app Expenses, which both databases have.
const (
	travelApp   = `{"name": "Travel_requests", "label": "Travel requests", "description": "Trips asked for and approved before anybody books one."}`
	expensesApp = `{"name": "Expenses", "label": "Expenses"}`
	expenseV1   = `{"name": "Expense", "app": "Expenses", "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}},
 "states": {"initial": "filed", "list": ["filed", "paid"], "final": ["paid"]}, "transitions": [{"name": "pay", "from": "filed", "to": "paid"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	destination = `{"name": "Destination", "app": "Travel_requests", "label": "Destinations", "description": "Where a trip goes, and its daily allowance; a Destination is looked up by code.",
 "columns": {"code": "text", "per_diem": {"type": "money(2)", "label": "Per diem"}}, "key": ["code"],
 "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"travel_approvers\")"}}`
	travelRequest = `{"name": "TravelRequest", "app": "Travel_requests", "label": "Travel request", "description": "A trip to a Destination, approved by travel_approvers.",
 "variables": {"destination": {"type": "text", "required": true}, "days": {"type": "int", "required": true},
  "allowance": {"formula": "LOOKUP(Destination, per_diem, code = THIS.destination) * days"}},
 "states": {"initial": "asked", "list": ["asked", "approved"], "final": ["approved"]},
 "transitions": [{"name": "approve", "from": "asked", "to": "approved"}],
 "rules": [{"on": "transition", "name": "approve", "do": [{"action": "create", "class": "Expense", "values": {"what": "\"Trip to \" & destination", "total": "allowance"}}]}],
 "access": {"read": "TRUE", "create": "INGROUP(\"travellers\")", "update": "INGROUP(\"travel_approvers\")", "delete": "FALSE"}}`
)

var (
	olgaDesigns = As(Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}})
	// annTravels asks for trips and approves them.
	annTravels = As(Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"travellers", "travel_approvers"}})
)

// openAcme opens a database that keeps its users, with Olga in it and the
// app Expenses defined.
func openAcme(t *testing.T, name string) *Store {
	t.Helper()
	clock := &still{now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	s := openUsers(t, filepath.Join(t.TempDir(), name+".fado"), clock)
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

func exported(t *testing.T, s *Store, app string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := s.ExportApp(context.Background(), &buf, app, olgaDesigns); err != nil {
		t.Fatalf("export of %s: %v", app, err)
	}
	return buf.Bytes()
}

// says is a plan in a line a test compares: each thing's kind, name,
// status and the name of its copy, then each group.
func says(p *ImportPreview) string {
	var parts []string
	for _, th := range p.Things {
		part := th.Kind + " " + th.Name + " " + th.Status
		if th.As != "" {
			part += " as " + th.As
		}
		if len(th.Refusals) > 0 {
			part += " (" + th.Refusals[0].Code + ")"
		}
		parts = append(parts, part)
	}
	for _, g := range p.Groups {
		parts = append(parts, "group "+g.Name+" "+g.Status)
	}
	return strings.Join(parts, "; ")
}

func logIsClean(t *testing.T, s *Store, where string) {
	t.Helper()
	check, err := s.CheckLog(context.Background(), olgaDesigns)
	if err != nil || len(check.Faults) != 0 {
		t.Errorf("the log of %s after the import: %v %+v", where, err, check)
	}
}

// Olga exports Travel requests from acme-sandbox and imports it into
// acme (ADR-0108, step 1): the preview says what is new and what the
// package needs of another app, the import makes it, and a second import
// of the same package changes nothing.
func TestAnAppGoesToProduction(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	if _, err := sandbox.CreateGroup(ctx, Group{Name: "travel_approvers", Description: "Approve trips before they are booked."}, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	// Meanwhile Ann gives Expense on acme a version 2.
	if _, err := acme.DefineClass(ctx, []byte(strings.Replace(expenseV1, `"what": {"type": "text"}`, `"what": {"type": "text"}, "director": {"type": "text"}`, 1)), olgaDesigns); err != nil {
		t.Fatal(err)
	}

	pkg := exported(t, sandbox, "Travel_requests")
	read, err := ReadPackage(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if read.Format != 1 || read.App != "Travel_requests" || read.Data || len(read.Definitions.Tables) != 1 || len(read.Definitions.Classes) != 1 ||
		len(read.Needs) != 1 || read.Needs[0] != (PackageNeed{Kind: "class", Name: "Expense"}) || len(read.Groups) != 2 ||
		read.Groups[0] != (PackageGroup{Name: "travel_approvers", Description: "Approve trips before they are booked."}) || read.Groups[1].Name != "travellers" {
		t.Fatalf("the package: %+v", read)
	}
	if bytes.Contains(read.Definitions.Classes[0], []byte(`"version"`)) {
		t.Errorf("a package carries no version: %s", read.Definitions.Classes[0])
	}

	plan, err := acme.PreviewImport(ctx, pkg, olgaDesigns)
	want := "app Travel_requests new; table Destination new; class TravelRequest new; class Expense there; group travel_approvers new; group travellers new"
	if err != nil || says(plan) != want || plan.Refused {
		t.Fatalf("the preview: %v\n%s\nwanted\n%s", err, says(plan), want)
	}
	if _, ok := acme.App("Travel_requests"); ok {
		t.Fatal("a preview made the app")
	}
	done, err := acme.ImportApp(ctx, pkg, olgaDesigns)
	if err != nil || says(done) != want {
		t.Fatalf("the import: %v %s", err, says(done))
	}
	if cls, ok := acme.Class("TravelRequest"); !ok || cls.Version != 1 || cls.App != "Travel_requests" {
		t.Errorf("the class on acme: %+v", cls)
	}
	if g, err := acme.GetGroup(ctx, "travel_approvers", olgaDesigns); err != nil || g.Description != "Approve trips before they are booked." || g.Members != 0 {
		t.Errorf("the group on acme: %+v %v", g, err)
	}
	if exp, _ := acme.Class("Expense"); exp.Version != 2 {
		t.Errorf("Ann's version of Expense is %d after the import", exp.Version)
	}
	logIsClean(t, acme, "acme")

	// The same package again changes nothing.
	again, err := acme.ImportApp(ctx, pkg, olgaDesigns)
	want = "app Travel_requests unchanged; table Destination unchanged; class TravelRequest unchanged; class Expense there; group travel_approvers there; group travellers there"
	if err != nil || says(again) != want {
		t.Errorf("a second import: %v\n%s\nwanted\n%s", err, says(again), want)
	}
}

// A class of the app that changed is a new version on acme, and a
// document that stands there adopts it at its next commit (ADR-0039).
func TestAChangedClassIsANewVersion(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	for _, s := range []*Store{sandbox, acme} {
		if _, err := s.DefineApp(ctx, []byte(travelApp), olgaDesigns); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DefineTable(ctx, []byte(destination), olgaDesigns); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DefineClass(ctx, []byte(travelRequest), olgaDesigns); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := acme.Create(ctx, "TravelRequest", Values{"destination": "Oslo", "days": 3}, annTravels)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(travelRequest, `"days": {"type": "int", "required": true},`, `"days": {"type": "int", "required": true}, "purpose": {"type": "text"},`, 1)
	if _, err := sandbox.DefineClass(ctx, []byte(changed), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	pkg := exported(t, sandbox, "Travel_requests")
	done, err := acme.ImportApp(ctx, pkg, olgaDesigns)
	if err != nil || !strings.Contains(says(done), "class TravelRequest version") || !strings.Contains(says(done), "table Destination unchanged") {
		t.Fatalf("the import of a changed class: %v %s", err, says(done))
	}
	for _, th := range done.Things {
		if th.Name == "TravelRequest" && (th.Version != 2 || th.Replaces == nil || th.Replaces.Version != 1 || th.Replaces.By != "olga") {
			t.Errorf("what the new version replaces: %+v %+v", th, th.Replaces)
		}
	}
	// The document still stands under version 1, and adopts version 2
	// at its next commit.
	before, _ := acme.Get(ctx, "TravelRequest", doc.ID, annTravels)
	if before.ClassVersion != 1 {
		t.Errorf("the import touched the document: %+v", before)
	}
	after, err := acme.Set(ctx, "TravelRequest", doc.ID, Values{"purpose": "the customer in Oslo"}, annTravels)
	if err != nil || after.ClassVersion != 2 || after.Values["purpose"] != "the customer in Oslo" {
		t.Errorf("the next commit: %v %+v", err, after)
	}
	logIsClean(t, acme, "acme")
}

// A name another app holds becomes a numbered copy, and every reference
// of the package is renamed with it; words for people are not.
func TestANameOfAnotherAppIsANumberedCopy(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	if _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	// On acme the logistics team keeps a table Destination of its own.
	if _, err := acme.DefineApp(ctx, []byte(`{"name": "Logistics"}`), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Logistics", "columns": {"depot": "text"}, "key": ["depot"]}`), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	pkg := exported(t, sandbox, "Travel_requests")
	done, err := acme.ImportApp(ctx, pkg, olgaDesigns)
	want := "app Travel_requests new; table Destination copy as Destination_2; class TravelRequest new; class Expense there; group travel_approvers new; group travellers new"
	if err != nil || says(done) != want {
		t.Fatalf("the import beside another app's Destination: %v\n%s\nwanted\n%s", err, says(done), want)
	}
	tbl, ok := acme.Table("Destination_2")
	if !ok || tbl.App != "Travel_requests" || !strings.Contains(tbl.Description, "a Destination is looked up by code") {
		t.Errorf("the copy: %+v", tbl)
	}
	cls, _ := acme.Class("TravelRequest")
	if stored := acme.classes["TRAVELREQUEST"].json; !bytes.Contains(stored, []byte("LOOKUP(Destination_2, per_diem, code = THIS.destination)")) {
		t.Errorf("the reference is not renamed: %s", stored)
	}
	if !strings.Contains(cls.Description, "A trip to a Destination") {
		t.Errorf("the words were renamed: %s", cls.Description)
	}
	if logistics, _ := acme.Table("Destination"); logistics.App != "Logistics" || logistics.Version != 1 {
		t.Errorf("the other app's table: %+v", logistics)
	}
}

// An app imported again finds the numbered copy the first import made, and
// makes no other (ADR-0108, items 12 and 14): Destination_2 is the app's
// table, unchanged by the same package, and given a new version by a
// changed one. Before, each import made one more copy: Destination_3, then
// Destination_4.
func TestAnImportAgainFindsItsNumberedCopy(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); return err },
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
	pkg := exported(t, sandbox, "Travel_requests")
	if done, err := acme.ImportApp(ctx, pkg, olgaDesigns); err != nil || !strings.Contains(says(done), "table Destination copy as Destination_2") {
		t.Fatalf("the first import: %v %s", err, says(done))
	}
	// The same package again: everything is there as it was.
	want := "app Travel_requests unchanged; table Destination unchanged as Destination_2; class TravelRequest unchanged; class Expense there; group travel_approvers there; group travellers there"
	seen, err := acme.PreviewImport(ctx, pkg, olgaDesigns)
	if err != nil || says(seen) != want {
		t.Fatalf("the preview of the same package again: %v\n%s\nwanted\n%s", err, says(seen), want)
	}
	done, err := acme.ImportApp(ctx, pkg, olgaDesigns)
	if err != nil || says(done) != want {
		t.Fatalf("the same package again: %v\n%s\nwanted\n%s", err, says(done), want)
	}
	if _, ok := acme.Table("Destination_3"); ok {
		t.Error("the import made one more copy, Destination_3")
	}
	// The sandbox changes the table: the copy gets the new version.
	changed := strings.Replace(destination, `"key": ["code"]`, `"key": ["code"], "description": "Where a trip goes; its country too."`, 1)
	changed = strings.Replace(changed, `"description": "Where a trip goes, and its daily allowance; a Destination is looked up by code.",`, ``, 1)
	changed = strings.Replace(changed, `"code": "text",`, `"code": "text", "country": "text",`, 1)
	if _, err := sandbox.DefineTable(ctx, []byte(changed), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	done, err = acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns)
	if err != nil || !strings.Contains(says(done), "table Destination version as Destination_2; class TravelRequest unchanged") {
		t.Fatalf("a changed table: %v %s", err, says(done))
	}
	for _, th := range done.Things {
		if th.Name == "Destination" && (th.Version != 2 || th.Replaces == nil || th.Replaces.Version != 1 || th.Replaces.By != "olga") {
			t.Errorf("the new version of the copy: %+v %+v", th, th.Replaces)
		}
	}
	tbl, ok := acme.Table("Destination_2")
	if !ok || tbl.Version != 2 || tbl.App != "Travel_requests" || tbl.Description != "Where a trip goes; its country too." {
		t.Errorf("the copy: %+v", tbl)
	}
	if _, ok := acme.Table("Destination_3"); ok {
		t.Error("the changed table made one more copy, Destination_3")
	}
	if logistics, _ := acme.Table("Destination"); logistics.App != "Logistics" || logistics.Version != 1 {
		t.Errorf("the other app's table: %+v", logistics)
	}
	if stored := acme.classes["TRAVELREQUEST"].json; !bytes.Contains(stored, []byte("LOOKUP(Destination_2, per_diem, code = THIS.destination)")) {
		t.Errorf("the reference: %s", stored)
	}
}

// A database the fault before this hit holds two copies of the app's
// table, Destination_2 and Destination_3: the import again takes the first,
// and makes no fourth.
func TestTheFirstOfTwoCopiesIsTaken(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	copyOf := func(name string) string {
		return strings.Replace(destination, `"name": "Destination"`, `"name": "`+name+`"`, 1)
	}
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := acme.DefineApp(ctx, []byte(`{"name": "Logistics"}`), olgaDesigns); return err },
		func() error {
			_, err := acme.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Logistics", "columns": {"depot": "text"}, "key": ["depot"]}`), olgaDesigns)
			return err
		},
		func() error { _, err := acme.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error {
			_, err := acme.DefineTable(ctx, []byte(copyOf("Destination_3")), olgaDesigns)
			return err
		},
		func() error {
			_, err := acme.DefineTable(ctx, []byte(copyOf("Destination_2")), olgaDesigns)
			return err
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	done, err := acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns)
	if err != nil || !strings.Contains(says(done), "table Destination unchanged as Destination_2") {
		t.Fatalf("%v %s", err, says(done))
	}
	if _, ok := acme.Table("Destination_4"); ok {
		t.Error("the import made a fourth")
	}
}

// A class and an action find the copies an earlier import made of them
// too: a class of the app named TravelRequest_2, and an action audit.note_2
// that only the app's classes call.
func TestAClassAndAnActionFindTheirCopiesAgain(t *testing.T) {
	ctx := context.Background()
	// Both programs implement the note, and the copy's too.
	open := func(name string) *Store {
		note := func(context.Context, *ActionCall) (Values, error) { return nil, nil }
		s, err := Open(filepath.Join(t.TempDir(), name+".fado"), Options{Users: true, Outbox: OutboxOptions{Manual: true},
			Actions: map[string]ActionFunc{"audit.note": note, "audit.note_2": note}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if _, err := s.CreateUser(ctx, User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}}, machine); err != nil {
			t.Fatal(err)
		}
		return s
	}
	sandbox, acme := open("acme-sandbox"), open("acme")
	trip := `{"name": "TravelRequest", "app": "Travel_requests", "variables": {"destination": {"type": "text"}},
 "states": {"initial": "asked", "list": ["asked", "approved"], "final": ["approved"]}, "transitions": [{"name": "approve", "from": "asked", "to": "approved"}],
 "rules": [{"on": "transition", "name": "approve", "do": [{"action": "audit.note", "args": {"what": "destination"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	theirs := `{"name": "TravelRequest", "app": "Logistics", "variables": {"depot": {"type": "text"}},
 "states": {"initial": "open", "list": ["open", "shut"], "final": ["shut"]}, "transitions": [{"name": "shut", "from": "open", "to": "shut"}],
 "rules": [{"on": "transition", "name": "shut", "do": [{"action": "audit.note"}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error {
			_, err := sandbox.DefineAction(ctx, []byte(`{"name": "audit.note", "params": {"what": "text"}}`), olgaDesigns)
			return err
		},
		func() error { _, err := sandbox.DefineClass(ctx, []byte(trip), olgaDesigns); return err },
		func() error { _, err := acme.DefineApp(ctx, []byte(`{"name": "Logistics"}`), olgaDesigns); return err },
		func() error {
			_, err := acme.DefineAction(ctx, []byte(`{"name": "audit.note"}`), olgaDesigns)
			return err
		},
		func() error { _, err := acme.DefineClass(ctx, []byte(theirs), olgaDesigns); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	pkg := exported(t, sandbox, "Travel_requests")
	first := "app Travel_requests new; action audit.note copy as audit.note_2; class TravelRequest copy as TravelRequest_2"
	if done, err := acme.ImportApp(ctx, pkg, olgaDesigns); err != nil || !strings.HasPrefix(says(done), first) {
		t.Fatalf("the first import: %v\n%s\nwanted it to begin\n%s", err, says(done), first)
	}
	again := "app Travel_requests unchanged; action audit.note unchanged as audit.note_2; class TravelRequest unchanged as TravelRequest_2"
	done, err := acme.ImportApp(ctx, pkg, olgaDesigns)
	if err != nil || !strings.HasPrefix(says(done), again) {
		t.Fatalf("the same package again: %v\n%s\nwanted it to begin\n%s", err, says(done), again)
	}
	if _, ok := acme.Class("TravelRequest_3"); ok {
		t.Error("one more copy of the class")
	}
	if _, ok := acme.actions["AUDIT.NOTE_3"]; ok {
		t.Error("one more copy of the action")
	}
	if stored := acme.classes["TRAVELREQUEST_2"].json; !bytes.Contains(stored, []byte(`"audit.note_2"`)) {
		t.Errorf("the class calls: %s", stored)
	}
	if theirs, _ := acme.Class("TravelRequest"); theirs.App != "Logistics" || theirs.Version != 1 {
		t.Errorf("the other app's class: %+v", theirs)
	}
	// The copies say the import that made them, and the other app's
	// things of the same names say nothing (ADR-0120).
	for name, in := range map[string]string{"audit.note_2": packageHash(pkg), "audit.note": ""} {
		def, err := acme.Definition(ctx, DefinitionAction, name, 0)
		if err != nil || (def.Imported == nil) != (in == "") || (def.Imported != nil && def.Imported.Package != in) {
			t.Errorf("the action %s says its import: %+v %v", name, def, err)
		}
	}
	if got, want := cameIn(t, acme, DefinitionClass, "TravelRequest_2", olgaDesigns), "1:"+packageHash(pkg)[:8]; got != want {
		t.Errorf("the copy of the class came in %q, wanted %q", got, want)
	}
	if got := cameIn(t, acme, DefinitionClass, "TravelRequest", olgaDesigns); got != "1:-" {
		t.Errorf("the other app's class came in %q", got)
	}
}

// With data, the documents of a class imported again go into its copy, and
// the copy's documents are the ones the check of ids asks after: the same
// documents a second time are refused, as for a class of the app's own name.
func TestTheDataOfACopyComesOnce(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	for _, step := range []func() error{
		func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
		func() error { _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); return err },
		func() error { _, err := acme.DefineApp(ctx, []byte(`{"name": "Logistics"}`), olgaDesigns); return err },
		func() error {
			_, err := acme.DefineClass(ctx, []byte(`{"name": "TravelRequest", "app": "Logistics", "variables": {"depot": {"type": "text"}}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), olgaDesigns)
			return err
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sandbox.Create(ctx, "TravelRequest", Values{"destination": "LIS", "days": 2}, annTravels); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := sandbox.ExportApp(ctx, &buf, "Travel_requests", olgaKeeps, WithData(), forAuditor); err != nil {
		t.Fatal(err)
	}
	pkg := buf.Bytes()
	if done, err := acme.ImportApp(ctx, pkg, olgaDesigns, WithData()); err != nil || !strings.Contains(says(done), "documents TravelRequest new as TravelRequest_2") {
		t.Fatalf("the first import: %v %s", err, says(done))
	}
	done, err := acme.ImportApp(ctx, pkg, olgaDesigns, WithData())
	if code(err) != CodeNotAllowed || !strings.Contains(says(done), "class TravelRequest unchanged as TravelRequest_2") || !strings.Contains(says(done), "documents TravelRequest refused as TravelRequest_2 (duplicate)") {
		t.Fatalf("the same documents again: %v %s", err, says(done))
	}
}

// What ADR-0039 refuses refuses the whole import, and the database is as
// it was: a state the package's class no longer has, while a document of
// acme stands in it.
func TestARefusalLeavesTheDatabaseAsItWas(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	for _, s := range []*Store{sandbox, acme} {
		if _, err := s.DefineApp(ctx, []byte(travelApp), olgaDesigns); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DefineTable(ctx, []byte(destination), olgaDesigns); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DefineClass(ctx, []byte(travelRequest), olgaDesigns); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := acme.Create(ctx, "TravelRequest", Values{"destination": "Oslo", "days": 3}, annTravels); err != nil {
		t.Fatal(err)
	}
	// In the sandbox the trip is decided at once: no state asked.
	noAsked := strings.Replace(strings.Replace(travelRequest, `"initial": "asked", "list": ["asked", "approved"]`, `"initial": "open", "list": ["open", "approved"]`, 1),
		`"from": "asked"`, `"from": "open"`, 1)
	if _, err := sandbox.DefineClass(ctx, []byte(noAsked), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	// And the app and the table change too, which must not reach acme
	// either.
	if _, err := sandbox.DefineApp(ctx, []byte(strings.Replace(travelApp, "Trips asked for", "Trips", 1)), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	pkg := exported(t, sandbox, "Travel_requests")
	plan, err := acme.PreviewImport(ctx, pkg, olgaDesigns)
	if err != nil || !plan.Refused || !strings.Contains(says(plan), "class TravelRequest refused (not_allowed)") {
		t.Fatalf("the preview: %v %s", err, says(plan))
	}
	if _, err := acme.ImportApp(ctx, pkg, olgaDesigns); codeOfErr(err) != CodeNotAllowed || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("the import: %v", err)
	}
	if a, _ := acme.App("Travel_requests"); a.Version != 1 {
		t.Errorf("the app has version %d after a refused import", a.Version)
	}
	if cls, _ := acme.Class("TravelRequest"); cls.Version != 1 {
		t.Errorf("the class has version %d after a refused import", cls.Version)
	}
	logIsClean(t, acme, "acme")
}

// An action definition travels, and a connection the database cannot
// call refuses the import (ADR-0108, item 17).
func TestAMissingConnectionRefuses(t *testing.T) {
	ctx := context.Background()
	acme := openAcme(t, "acme")
	pkg := &AppPackage{Format: PackageFormat, App: "Travel_requests", Groups: []PackageGroup{}}
	pkg.Definitions.App = []byte(travelApp)
	pkg.Definitions.Actions = append(pkg.Definitions.Actions, []byte(`{"name": "agency.book", "params": {"trip": "text"}, "connection": {"name": "agency", "secrets": ["token"]},
 "request": {"url": "\"https://agency.example/v1/bookings\"", "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"}, "body": {"trip": "trip"}}}`))
	var buf bytes.Buffer
	if err := writePackage(&buf, pkg, nil); err != nil {
		t.Fatal(err)
	}
	plan, err := acme.PreviewImport(ctx, buf.Bytes(), olgaDesigns)
	if err != nil || !plan.Refused || !strings.Contains(says(plan), "action agency.book refused") {
		t.Fatalf("the preview: %v %s", err, says(plan))
	}
	if _, err := acme.ImportApp(ctx, buf.Bytes(), olgaDesigns); codeOfErr(err) != CodeNotAllowed {
		t.Errorf("the import: %v", err)
	}
	if _, ok := acme.App("Travel_requests"); ok {
		t.Error("a refused import made the app")
	}
}

// A package is read only when it is one, of a format this engine reads,
// and the rewrite of a definition keeps its order and its words.
func TestThePackageAndItsRewrite(t *testing.T) {
	for raw, code := range map[string]string{
		"not a zip": CodeBadValue,
	} {
		if _, err := ReadPackage([]byte(raw)); codeOfErr(err) != code {
			t.Errorf("%q: %v", raw, err)
		}
	}
	future := &AppPackage{Format: 2, App: "X"}
	future.Definitions.App = []byte(`{"name": "X"}`)
	var buf bytes.Buffer
	_ = writePackage(&buf, future, nil)
	if _, err := ReadPackage(buf.Bytes()); codeOfErr(err) != CodeBadValue || !strings.Contains(err.Error(), "this engine reads format 1") {
		t.Errorf("a package of format 2: %v", err)
	}
	def := []byte(`{"name": "Trip", "version": 4, "label": "Trip to Destination", "variables": {"b": {"formula": "LOOKUP(Destination, rate, code = THIS.destination) > 0"}, "a": {"type": "text"}},
 "rules": [{"on": "create", "do": [{"action": "table.insert", "table": "Destination", "row": {"code": "\"Destination\""}}]}]}`)
	got, err := renameIn(withoutVersion(def), map[string]string{"DESTINATION": "Destination_2"})
	want := `{"name":"Trip","label":"Trip to Destination","variables":{"b":{"formula":"LOOKUP(Destination_2, rate, code = THIS.destination) > 0"},"a":{"type":"text"}},"rules":[{"on":"create","do":[{"action":"table.insert","table":"Destination_2","row":{"code":"\"Destination\""}}]}]}`
	if err != nil || string(got) != want {
		t.Errorf("the rewrite:\n%s\nwanted\n%s", got, want)
	}
}

// codeOfErr is the code of a refusal, or "" for none.
func codeOfErr(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
