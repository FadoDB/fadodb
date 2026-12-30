package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/model"
)

// A free class (ADR-0142): who may define, change and remove one. The
// app Finance lets the group controlling make free classes. Ann and Carl
// are in controlling, Bob in purchasing, Ewa in accounting, and Dan is a
// designer. An agent works for Ann.
var (
	freeAnn   = Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"controlling"}}
	freeAgent = Principal{ID: "ann~agent", Kind: ActorAgent, For: "ann", Groups: []string{"controlling"}}
	freeCarl  = Principal{ID: "carl", Kind: ActorPerson, Groups: []string{"controlling"}}
	freeBob   = Principal{ID: "bob", Kind: ActorPerson, Groups: []string{"purchasing"}}
	freeEwa   = Principal{ID: "ewa", Kind: ActorPerson, Groups: []string{"accounting"}}
	freeDan   = Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}
)

const (
	freeFinance = `{"name": "Finance", "label": "Finance", "description": "The ledger, what is owed and what is paid.",
 "classes": {"define": ["controlling"]}}`

	// The ledger lines: accounting and controlling read them.
	freePosting = `{"name": "Posting", "app": "Finance",
 "variables": {
   "entity":  {"type": "text"},
   "account": {"type": "text"},
   "side":    {"type": "text", "values": ["debit", "credit"]},
   "period":  {"type": "text"},
   "amount":  {"type": "money", "scale": 2}
 },
 "states": {"initial": "posted", "list": ["posted"]},
 "access": {"read": "INGROUP(\"accounting\") OR INGROUP(\"controlling\")", "create": "INGROUP(\"accounting\")", "update": "FALSE", "delete": "FALSE"}}`
)

// freeServices is the page of the record: what outside services cost a
// company, month by month. more goes in after the variables, and read is
// its read line.
func freeServices(read, more string) string {
	return `{"name": "ServicesByMonth", "app": "Finance", "free": true,
 "label": "Outside services by month",
 "title": "\"Outside services of \" & entity",
 "variables": {
   "owner":    {"type": "text", "default": "IF(ACTINGFOR() <> \"\", ACTINGFOR(), USER())", "index": true},
   "entity":   {"type": "text", "required": true},
   "account":  {"type": "text", "default": "\"403\""},
   "by_month": {"mode": "live", "formula": "QUERY(Posting, {period, SUM(amount)}, state = \"posted\" AND entity = THIS.entity AND account = THIS.account AND side = \"debit\", {period})"},
   "total":    {"mode": "live", "formula": "LOOKUP(Posting, SUM(amount), state = \"posted\" AND entity = THIS.entity AND account = THIS.account AND side = \"debit\")"}` + more + `
 },
 "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "` + read + `", "create": "INGROUP(\"controlling\")",
            "update": "owner = USER() OR owner = ACTINGFOR()", "delete": "owner = USER() OR owner = ACTINGFOR()"}}`
}

const freeMine = `owner = USER() OR owner = ACTINGFOR()`

