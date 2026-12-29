package model

import "testing"

// A class says whose design its documents are part of by the name of a
// variable that holds an app (ADR-0137).
func TestDesignOf(t *testing.T) {
	class := func(designOf, variables string) string {
		return `{"name": "Screen", "design_of": "` + designOf + `", "variables": {` + variables + `}}`
	}
	for _, tc := range []struct{ name, src string }{
		{"a text", class("app", `"app": {"type": "text"}`)},
		{"a definition", class("app", `"app": {"type": "definition"}`)},
		{"in another case", class("APP", `"app": {"type": "text"}`)},
		{"computed and stored", class("app", `"heading": {"type": "text"}, "app": {"type": "text", "formula": "\"Expenses\""}`)},
	} {
		cls, diags := Define([]byte(tc.src), nil)
		if diags.Err() != nil {
			t.Errorf("%s: %v", tc.name, diags.Err())
			continue
		}
		if cls.DesignOf == nil || cls.DesignOf.Name != "app" {
			t.Errorf("%s: design_of is %v", tc.name, cls.DesignOf)
		}
	}
	for _, tc := range []struct{ name, src, code string }{
		{"no such variable", class("of", `"app": {"type": "text"}`), CodeUnknownVariable},
		{"a live variable", class("app", `"app": {"type": "text", "formula": "\"Expenses\"", "mode": "live"}`), CodeNotAllowed},
		{"a number", class("app", `"app": {"type": "int"}`), CodeBadValue},
	} {
		_, diags := Define([]byte(tc.src), nil)
		found := false
		for _, d := range diags {
			found = found || d.Code == tc.code && d.Path == "/design_of" && d.Hint == DesignOfForm
		}
		if !found {
			t.Errorf("%s: want %s at /design_of, got:\n%s", tc.name, tc.code, diags.Error())
		}
	}
	cls, diags := Define([]byte(`{"name": "Note", "variables": {"app": {"type": "text"}}}`), nil)
	if diags.Err() != nil {
		t.Fatal(diags.Err())
	}
	if cls.DesignOf != nil {
		t.Errorf("a class that says nothing is part of the design of %s", cls.DesignOf.Name)
	}
}

// Saying that the rows of a table go into a sandbox changes nothing of
// what the table holds, and no more than that.
func TestSandboxRows(t *testing.T) {
	const plain = `{"name": "CostCenters", "columns": {"code": "text", "name": "text"}, "key": ["code"]}`
	const along = `{"name": "CostCenters", "columns": {"code": "text", "name": "text"}, "key": ["code"], "sandbox_rows": true}`
	a, diags := DefineTable([]byte(plain))
	if diags.Err() != nil {
		t.Fatal(diags.Err())
	}
	b, diags := DefineTable([]byte(along))
	if diags.Err() != nil {
		t.Fatal(diags.Err())
	}
	if a.SandboxRows || !b.SandboxRows {
		t.Errorf("the rows go along: %v without the word, %v with it", a.SandboxRows, b.SandboxRows)
	}
	if !OnlyTheApp(a.Def, b.Def) {
		t.Error("the word alone is told as a change of the table")
	}
}
