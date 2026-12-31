package command

import (
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/store"
)

// requestClass writes its own makings and a save for its draft
// (ADR-0131): a request is kept as a draft or filed at once, and saved
// only while it is a draft.
const requestClass = `{
  "name": "Request",
  "title": "what",
  "variables": {
    "what":   {"type": "text", "required": true, "description": "What is asked for."},
    "amount": {"type": "int", "default": "0", "description": "What it costs."}
  },
  "states": {"list": ["draft", "filed", "done"], "final": ["done"],
             "descriptions": {"draft": "Being written.", "filed": "Waiting for an answer.", "done": "Answered."}},
  "transitions": [
    {"name": "keep_draft", "label": "Keep as a draft", "from": "start", "to": "draft", "description": "Makes the request as a draft."},
    {"name": "file", "label": "File", "from": ["start", "draft"], "to": "filed", "guard": "amount > 0", "description": "Makes the request, if it is new, and files it."},
    {"name": "save", "label": "Save", "from": "draft", "description": "Stores what was typed. The request stays a draft."},
    {"name": "answer", "from": "filed", "to": "done", "description": "Finance answers it."}
  ],
  "access": {
    "read": "TRUE", "update": "FALSE", "delete": "FALSE",
    "transition": {"keep_draft": "INGROUP(\"sales\")", "file": "INGROUP(\"sales\")", "save": "INGROUP(\"sales\")", "answer": "INGROUP(\"finance\")"}
  }
}`

