package model

import (
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/formula"
)

// A free class (ADR-0142): what an app says about who may make one, and
// what such a class may hold.

func TestParseApp_WhoMayMakeAFreeClass(t *testing.T) {
	def, diags := ParseApp([]byte(`{"name": "Finance", "classes": {"define": ["controlling", "accounting"]}}`))
	if len(diags) != 0 || def.Classes == nil || def.Classes.Who == nil || len(def.Classes.Who.Groups) != 2 {
		t.Fatalf("a list of groups: %+v, %v", def, diags)
	}
	def, diags = ParseApp([]byte(`{"name": "Finance", "classes": {"define": "INGROUP(\"controlling\") AND USERKIND() = \"agent\""}}`))
	if len(diags) != 0 || def.Classes.Who == nil || def.Classes.Who.Formula == nil {
		t.Fatalf("a condition over the caller: %+v, %v", def, diags)
	}
	// The block with nothing in it, and an app without it: nobody may.
	def, diags = ParseApp([]byte(`{"name": "Finance", "classes": {}}`))
	if len(diags) != 0 || def.Classes == nil || def.Classes.Who != nil {
		t.Fatalf("a block that says nothing: %+v, %v", def, diags)
	}
	if def, diags = ParseApp([]byte(`{"name": "Finance"}`)); len(diags) != 0 || def.Classes != nil {
		t.Fatalf("an app without the block: %+v, %v", def, diags)
	}
	for wrong, want := range map[string]struct{ code, path string }{
		`{"name": "Finance", "classes": {"define": []}}`:                                       {CodeBadValue, "/classes/define"},
		`{"name": "Finance", "classes": {"define": [""]}}`:                                     {CodeBadValue, "/classes/define"},
		`{"name": "Finance", "classes": {"define": 7}}`:                                        {CodeBadValue, "/classes/define"},
		`{"name": "Finance", "classes": {"define": "TODAY()"}}`:                                {CodeNotACondition, "/classes/define"},
		`{"name": "Finance", "classes": {"define": "amount > 0"}}`:                             {CodeBadFormula, "/classes/define"},
		`{"name": "Finance", "classes": {"define": "LOOKUP(Staff, id, id = USER()) <> \"\""}}`: {CodeBadFormula, "/classes/define"},
		`{"name": "Finance", "classes": {"define": ["a"], "read": ["a"]}}`:                     {CodeBadJSON, ""},
	} {
		if _, diags := ParseApp([]byte(wrong)); len(diags) != 1 || diags[0].Code != want.code || diags[0].Path != want.path {
			t.Errorf("%s: %v", wrong, diags)
		}
	}
}

const freeRatesTable = `{"name": "Rates", "columns": {"code": "text", "rate": "decimal(4)"}, "key": ["code"]}`

// freeEnv is a database with the app Finance, the table Rates and the
// class Posting.
func freeEnv(t *testing.T) Env {
	t.Helper()
	tbl, diags := DefineTable([]byte(freeRatesTable))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	posting, diags := Define([]byte(`{"name": "Posting",
 "variables": {"account": {"type": "text"}, "amount": {"type": "number"}, "page": {"type": "ref", "class": "Page"}},
 "states": {"initial": "posted", "list": ["posted"]}}`), nil)
	if diags.Refuses() {
		t.Fatal(diags)
	}
	return Env{
		Sources: formula.NewSourceSet(tbl.Source()),
		Classes: func(name string) (*Class, bool) { return posting, strings.EqualFold(name, "Posting") },
		Apps: func(name string) bool {
			return strings.EqualFold(name, "Finance") || strings.EqualFold(name, SystemApp)
		},
	}
}

// freePage is a free class with the parts given put into it: more
// variables, and more blocks after the states.
func freePage(head, variables, blocks string) string {
	return `{"name": "Page", ` + head + `
 "title": "\"Page of \" & owner",
 "variables": {
   "owner":   {"type": "text", "default": "IF(ACTINGFOR() <> \"\", ACTINGFOR(), USER())"},
   "account": {"type": "text", "default": "\"403\""},
   "limit":   {"type": "number"},
   "checked_by": {"formula": "USER()", "mode": "triggered", "on": ["transition:check"]},
   "total":   {"mode": "live", "formula": "LOOKUP(Posting, SUM(amount), account = THIS.account)"},
   "rate":    {"mode": "live", "formula": "LOOKUP(Rates, rate, code = \"EUR\")"},
   "lines":   {"mode": "live", "formula": "QUERY(Posting, {account, amount}, account = THIS.account, {account})"}` + variables + `
 },
 "states": {"initial": "kept", "list": ["kept", "checked"]},
 "transitions": [{"name": "check", "from": "kept", "to": "checked", "guard": "limit > 0"}],
 "access": {"read": "owner = USER() OR owner = ACTINGFOR()", "create": "INGROUP(\"controlling\")",
            "update": "owner = USER() OR owner = ACTINGFOR()", "delete": "owner = USER()"}` + blocks + `}`
}