// openFree is a database with the app Finance, the ledger lines of two
// months, and nothing free yet.
func openFree(t *testing.T) (*Store, context.Context, string) {
	t.Helper()
	s, path := openStore(t, Options{HostAnswersFor: true})
	ctx := context.Background()
	if _, err := s.DefineApp(ctx, []byte(freeFinance), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(freePosting), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	for id, v := range map[string]Values{
		"P-1": {"entity": "acme", "account": "403", "side": "debit", "period": "2026-11", "amount": "100.00 PLN"},
		"P-2": {"entity": "acme", "account": "403", "side": "debit", "period": "2026-12", "amount": "250.00 PLN"},
		"P-3": {"entity": "acme", "account": "403", "side": "debit", "period": "2026-12", "amount": "50.00 PLN"},
		"P-4": {"entity": "acme", "account": "202", "side": "credit", "period": "2026-12", "amount": "400.00 PLN"},
	} {
		if _, err := s.Create(ctx, "Posting", v, As(freeEwa), WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, path
}

// freeRefused says whether err is a refusal with the code at the path.
func freeRefused(err error, code, path string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code && e.Path == path
}

// The case of the record, step by step.
func TestFreeClass_WhoMayDefineOne(t *testing.T) {
	s, ctx, _ := openFree(t)

	// 1. An agent that works for Ann defines the free class. Finance
	// lets controlling define, and the maker is Ann.
	cls, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeAgent))
	if err != nil || !cls.Free || cls.Version != 1 {
		t.Fatalf("Ann's agent defines the page: %+v, %v", cls, err)
	}
	def, err := s.Definition(ctx, DefinitionClass, "ServicesByMonth", 0)
	if err != nil || def.Maker != "ann" || def.Defined == nil || def.Defined.By != "ann~agent" || def.Defined.For != "ann" || def.Defined.Kind != ActorAgent {
		t.Fatalf("who made it: %s, %v", flat(def), err)
	}
	// 2 and 3. The agent makes its document, and Ann reads her figures.
	if _, err := s.Create(ctx, "ServicesByMonth", Values{"entity": "acme"}, As(freeAgent), WithID("acme")); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeAnn)); err != nil || v.Value != "400.00 PLN" {
		t.Errorf("Ann reads the total: %s, %v", flat(v), err)
	}
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "by_month", As(freeAnn)); err != nil || len(v.Rows) != 2 {
		t.Errorf("Ann reads the months: %s, %v", flat(v), err)
	}
	// Bob may not read Ann's page while it is hers alone.
	if _, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeBob)); code(err) != CodeUnknownDocument {
		t.Errorf("Bob reads Ann's page: %v; want unknown_document", err)
	}

	// 4. Ann defines the next version, which everybody may read.
	cls, err = s.DefineClass(ctx, []byte(freeServices(`INGROUP(\"everyone\")`, "")), As(freeAnn))
	if err != nil || cls.Version != 2 {
		t.Fatalf("Ann opens her page to everybody: %+v, %v", cls, err)
	}
	// 5. Bob reads it, and sees nothing: he may read no ledger line.
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeBob)); err != nil || v.Value != nil {
		t.Errorf("Bob reads the total: %s, %v; want blank", flat(v), err)
	}
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "by_month", As(freeBob)); err != nil || len(v.Rows) != 0 {
		t.Errorf("Bob reads the months: %s, %v; want none", flat(v), err)
	}
	// 6. Ewa reads it, with what she may read.
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeEwa)); err != nil || v.Value != "400.00 PLN" {
		t.Errorf("Ewa reads the total: %s, %v", flat(v), err)
	}

	// 11. Bob defines a free class in Finance: the app does not let him.
	bobs := strings.Replace(freeServices(freeMine, ""), `"ServicesByMonth"`, `"BobsPage"`, 1)
	if _, err := s.DefineClass(ctx, []byte(bobs), As(freeBob)); !freeRefused(err, CodeForbidden, "/classes/define") {
		t.Errorf("Bob defines a free class: %v; want forbidden at /classes/define", err)
	}
	// 12. Bob, and Carl whom the app lets define, change Ann's class:
	// neither made it.
	for _, p := range []Principal{freeBob, freeCarl} {
		_, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(p))
		var e *Error
		if !freeRefused(err, CodeForbidden, "/system/designers") || !errors.As(err, &e) || !strings.Contains(e.Hint, "made by ann") {
			t.Errorf("%s changes Ann's class: %v; want forbidden at /system/designers, naming Ann", p.ID, err)
		}
	}
	// A class that is not free is a designer's to define.
	plain := strings.Replace(bobs, ` "free": true,`, "", 1)
	if _, err := s.DefineClass(ctx, []byte(plain), As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann defines a designer's class: %v; want forbidden at /system/designers", err)
	}
	// A name a designer's class or a table has is taken.
	taken := strings.Replace(freeServices(freeMine, ""), `"ServicesByMonth"`, `"Posting"`, 1)
	if _, err := s.DefineClass(ctx, []byte(taken), As(freeAnn)); !freeRefused(err, CodeDuplicate, "/name") {
		t.Errorf("Ann defines a free class under a designer's name: %v; want duplicate at /name", err)
	}
	if _, err := s.DefineTable(ctx, []byte(`{"name": "Rates", "app": "Finance", "columns": {"code": "text", "rate": "number"}, "key": ["code"]}`), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	taken = strings.Replace(freeServices(freeMine, ""), `"ServicesByMonth"`, `"Rates"`, 1)
	if _, err := s.DefineClass(ctx, []byte(taken), As(freeAnn)); !freeRefused(err, CodeDuplicate, "/name") {
		t.Errorf("Ann defines a free class under a table's name: %v; want duplicate at /name", err)
	}
	// A call that names nobody defines nothing, whatever the app says.
	if _, err := s.DefineApp(ctx, []byte(`{"name": "Open", "classes": {"define": "TRUE"}}`), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	anybody := strings.NewReplacer(`"ServicesByMonth"`, `"AnybodysPage"`, `"app": "Finance"`, `"app": "Open"`).Replace(freeServices(freeMine, ""))
	if _, err := s.DefineClass(ctx, []byte(anybody)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("nobody defines a free class: %v; want forbidden at /system/designers", err)
	}
	if _, err := s.DefineClass(ctx, []byte(anybody), As(freeBob)); err != nil {
		t.Errorf("Bob defines a free class in an app that lets everybody: %v", err)
	}
	// A caller who talks to people outside the company makes no class,
	// whatever group it is in.
	outside := Principal{ID: "desk-agent", Kind: ActorAgent, Groups: []string{"controlling"}, Outside: true}
	theirs := strings.Replace(freeServices(freeMine, ""), `"ServicesByMonth"`, `"OutsidePage"`, 1)
	if _, err := s.DefineClass(ctx, []byte(theirs), As(outside)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("a caller from outside defines a free class: %v; want forbidden at /system/designers", err)
	}
	// Several classes in one call. A class that is a designer's refuses
	// the call by the group, as it always has; a refusal about one
	// definition says which.
	if _, err := s.DefineClasses(ctx, [][]byte{[]byte(freeServices(freeMine, "")), []byte(plain)}, As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann defines her class and a designer's in one call: %v; want forbidden at /system/designers", err)
	}
	if _, err := s.DefineClasses(ctx, [][]byte{[]byte(freeServices(freeMine, "")), []byte(taken)}, As(freeAnn)); !freeRefused(err, CodeDuplicate, "/1/name") {
		t.Errorf("Ann defines her class and one under a table's name in one call: %v; want duplicate at /1/name", err)
	}
	if _, err := s.DefineClasses(ctx, [][]byte{[]byte(bobs)}, As(freeBob)); !freeRefused(err, CodeForbidden, "/0/classes/define") {
		t.Errorf("Bob defines a free class in a call of several: %v; want forbidden at /0/classes/define", err)
	}

	// 13. Dan takes the class as a designer's, by its next version.
	designers := strings.Replace(freeServices(`INGROUP(\"everyone\")`, ""), ` "free": true,`, "", 1)
	cls, err = s.DefineClass(ctx, []byte(designers), As(freeDan))
	if err != nil || cls.Free || cls.Version != 3 {
		t.Fatalf("Dan takes the class: %+v, %v", cls, err)
	}
	if def, _ := s.Definition(ctx, DefinitionClass, "ServicesByMonth", 0); def.Maker != "" {
		t.Errorf("a designer's class says no maker: %s", flat(def))
	}
	// It is no longer Ann's to change, and its documents stay.
	if _, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeAnn)); !freeRefused(err, CodeDuplicate, "/name") {
		t.Errorf("Ann changes a designer's class: %v; want duplicate at /name", err)
	}
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeEwa)); err != nil || v.Value != "400.00 PLN" {
		t.Errorf("the page after Dan took it: %s, %v", flat(v), err)
	}
	// And back: it is Ann's again, since she made it.
	if _, err := s.DefineClass(ctx, []byte(freeServices(`INGROUP(\"everyone\")`, "")), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	if cls, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeAnn)); err != nil || cls.Version != 5 {
		t.Errorf("Ann changes her class after Dan gave it back: %+v, %v", cls, err)
	}
}

