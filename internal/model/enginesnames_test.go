package model

import "testing"

// A name that begins fado_ is the engine's in SQL, whatever the case of
// its letters, and a view under such a name is read under a second
// name (ADR-0152).
func TestEnginesNames(t *testing.T) {
	for name, engines := range map[string]bool{
		"fado_usage": true, "FADO_usage": true, "Fado_X": true, "fado_": true,
		"fado": false, "Fado": false, "fadoX": false, "afado_x": false, "Invoice": false, "": false,
	} {
		if got := EnginesName(name); got != engines {
			t.Errorf("EnginesName(%q) = %v", name, got)
		}
	}
	for name, view := range map[string]string{
		"Invoice": "Invoice", "Invoice_history": "Invoice_history", "fado": "fado", "Fado": "Fado",
		"fado_usage": "fado_usage$", "Fado_history": "Fado_history$", "FADO_usage_counts": "FADO_usage_counts$",
	} {
		if got := ViewName(name); got != view {
			t.Errorf("ViewName(%q) = %q, and it is to be %q", name, got, view)
		}
		// A second name is not moved again.
		if got := ViewName(view); view != name && got != view+SecondNameMark {
			t.Errorf("ViewName(%q) = %q", view, got)
		}
	}
	// No name a definition gives holds the mark of a second name.
	if identReason("fado_usage"+SecondNameMark) == "" {
		t.Errorf("a name with %s in it is to be no name of a definition", SecondNameMark)
	}
}

// A new class under the engine's beginning is refused, and so is one
// named fado, each of whose views would begin so. A class the database
// holds under such a name, and a stored one, are compiled as any class.
func TestAClassUnderTheEnginesBeginning(t *testing.T) {
	class := func(name string) []byte {
		return []byte(`{"name": "` + name + `", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
			"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`)
	}
	reserved := func(diags Diagnostics) bool {
		for _, d := range diags {
			if d.Code == CodeReservedName && d.Path == "/name" {
				return true
			}
		}
		return false
	}
	for _, name := range []string{"fado_usage", "FADO_Usage", "fado_users", "fado", "Fado", "FADO"} {
		if _, diags := DefineIn(class(name), Env{}); !reserved(diags) {
			t.Errorf("a new class %s is to be refused with reserved_name at /name: %v", name, diags)
		}
		held := Env{Held: func(string) bool { return true }}
		if cls, diags := DefineIn(class(name), held); cls == nil || reserved(diags) {
			t.Errorf("the next version of a class %s the database holds is to be taken: %v", name, diags)
		}
		if cls, diags := DefineIn(class(name), Env{Lenient: true}); cls == nil || reserved(diags) {
			t.Errorf("a stored class %s is to compile: %v", name, diags)
		}
		if _, diags := DefineIn(class(name), Env{Held: func(string) bool { return false }}); !reserved(diags) {
			t.Errorf("a class %s the database does not hold is to be refused: %v", name, diags)
		}
	}
	for _, name := range []string{"Fados", "fadoX", "Afado_x", "Invoice"} {
		if _, diags := DefineIn(class(name), Env{}); reserved(diags) {
			t.Errorf("a class %s does not begin as the engine's names do: %v", name, diags)
		}
	}
	// The tables the engine had before the rule keep their names from a
	// class, held or not: no database holds a class under one.
	for _, name := range []string{"events", "outbox", "classes", "metadata", "apps"} {
		if _, diags := DefineIn(class(name), Env{Lenient: true, Held: func(string) bool { return true }}); !reserved(diags) {
			t.Errorf("a class %s is to be refused: %v", name, diags)
		}
	}
}
