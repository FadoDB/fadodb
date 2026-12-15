package model

import "testing"

// A rule's otherwise (ADR-0125) is compiled as its do is: its actions
// follow the ones of do in the rule, are counted from zero within their
// own list, and say their side in their place.
func TestRules_Otherwise(t *testing.T) {
	cls, diags := Define([]byte(flow(`
	  {"on": "transition", "name": "hold", "if": "a > 0",
	   "do":        [{"action": "set", "values": {"note": "\"held\""}}, {"action": "emit", "event": "ticket.held"}],
	   "otherwise": [{"action": "reset", "variables": ["note"]}, {"action": "http.call", "args": {"url": "note"}}]},
	  {"on": "transition", "name": "hold", "do": [{"action": "emit", "event": "ticket.moved"}]}`)), nil)
	if len(diags) > 0 {
		t.Fatal(diags.Error())
	}
	r := cls.Rules[0]
	if r.If == nil || r.Do != 2 || len(r.Actions) != 4 {
		t.Fatalf("a rule with both sides: do %d of %d actions", r.Do, len(r.Actions))
	}
	for i, want := range []struct {
		name, path string
		otherwise  bool
	}{
		{ActionSet, "/rules/0/do/0", false},
		{ActionEmit, "/rules/0/do/1", false},
		{ActionReset, "/rules/0/otherwise/0", true},
		{ActionHTTPCall, "/rules/0/otherwise/1", true},
	} {
		if a := r.Actions[i]; a.Name != want.name || a.Path() != want.path || a.Otherwise != want.otherwise || a.Rule != r {
			t.Errorf("action %d: %s at %s, otherwise %v; want %s at %s, otherwise %v", i, a.Name, a.Path(), a.Otherwise, want.name, want.path, want.otherwise)
		}
	}
	// A rule without the word is as it was: every action is of do.
	if r := cls.Rules[1]; r.Do != 1 || len(r.Actions) != 1 || r.Actions[0].Otherwise || r.Actions[0].Path() != "/rules/1/do/0" {
		t.Errorf("a rule without otherwise: do %d of %d actions", r.Do, len(r.Actions))
	}
}

// Otherwise stands beside a condition and says at least one action; each
// of its actions is checked as one of do is, and named at its own place.
func TestRules_OtherwiseDiagnostics(t *testing.T) {
	set := `{"action": "set", "values": {"note": "\"x\""}}`
	onHold := func(rest string) string {
		return flow(`{"on": "transition", "name": "hold", ` + rest + `}`)
	}
	for _, tc := range []struct{ name, src, code, path string }{
		{"otherwise with no condition", onHold(`"do": [` + set + `], "otherwise": [` + set + `]`), CodeMissing, "/rules/0/if"},
		{"otherwise with a condition of spaces", onHold(`"if": "  ", "do": [` + set + `], "otherwise": [` + set + `]`), CodeMissing, "/rules/0/if"},
		{"otherwise with no action", onHold(`"if": "a > 0", "do": [` + set + `], "otherwise": []`), CodeMissing, "/rules/0/otherwise"},
		{"otherwise in the place of do", onHold(`"if": "a > 0", "otherwise": [` + set + `]`), CodeMissing, "/rules/0/do"},
		{"otherwise that is no list", onHold(`"if": "a > 0", "do": [` + set + `], "otherwise": ` + set), CodeBadJSON, ""},
		{"an unknown variable under otherwise", onHold(`"if": "a > 0", "do": [` + set + `], "otherwise": [{"action": "set", "values": {"z": "1"}}]`), CodeUnknownVariable, "/rules/0/otherwise/0/values/z"},
		{"a misspelt property under otherwise", onHold(`"if": "a > 0", "do": [` + set + `], "otherwise": [` + set + `, {"action": "emit", "name": "held"}]`), CodeBadJSON, "/rules/0/otherwise/1"},
		{"a formula under otherwise that does not bind", onHold(`"if": "a > 0", "do": [` + set + `], "otherwise": [{"action": "set", "values": {"a": "missing + 1"}}]`), CodeBadFormula, "/rules/0/otherwise/0/values/a"},
		// A frozen document computes nothing (ADR-0043, item 8), on either side.
		{"set under otherwise on the exit of a terminal state", flow(`{"on": "exit", "state": "done", "if": "a > 0", "do": [{"action": "emit", "event": "left"}], "otherwise": [` + set + `]}`), CodeNotAllowed, "/rules/0/otherwise/0"},
	} {
		expectDiag(t, tc.name, tc.src, tc.code, tc.path)
	}
	// The word left out, or null, says no otherwise.
	for name, rest := range map[string]string{
		"left out": `"if": "a > 0", "do": [` + set + `]`,
		"null":     `"if": "a > 0", "do": [` + set + `], "otherwise": null`,
	} {
		cls, diags := Define([]byte(onHold(rest)), nil)
		if len(diags) > 0 {
			t.Errorf("otherwise %s: %s", name, diags.Error())
			continue
		}
		if r := cls.Rules[0]; r.Do != 1 || len(r.Actions) != 1 {
			t.Errorf("otherwise %s: do %d of %d actions", name, r.Do, len(r.Actions))
		}
	}
}