// The findings of a free class reach whoever defines it, as they reach a
// designer: what it may not hold is said with its place.
func TestFreeClass_WhatItMayNotHoldIsRefused(t *testing.T) {
	s, ctx, _ := openFree(t)
	kept := freeServices(freeMine, `,
   "kept_total": {"type": "money(2)", "formula": "LOOKUP(Posting, SUM(amount), entity = THIS.entity)", "mode": "triggered", "on": ["refresh"]}`)
	_, err := s.DefineClass(ctx, []byte(kept), As(freeAnn))
	var diags model.Diagnostics
	if !errors.As(err, &diags) || len(diags) != 1 || diags[0].Code != model.CodeNotAllowed || diags[0].Path != "/variables/kept_total/formula" {
		t.Fatalf("a free class that keeps what it looked up: %v", err)
	}
	// The same class is a designer's to define, without the word.
	if _, err := s.DefineClass(ctx, []byte(strings.Replace(kept, ` "free": true,`, "", 1)), As(freeDan)); err != nil {
		t.Errorf("the same class, a designer's: %v", err)
	}
	// ValidateClass says the same, to anybody, and stores nothing.
	found := s.ValidateClasses([][]byte{[]byte(strings.Replace(kept, `"ServicesByMonth"`, `"Another"`, 1))})
	if !found.Refuses() || !found.Has(model.CodeNotAllowed) {
		t.Errorf("validate: %v", found)
	}
}