const freeHead = `"app": "Finance", "free": true,`

func TestDefine_AFreeClass(t *testing.T) {
	env := freeEnv(t)
	cls, diags := DefineIn([]byte(freePage(freeHead, "", "")), env)
	if diags.Refuses() {
		t.Fatalf("a free class that asks: %v", diags)
	}
	if !cls.Free || cls.App != "Finance" {
		t.Errorf("the class says it is free: %+v", cls)
	}
	// It reads what its live variables read, as any class does: the
	// engine keeps what a class reads from being removed under it.
	if len(cls.Reads) != 1 || cls.Reads[0] != "Posting" || len(cls.Tables) != 1 || cls.Tables[0] != "Rates" {
		t.Errorf("what it reads: %v, %v", cls.Reads, cls.Tables)
	}
	// A pointer that lets go of what it names, a list of them, and one
	// in the lines of the document.
	if _, diags := DefineIn([]byte(freePage(freeHead, `,
   "about":  {"type": "ref", "class": "Posting", "on_delete": "empty"},
   "needed": {"type": "ref", "class": "Posting", "required": true, "on_delete": "cascade"},
   "many":   {"type": "array<ref>", "class": "Posting", "on_delete": "empty"},
   "notes":  {"type": "rows", "schema": {"what": "text", "of": {"type": "ref", "on_delete": "empty"}}}`, "")), env); diags.Refuses() {
		t.Fatalf("pointers that hold nothing: %v", diags)
	}
}

