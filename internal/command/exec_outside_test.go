package command

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/store"
)

// The commands of a user that talks to people outside the company
// (ADR-0127), command by command: Olga marks the phone agent, which is
// answered plainly, reads classes and tables without their lines, reads
// no action and no inlet, and is told so by whoami; the desk agent hears
// everything as before.
func TestTheCommandsOfAnOutsideCaller(t *testing.T) {
	o := store.Options{Users: true, Now: func() time.Time { return clock }}
	s, err := store.Open(filepath.Join(t.TempDir(), "outside.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	machine := store.Principal{System: []string{store.GroupAdministrators}}
	run(t, s, machine, "create_user", `{"id": "olga", "kind": "person", "system_groups": ["administrators", "designers"]}`)
	olga := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators, store.GroupDesigners}}

	made := run(t, s, olga, "create_user", `{"id": "phone-agent", "kind": "agent", "groups": ["service_desk"], "outside": true}`)["user"].(map[string]any)
	if made["outside"] != true {
		t.Fatalf("create_user answers %v", made)
	}
	run(t, s, olga, "create_user", `{"id": "desk-agent", "kind": "agent", "groups": ["service_desk"]}`)
	if e := refused(t, s, olga, "set_user", `{"id": "olga", "outside": true}`); e.Code != store.CodeBadValue || e.Path != "/outside" {
		t.Errorf("an outside administrator: %+v", e)
	}
	if u := run(t, s, olga, "get_user", `{"id": "phone-agent"}`)["user"].(map[string]any); u["outside"] != true {
		t.Errorf("get_user answers %v", u)
	}
	phone := store.Principal{ID: "phone-agent", Kind: store.ActorAgent, Groups: []string{"service_desk"}, Outside: true}
	desk := store.Principal{ID: "desk-agent", Kind: store.ActorAgent, Groups: []string{"service_desk"}}

	run(t, s, olga, "define_class", `{"definition": {"name": "Complaint", "label": "Complaint",
	  "variables": {"customer": {"type": "text", "label": "Customer", "required": true}, "resolution": {"type": "text", "label": "Resolution"}},
	  "states": {"initial": "received", "list": ["received", "escalated", "closed"], "final": ["closed"],
	             "labels": {"received": "Received", "escalated": "Escalated", "closed": "Closed"}},
	  "transitions": [{"name": "escalate", "from": "received", "to": "escalated", "label": "Escalate"},
	                  {"name": "resolve", "from": "escalated", "to": "closed", "label": "Resolve", "description": "The senior handler closes it."}],
	  "access": {"read": "INGROUP(\"everyone\")", "create": "INGROUP(\"service_desk\")", "update": "INGROUP(\"service_desk\")", "delete": "FALSE",
	             "transition": {"escalate": "INGROUP(\"service_desk\")", "resolve": "INGROUP(\"managers\")"}}}}`)
	run(t, s, olga, "define_table", `{"definition": {"name": "Rates", "columns": {"currency": "text", "rate": "number"}, "key": ["currency"],
	  "access": {"read": "TRUE", "write": "INGROUP(\"finance\")"}}}`)

	// A refusal of the lines, through the command set.
	run(t, s, phone, "create", `{"class": "Complaint", "id": "C-1", "values": {"customer": "Jan Nowak"}}`)
	run(t, s, phone, "transition", `{"class": "Complaint", "id": "C-1", "transition": "escalate"}`)
	e := refused(t, s, phone, "transition", `{"class": "Complaint", "id": "C-1", "transition": "resolve"}`)
	if e.Code != store.CodeForbidden || e.Hint != "" || e.Path != "" ||
		e.Message != "Resolve is not open to this caller while the Complaint is Escalated. The senior handler closes it." {
		t.Errorf("the phone agent is answered %+v", e)
	}
	if e := refused(t, s, desk, "transition", `{"class": "Complaint", "id": "C-1", "transition": "resolve"}`); e.Hint == "" || e.Path == "" {
		t.Errorf("the desk agent is answered %+v", e)
	}

	// The net: a forbidden of no class keeps its code and loses the rest.
	if e := refused(t, s, phone, "create_user", `{"id": "x", "kind": "agent"}`); e.Code != store.CodeForbidden || e.Hint != "" || e.Path != "" {
		t.Errorf("an administrator's command to the phone agent: %+v", e)
	}

	// A class and a table without their lines.
	class := run(t, s, phone, "get_class", `{"name": "Complaint"}`)["class"].(map[string]any)
	text := strings.Join(strings.Fields(strings.ReplaceAll(toJSON(t, class), "\n", " ")), " ")
	for _, gone := range []string{"access", "INGROUP", "defined", "design"} {
		if strings.Contains(text, gone) {
			t.Errorf("get_class answers the phone agent %q: %s", gone, text)
		}
	}
	if at(t, class, "definition.transitions").([]any)[1].(map[string]any)["description"] != "The senior handler closes it." {
		t.Errorf("get_class answers the phone agent %s", text)
	}
	if inside := toJSON(t, run(t, s, desk, "get_class", `{"name": "Complaint"}`)); !strings.Contains(inside, "INGROUP") {
		t.Errorf("get_class lost the lines for the desk agent: %s", inside)
	}
	table := toJSON(t, run(t, s, phone, "get_table", `{"name": "Rates"}`))
	if strings.Contains(table, "INGROUP") || strings.Contains(table, "access") || !strings.Contains(table, "currency") {
		t.Errorf("get_table answers the phone agent %s", table)
	}
	versions := toJSON(t, run(t, s, phone, "definitions", `{"what": "class", "name": "Complaint"}`))
	if strings.Contains(versions, "olga") || !strings.Contains(versions, `"version":1`) {
		t.Errorf("definitions answers the phone agent %s", versions)
	}

	// No action and no inlet.
	for _, c := range []struct{ name, object string }{
		{"list_actions", `{}`}, {"get_action", `{"name": "mail"}`}, {"list_inlets", `{}`}, {"get_inlet", `{"name": "bank.paid"}`},
		{"definitions", `{"what": "action", "name": "mail"}`}, {"definitions", `{"what": "inlet", "name": "bank.paid"}`},
	} {
		if e := refused(t, s, phone, c.name, c.object); e.Code != store.CodeForbidden {
			t.Errorf("%s to the phone agent: %+v", c.name, e)
		}
	}
	run(t, s, desk, "list_actions", `{}`)

	// whoami says it.
	me := run(t, s, phone, "whoami", `{}`)
	if me["outside"] != OutsideMeaning || at(t, me, "user.outside") != true {
		t.Errorf("whoami answers the phone agent %v", me)
	}
	if me := run(t, s, desk, "whoami", `{}`); me["outside"] != nil {
		t.Errorf("whoami answers the desk agent %v", me)
	}

	// Taken away again.
	if u := run(t, s, olga, "set_user", `{"id": "phone-agent", "outside": false}`)["user"].(map[string]any); u["outside"] != nil {
		t.Errorf("set_user answers %v", u)
	}
}

// toJSON writes an answer as text, for a test that looks for words.
func toJSON(t testing.TB, v any) string {
	t.Helper()
	text, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