// The maker and the designers change a free class and remove it: its
// documents to the current version, its words, and the class itself.
func TestFreeClass_ItsMakerChangesAndRemovesIt(t *testing.T) {
	s, ctx, _ := openFree(t)
	if _, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeAnn)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "ServicesByMonth", Values{"entity": "acme"}, As(freeAnn), WithID("acme")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(freeServices(freeMine, `,
   "note": {"type": "text"}`)), As(freeAnn)); err != nil {
		t.Fatal(err)
	}
	// Its documents to the current version.
	if _, err := s.Migrate(ctx, "ServicesByMonth", As(freeCarl)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Carl migrates Ann's class: %v; want forbidden", err)
	}
	if n, err := s.Migrate(ctx, "ServicesByMonth", As(freeAgent)); err != nil || n != 1 {
		t.Errorf("Ann's agent migrates her class: %d, %v", n, err)
	}
	if _, err := s.Migrate(ctx, "Posting", As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann migrates a designer's class: %v; want forbidden", err)
	}
	// Its words in another language.
	const words = `{"class": "ServicesByMonth", "language": "pl", "label": "Usługi obce według miesięcy"}`
	if _, err := s.DefineWords(ctx, []byte(words), As(freeBob)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Bob defines the words of Ann's class: %v; want forbidden", err)
	}
	if _, err := s.DefineWords(ctx, []byte(words), As(freeAnn)); err != nil {
		t.Errorf("Ann defines the words of her class: %v", err)
	}
	if _, err := s.DefineWords(ctx, []byte(`{"class": "Posting", "language": "pl", "label": "Zapis"}`), As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann defines the words of a designer's class: %v; want forbidden", err)
	}
	if err := s.RemoveWords(ctx, WordsOf{Class: "ServicesByMonth", Language: "pl"}, As(freeCarl)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Carl removes the words of Ann's class: %v; want forbidden", err)
	}
	if err := s.RemoveWords(ctx, WordsOf{Class: "ServicesByMonth", Language: "pl"}, As(freeAnn)); err != nil {
		t.Errorf("Ann removes the words of her class: %v", err)
	}

	// The list of the free classes, and of the designers'.
	if free, err := s.ClassesThat("Finance", true); err != nil || strings.Join(free, " ") != "ServicesByMonth" {
		t.Errorf("the free classes of Finance: %v, %v", free, err)
	}
	if theirs, err := s.ClassesThat("Finance", false); err != nil || strings.Join(theirs, " ") != "Posting" {
		t.Errorf("the designers' classes of Finance: %v, %v", theirs, err)
	}
	if _, err := s.ClassesThat("Nothing", true); code(err) != CodeUnknownApp {
		t.Errorf("the free classes of no app: %v", err)
	}

	// When the app takes its line away, the maker changes nothing more;
	// the class and its document stay.
	if _, err := s.DefineApp(ctx, []byte(`{"name": "Finance", "label": "Finance"}`), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeAnn)); !freeRefused(err, CodeForbidden, "/classes/define") {
		t.Errorf("Ann changes her class in an app that lets nobody: %v; want forbidden at /classes/define", err)
	}
	if _, err := s.RemoveClass(ctx, "ServicesByMonth", As(freeAnn)); !freeRefused(err, CodeForbidden, "/classes/define") {
		t.Errorf("Ann removes her class in an app that lets nobody: %v; want forbidden at /classes/define", err)
	}
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeAnn)); err != nil || v.Value != "400.00 PLN" {
		t.Errorf("the page in an app that lets nobody: %s, %v", flat(v), err)
	}
	if _, err := s.DefineApp(ctx, []byte(freeFinance), As(freeDan)); err != nil {
		t.Fatal(err)
	}

	// Removing it: a designer's work, and its maker's.
	if _, err := s.RemoveClass(ctx, "ServicesByMonth", As(freeCarl)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Carl removes Ann's class: %v; want forbidden", err)
	}
	if _, err := s.RemoveClass(ctx, "Posting", As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann removes a designer's class: %v; want forbidden", err)
	}
	if _, err := s.RemoveApp(ctx, "Finance", As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann removes the app: %v; want forbidden", err)
	}
	if plan, err := s.PreviewRemove(ctx, RemovalOf{Class: "ServicesByMonth"}, As(freeAnn)); err != nil || plan.Blocked != nil {
		t.Errorf("Ann asks what removing her class takes: %s, %v", flat(plan), err)
	}
	if _, err := s.RemoveClass(ctx, "ServicesByMonth", As(freeAnn)); err != nil {
		t.Fatalf("Ann removes her class: %v", err)
	}
	// A class made again under the name is its new maker's.
	if _, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeCarl)); err != nil {
		t.Fatalf("Carl makes a class under the name Ann's had: %v", err)
	}
	if def, err := s.Definition(ctx, DefinitionClass, "ServicesByMonth", 0); err != nil || def.Maker != "carl" {
		t.Errorf("who made the class that came after: %s, %v", flat(def), err)
	}
	if _, err := s.DefineClass(ctx, []byte(freeServices(`INGROUP(\"everyone\")`, "")), As(freeAnn)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Ann changes the class Carl made: %v; want forbidden", err)
	}
}