func TestDefine_WhatAFreeClassMayNotHold(t *testing.T) {
	env := freeEnv(t)
	for name, c := range map[string]struct {
		head, variables, blocks string
		code, path              string
	}{
		"no app":           {head: `"free": true,`, code: CodeMissing, path: "/app"},
		"the engine's app": {head: `"app": "System", "free": true,`, code: CodeNotAllowed, path: "/app"},
		"a rule": {head: freeHead, blocks: `,
 "rules": [{"on": "transition", "name": "check", "do": [{"action": "set", "values": {"limit": "0"}}]}]`, code: CodeNotAllowed, path: "/rules"},
		"design_of": {head: freeHead + ` "design_of": "account",`, code: CodeNotAllowed, path: "/design_of"},
		"a computed variable that looks in a table": {head: freeHead, variables: `,
   "kept_rate": {"formula": "LOOKUP(Rates, rate, code = \"EUR\")"}`, code: CodeNotAllowed, path: "/variables/kept_rate/formula"},
		"a triggered variable that looks at a class": {head: freeHead, variables: `,
   "kept_total": {"type": "number", "formula": "LOOKUP(Posting, SUM(amount), account = THIS.account)", "mode": "triggered", "on": ["refresh"]}`,
			code: CodeNotAllowed, path: "/variables/kept_total/formula"},
		"a triggered variable that looks at its own class": {head: freeHead, variables: `,
   "pages": {"type": "number", "formula": "LOOKUP(Page, COUNT(id), account = THIS.account)", "mode": "triggered", "on": ["refresh"]}`,
			code: CodeNotAllowed, path: "/variables/pages/formula"},
		"a list that is kept": {head: freeHead, variables: `,
   "kept_lines": {"type": "rows", "schema": {"account": "text", "amount": "number"},
                  "formula": "QUERY(Posting, {account, amount}, account = THIS.account, {account})", "mode": "triggered", "on": ["refresh"]}`,
			code: CodeNotAllowed, path: "/variables/kept_lines/formula"},
		"a default that looks in a table": {head: freeHead, variables: `,
   "first_rate": {"type": "decimal", "scale": 4, "default": "LOOKUP(Rates, rate, code = \"EUR\")"}`, code: CodeNotAllowed, path: "/variables/first_rate/default"},
		"a pointer that holds, by saying nothing": {head: freeHead, variables: `,
   "about": {"type": "ref", "class": "Posting"}`, code: CodeNotAllowed, path: "/variables/about/on_delete"},
		"a pointer that holds, in a word": {head: freeHead, variables: `,
   "about": {"type": "array<ref>", "class": "Posting", "on_delete": "block"}`, code: CodeNotAllowed, path: "/variables/about/on_delete"},
		"a pointer that holds, in the lines": {head: freeHead, variables: `,
   "notes": {"type": "rows", "schema": {"what": "text", "of": {"type": "ref"}}}`, code: CodeNotAllowed, path: "/variables/notes/schema"},
	} {
		_, diags := DefineIn([]byte(freePage(c.head, c.variables, c.blocks)), env)
		if !hasAt(diags, c.code, c.path) {
			t.Errorf("%s: want %s at %s, got %v", name, c.code, c.path, diags)
		}
		// The same class without the word is a designer's, and is taken:
		// what refuses it is that it is free.
		if c.path != "/app" && strings.Contains(c.head, `"free": true`) {
			plain := strings.Replace(c.head, ` "free": true,`, "", 1)
			if _, diags := DefineIn([]byte(freePage(plain, c.variables, c.blocks)), env); hasAt(diags, c.code, c.path) {
				t.Errorf("%s, in a designer's class: %v", name, diags)
			}
		}
	}

	// A guard, a line and a right that look outside the document.
	const page = `{"name": "Page", "app": "Finance", "free": true,
 "variables": {"owner": {"type": "text"}, "code": {"type": "text"}, "limit": {"type": "number"}},
 "states": {"initial": "kept", "list": ["kept", "checked"]},
 "transitions": [{"name": "check", "from": "kept", "to": "checked"GUARD}],
 "access": {"read": "owner = USER()", "create": "TRUE", "update": "UPDATE", "delete": "FALSE"TRANSITION}RIGHTS}`
	write := func(guard, update, transition, rights string) string {
		r := strings.NewReplacer("GUARD", guard, "UPDATE", update, "TRANSITION", transition, "RIGHTS", rights)
		return r.Replace(page)
	}
	const looks = `LOOKUP(Rates, COUNT(code), code = THIS.code) > 0`
	for name, c := range map[string]struct{ def, path string }{
		"a guard that looks at the documents that name this one": {
			write(`, "guard": "LOOKUP(Posting, COUNT(id), page = REF()) > 0"`, "TRUE", "", ""), "/transitions/0/guard"},
		"an update line that looks in a table": {write("", strings.ReplaceAll(looks, `"`, `\"`), "", ""), "/access/update"},
		"the line of a transition that looks in a table": {
			write("", "TRUE", `, "transition": {"check": "`+strings.ReplaceAll(looks, `"`, `\"`)+`"}`, ""), "/access/transition/check"},
		"a right to write that looks in a table": {
			write("", "TRUE", "", `, "rights": {"kept": {"limit": {"write": "`+strings.ReplaceAll(looks, `"`, `\"`)+`"}}}`), "/rights/kept/limit/write"},
	} {
		if _, diags := DefineIn([]byte(c.def), env); !hasAt(diags, CodeNotAllowed, c.path) {
			t.Errorf("%s: want not_allowed at %s, got %v", name, c.path, diags)
		}
		if _, diags := DefineIn([]byte(strings.Replace(c.def, ` "free": true,`, "", 1)), env); hasAt(diags, CodeNotAllowed, c.path) {
			t.Errorf("%s, in a designer's class: %v", name, diags)
		}
	}

	// A trigger on a table is refused beside the lookup it stands with.
	_, diags := DefineIn([]byte(freePage(freeHead, `,
   "kept_rate": {"type": "decimal", "scale": 4, "formula": "LOOKUP(Rates, rate, code = \"EUR\")", "mode": "triggered", "on": ["refresh", "table:Rates"]}`, "")), env)
	if !hasAt(diags, CodeNotAllowed, "/variables/kept_rate/on/1") || !hasAt(diags, CodeNotAllowed, "/variables/kept_rate/formula") {
		t.Errorf("a trigger on a table: %v", diags)
	}
}

// A stored definition is taken as it was written: it was checked when it
// was defined, and a database must open.
func TestDefine_AStoredFreeClassIsTakenAsWritten(t *testing.T) {
	env := freeEnv(t)
	env.Lenient = true
	cls, diags := DefineIn([]byte(freePage(freeHead, `,
   "kept_rate": {"formula": "LOOKUP(Rates, rate, code = \"EUR\")"}`, `,
 "rules": [{"on": "transition", "name": "check", "do": [{"action": "set", "values": {"limit": "0"}}]}]`)), env)
	if diags.Refuses() || !cls.Free {
		t.Fatalf("a stored free class: %v", diags)
	}
}

// hasAt says whether the findings hold one with the code at the path.
func hasAt(diags Diagnostics, code, path string) bool {
	for _, d := range diags {
		if d.Code == code && d.Path == path {
			return true
		}
	}
	return false
}