// TestMakingAndSavingAsCommands sends what ADR-0131 adds to the command
// set: create and create_many take transition, the making; preview with
// no id answers the makings; transition takes a move that stays; and set
// takes the save the class writes.
func TestMakingAndSavingAsCommands(t *testing.T) {
	s := open(t)
	run(t, s, dan, "define_class", `{"definition": `+requestClass+`}`)

	// A create names the making it takes.
	e := refused(t, s, bob, "create", `{"class": "Request", "values": {"what": "a chair"}}`)
	if e.Code != store.CodeRequired || e.Path != "/transition" || !strings.Contains(e.Hint, "keep_draft, file") {
		t.Errorf("a create that names no making: %+v", e)
	}
	if e := refused(t, s, bob, "create", `{"class": "Request", "transition": "answer", "values": {"what": "a chair"}}`); e.Code != store.CodeUnknownTransition {
		t.Errorf("a create by a transition that makes nothing: %+v", e)
	}
	draft := run(t, s, bob, "create", `{"class": "Request", "id": "R-1", "transition": "keep_draft", "values": {"what": "a chair"}}`)
	if at(t, draft, "document.state") != "draft" || at(t, draft, "document.version") != float64(1) {
		t.Errorf("made by keep_draft: %v", draft)
	}
	filed := run(t, s, bob, "create", `{"class": "Request", "id": "R-2", "transition": "file", "values": {"what": "a desk", "amount": 900}}`)
	if at(t, filed, "document.state") != "filed" {
		t.Errorf("made by file: %v", filed)
	}
	if e := refused(t, s, bob, "create", `{"class": "Request", "transition": "file", "values": {"what": "nothing"}}`); e.Code != store.CodeGuardFalse {
		t.Errorf("a making its guard refuses: %+v", e)
	}
	if e := refused(t, s, ann, "create", `{"class": "Request", "transition": "keep_draft", "values": {"what": "a chair"}}`); e.Code != store.CodeForbidden || e.Path != "/access/transition/keep_draft" {
		t.Errorf("a making its line refuses: %+v", e)
	}
	many := run(t, s, bob, "create_many", `{"class": "Request", "transition": "keep_draft", "documents": [{"values": {"what": "a lamp"}}, {"values": {"what": "a rug"}}]}`)
	if docs := at(t, many, "documents").([]any); len(docs) != 2 || docs[0].(map[string]any)["state"] != "draft" {
		t.Errorf("a batch by keep_draft: %v", many)
	}
	if e := refused(t, s, bob, "create_many", `{"class": "Request", "documents": [{"values": {"what": "a lamp"}}]}`); e.Code != store.CodeRequired {
		t.Errorf("a batch that names no making: %+v", e)
	}

	// The event of a making says the making.
	events := at(t, run(t, s, bob, "events", `{"class": "Request", "id": "R-2"}`), "events").([]any)
	if first := events[0].(map[string]any); first["kind"] != "created" || first["name"] != "file" || first["to_state"] != "filed" {
		t.Errorf("the event of a making: %v", first)
	}

	// The preview of the class with no document answers its makings.
	p := run(t, s, bob, "preview", `{"class": "Request", "values": {"what": "a chair"}}`)
	makings := at(t, p, "preview.makings").([]any)
	keep, file := makings[0].(map[string]any), makings[1].(map[string]any)
	if len(makings) != 2 || keep["name"] != "keep_draft" || keep["to"] != "draft" || keep["enabled"] != true ||
		file["name"] != "file" || file["to"] != "filed" || file["enabled"] != false || file["code"] != store.CodeGuardFalse {
		t.Errorf("the makings of the preview: %v", makings)
	}
	if state, has := at(t, p, "preview.document").(map[string]any)["state"]; has {
		t.Errorf("the preview of the class before a making has the state %v", state)
	}
	p = run(t, s, bob, "preview", `{"class": "Request", "transition": "file", "values": {"what": "a chair", "amount": 5}}`)
	if at(t, p, "preview.document.state") != "filed" || len(at(t, p, "preview.makings").([]any)) != 2 {
		t.Errorf("the preview of a making by file: %v", p)
	}

	// The class's save, by its name and by set, in draft alone.
	saved := run(t, s, bob, "transition", `{"class": "Request", "id": "R-1", "transition": "save", "values": {"amount": 40}}`)
	if at(t, saved, "document.state") != "draft" || at(t, saved, "document.version") != float64(2) || at(t, saved, "document.values.amount") != "40" {
		t.Errorf("the save: %v", saved)
	}
	saved = run(t, s, bob, "set", `{"class": "Request", "id": "R-1", "values": {"amount": 50}}`)
	if at(t, saved, "document.version") != float64(3) || at(t, saved, "document.values.amount") != "50" {
		t.Errorf("a set that takes the save: %v", saved)
	}
	events = at(t, run(t, s, bob, "events", `{"class": "Request", "id": "R-1"}`), "events").([]any)
	if last := events[len(events)-1].(map[string]any); len(events) != 3 || last["kind"] != "set" || last["name"] != "save" || last["from_state"] != nil || last["to_state"] != nil {
		t.Errorf("the event of a save: %v", events)
	}
	if e := refused(t, s, bob, "set", `{"class": "Request", "id": "R-2", "values": {"amount": 50}}`); e.Code != store.CodeWrongState {
		t.Errorf("a set where the class has no save: %+v", e)
	}
	if e := refused(t, s, ann, "set", `{"class": "Request", "id": "R-1", "values": {"amount": 60}}`); e.Code != store.CodeForbidden || e.Path != "/access/transition/save" {
		t.Errorf("a set by one the line of the save refuses: %+v", e)
	}
	// The listing of the draft's transitions: file and save, the second
	// with no state it leads to.
	list := at(t, run(t, s, bob, "transitions", `{"class": "Request", "id": "R-1"}`), "transitions").([]any)
	if save := list[1].(map[string]any); len(list) != 2 || save["name"] != "save" || save["enabled"] != true {
		t.Errorf("the transitions of the draft: %v", list)
	} else if _, has := save["to"]; has {
		t.Errorf("a move that stays is listed with a to: %v", save)
	}
	// The flow lists the makings from start, and the save with no to.
	flow := at(t, run(t, s, bob, "flow", `{"class": "Request"}`), "flow.transitions").([]any)
	var lines []string
	for _, tr := range flow {
		m := tr.(map[string]any)
		to, _ := m["to"].(string)
		lines = append(lines, m["name"].(string)+" "+m["from"].(string)+">"+to)
	}
	if got := strings.Join(lines, "; "); got != "keep_draft start>draft; file start>filed; file draft>filed; save draft>; answer filed>done" {
		t.Errorf("the transitions of the flow: %s", got)
	}
	// A refused making is kept with the making it named.
	kept := at(t, run(t, s, olga, "refusals", `{"class": "Request"}`), "refusals").([]any)
	named := false
	for _, r := range kept {
		if m := r.(map[string]any); m["command"] == "create" && m["name"] == "file" && m["code"] == store.CodeGuardFalse {
			named = true
		}
	}
	if !named {
		t.Errorf("the log of refusals does not name the making that was refused: %v", kept)
	}
}