// A free class across a closing and an opening of the database
// (the stored definitions are compiled again, leniently): it is still
// free, its maker is still its maker, and the app still says who may.
func TestFreeClass_AcrossAReopening(t *testing.T) {
	s, ctx, path := openFree(t)
	if _, err := s.DefineClass(ctx, []byte(freeServices(freeMine, "")), As(freeAgent)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "ServicesByMonth", Values{"entity": "acme"}, As(freeAnn), WithID("acme")); err != nil {
		t.Fatal(err)
	}
	s = openedAgain(t, s, path)
	if free, err := s.ClassesThat("", true); err != nil || strings.Join(free, " ") != "ServicesByMonth" {
		t.Errorf("the free classes after a reopening: %v, %v", free, err)
	}
	if def, err := s.Definition(ctx, DefinitionClass, "ServicesByMonth", 0); err != nil || def.Maker != "ann" {
		t.Errorf("its maker after a reopening: %s, %v", flat(def), err)
	}
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "total", As(freeAnn)); err != nil || v.Value != "400.00 PLN" {
		t.Errorf("the page after a reopening: %s, %v", flat(v), err)
	}
	if _, err := s.DefineClass(ctx, []byte(freeServices(`INGROUP(\"everyone\")`, "")), As(freeCarl)); !freeRefused(err, CodeForbidden, "/system/designers") {
		t.Errorf("Carl changes Ann's class after a reopening: %v; want forbidden", err)
	}
	if _, err := s.DefineClass(ctx, []byte(freeServices(`INGROUP(\"everyone\")`, "")), As(freeAnn)); err != nil {
		t.Errorf("Ann changes her class after a reopening: %v", err)
	}
	// The class it reads changes under it: the ledger line loses a
	// variable the page names. The engine keeps what a class reads.
	lost := strings.Replace(freePosting, `"period":  {"type": "text"},`, "", 1)
	if _, err := s.DefineClass(ctx, []byte(lost), As(freeDan)); err == nil {
		t.Errorf("a variable a free class reads was taken away under it")
	}
	s = openedAgain(t, s, path)
	if v, err := s.Live(ctx, "ServicesByMonth", "acme", "by_month", As(freeAnn)); err != nil || len(v.Rows) != 2 {
		t.Errorf("the months after a second reopening: %s, %v", flat(v), err)
	}
}
