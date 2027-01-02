package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The case of ADR-0151 for a Go program that calls the store itself, with
// a caller that talks to people outside the company: the calls that show
// the company's people or its work refuse it, and what it is answered of
// a document names nobody but itself and whoever it acts for. Zofia, a
// handler, is answered everything as before.
const outsideCase = `{
  "name": "Case", "label": "Case",
  "variables": {
    "customer": {"type": "text", "default": "ACTINGFOR()", "label": "Customer"},
    "about":    {"type": "text", "required": true, "label": "About"},
    "kettle":   {"type": "decimal(2)", "mode": "live", "formula": "LOOKUP(Stock, price, sku = \"P-1\")"},
    "handler":  {"type": "text", "mode": "live", "formula": "LOOKUP(SystemUsers, name, id = \"zofia\")"}
  },
  "states": {"initial": "open", "list": ["open", "seen", "done"], "final": ["done"]},
  "transitions": [
    {"name": "see", "from": "open", "to": "seen"},
    {"name": "finish", "from": ["open", "seen"], "to": "done"}
  ],
  "access": {
    "read":   "INGROUP(\"desk\") OR INGROUP(\"handlers\")",
    "create": "INGROUP(\"desk\") OR INGROUP(\"handlers\")",
    "update": "INGROUP(\"handlers\")",
    "delete": "FALSE",
    "transition": {"see": "INGROUP(\"desk\")", "finish": "INGROUP(\"handlers\")"}
  }
}`

func TestAnOutsideCallerIsShownNobody(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	tomasz := As(Principal{ID: "tomasz", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}})
	zofia := As(Principal{ID: "zofia", Kind: ActorPerson, Groups: []string{"handlers"}})
	desk := Principal{ID: "helpdesk", Kind: ActorAgent, Groups: []string{"desk"}, Outside: true}
	forJan := desk
	forJan.For = "C-1042"
	agent, agentForJan := As(desk), As(forJan)

	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err := s.CreateUser(ctx, User{ID: "tomasz", Kind: ActorPerson, Name: "Tomasz Lis", System: []string{GroupAdministrators, GroupDesigners}}, machine)
	must("Tomasz", err)
	for _, g := range []Group{{Name: "handlers", Label: "Handlers", Description: "They handle the cases."}, {Name: "desk", Label: "Desk"}} {
		_, err = s.CreateGroup(ctx, g, tomasz)
		must("the group "+g.Name, err)
	}
	_, err = s.CreateUser(ctx, User{ID: "zofia", Kind: ActorPerson, Name: "Zofia Wrobel", Email: "zofia@acme.example", Groups: []string{"handlers"}}, tomasz)
	must("Zofia", err)
	_, err = s.CreateUser(ctx, User{ID: "helpdesk", Kind: ActorAgent, Groups: []string{"desk"}, Outside: true}, tomasz)
	must("the agent", err)
	_, err = s.CreateKey(ctx, "helpdesk", "phone line", "", tomasz)
	must("the agent's key", err)
	_, err = s.DefineTable(ctx, []byte(`{"name": "Stock", "columns": {"sku": "text", "price": "decimal(2)"}, "key": ["sku"],
	  "access": {"read": "TRUE", "write": "INGROUP(\"handlers\")"}}`), tomasz)
	must("the table", err)
	_, err = s.ImportRows(ctx, "Stock", []Values{{"sku": "P-1", "price": "10.00"}}, zofia)
	must("the rows", err)
	_, err = s.ImportRows(ctx, "Stock", []Values{{"sku": "P-1", "price": "12.00"}}, zofia)
	must("the rows again", err)
	_, err = s.DefineClass(ctx, []byte(outsideCase), tomasz)
	must("the class", err)
	_, err = s.Create(ctx, model.SubstitutionClass, Values{"by": "helpdesk", "for": "C-1042", "until": "2027-01-01 13:00:00",
		"classes": []any{"Case"}, "reason": "The caller gave the code sent to the phone number on record."}, tomasz)
	must("the substitution", err)

	// Zofia's case: she files it, changes it and notes something on it.
	_, err = s.Create(ctx, "Case", Values{"about": "The kettle came late.", "customer": "C-1042"}, WithID("Z-1"), zofia)
	must("Zofia files", err)
	_, err = s.Set(ctx, "Case", "Z-1", Values{"about": "The kettle came three days late."}, Key("zofia-change-1"), zofia)
	must("Zofia changes", err)
	_, err = s.Comment(ctx, "Case", "Z-1", "The carrier lost it once before.", zofia)
	must("Zofia notes", err)
	// The agent's own, filed for Jan.
	own, err := s.Create(ctx, "Case", Values{"about": "The lid is loose."}, WithID("A-1"), agentForJan)
	must("the agent files", err)
	if own.CreatedBy != "helpdesk" || own.UpdatedBy != "helpdesk" {
		t.Errorf("the agent is not told it made its own case: %+v", own)
	}

	// What shows people, or how the work runs, refuses the agent.
	closed := func(what string, err error) {
		t.Helper()
		if e := refusedWith(t, what+" to the agent", err, CodeForbidden); e.Message != OutsideClosed || e.Hint != "" || e.Path != "" {
			t.Errorf("%s refuses the agent with %+v", what, e)
		}
	}
	_, err = s.Users(ctx, UserFilter{}, agent)
	closed("Users", err)
	_, err = s.GetUser(ctx, "zofia", agent)
	closed("GetUser of another", err)
	_, err = s.UserChanges(ctx, "helpdesk", agent)
	closed("UserChanges", err)
	_, err = s.Keys(ctx, "", agent)
	closed("Keys", err)
	_, err = s.Groups(ctx, agent)
	closed("Groups", err)
	_, err = s.GetGroup(ctx, "handlers", agent)
	closed("GetGroup", err)
	_, err = s.Comments(ctx, "Case", "Z-1", agent)
	closed("Comments", err)
	_, err = s.Comment(ctx, "Case", "Z-1", "A word.", agent)
	closed("Comment", err)
	_, err = s.CommentWith(ctx, "Case", "Z-1", "", CommentAsk{Variable: "about", Words: "late"}, agent)
	closed("CommentWith", err)
	_, err = s.Resolve(ctx, "Case", "Z-1", "x", "", agent)
	closed("Resolve", err)
	_, err = s.Reject(ctx, "Case", "Z-1", "x", "", agent)
	closed("Reject", err)
	_, err = s.Accept(ctx, "Case", "Z-1", "x", "", agent)
	closed("Accept", err)
	_, err = s.Lineage(ctx, "Case", "Z-1", "kettle", LineageAsk{}, agent)
	closed("Lineage", err)
	_, err = s.GuardLineage(ctx, "Case", "Z-1", LineageAsk{}, agent)
	closed("GuardLineage", err)
	_, err = s.Flow(ctx, "Case", FlowPeriod{}, agent)
	closed("Flow", err)
	_, err = s.FlowDocuments(ctx, "Case", FlowPeriod{}, DocumentsAsk{Created: true}, agent)
	closed("FlowDocuments", err)
	_, err = s.Throughput(ctx, "Case", ThroughputAsk{}, agent)
	closed("Throughput", err)
	_, err = s.ThroughputDocuments(ctx, "Case", ThroughputAsk{}, DocumentsAsk{Made: "2027-01-01"}, agent)
	closed("ThroughputDocuments", err)
	_, err = s.Paths(ctx, "Case", PathsAsk{}, agent)
	closed("Paths", err)
	_, err = s.PathsDocuments(ctx, "Case", PathsAsk{}, DocumentsAsk{Path: []string{"open"}}, agent)
	closed("PathsDocuments", err)
	_, err = s.Due(ctx, "Case", agent)
	closed("Due", err)
	_, err = s.RowHistory(ctx, "Stock", Values{"sku": "P-1"}, RowHistoryAsk{}, agent)
	closed("RowHistory", err)
	for _, table := range []string{model.SystemUsers, model.SystemGroups} {
		_, err = s.TableRows(ctx, table, agent)
		closed("the rows of "+table, err)
	}
	// A live value that reads the users for its reader is refused as the
	// rows are; one that reads a table of the company's own is answered.
	_, err = s.Live(ctx, "Case", "Z-1", "handler", agent)
	closed("a live value over SystemUsers", err)
	if v, err := s.Live(ctx, "Case", "Z-1", "kettle", agent); err != nil || v == nil {
		t.Errorf("a live value over a table the agent may read: %+v, %v", v, err)
	}
	if v, err := s.Live(ctx, "Case", "Z-1", "handler", zofia); err != nil || v.Value != "Zofia Wrobel" {
		t.Errorf("Zofia reads the live value over SystemUsers as %+v, %v", v, err)
	}

	// What stays open to it: itself, the other system tables, the rows
	// of a table.
	if me, err := s.GetUser(ctx, "helpdesk", agent); err != nil || me.ID != "helpdesk" {
		t.Errorf("the agent reads itself as %+v, %v", me, err)
	}
	for _, table := range []string{model.SystemApps, model.SystemClasses, "Stock"} {
		if _, err := s.TableRows(ctx, table, agent); err != nil {
			t.Errorf("the rows of %s to the agent: %v", table, err)
		}
	}

	// A document names nobody but the agent and whoever it acts for.
	nobody := func(what string, d *Document) {
		t.Helper()
		if d.CreatedBy != "" || d.UpdatedBy != "" || d.StateEnteredBy != "" {
			t.Errorf("%s names %q, %q and %q to the agent", what, d.CreatedBy, d.UpdatedBy, d.StateEnteredBy)
		}
	}
	got, err := s.Get(ctx, "Case", "Z-1", agent)
	must("Get", err)
	nobody("Get", got)
	if mine, err := s.Get(ctx, "Case", "A-1", agent); err != nil || mine.CreatedBy != "helpdesk" || mine.UpdatedBy != "helpdesk" {
		t.Errorf("the agent's own case, read by it: %+v, %v", mine, err)
	}
	found, err := s.Query(ctx, Filter{Class: "Case", Where: `ID() = "Z-1"`}, agent)
	must("Query", err)
	if len(found) != 1 {
		t.Fatalf("Query answers %d cases", len(found))
	}
	nobody("Query", found[0])
	every, err := s.Query(ctx, Filter{Class: model.SystemDocuments}, agent)
	must("Query over every class", err)
	for _, d := range every {
		if d.ID == "Z-1" {
			nobody("the list over every class", d)
		}
	}
	moved, err := s.Transition(ctx, "Case", "Z-1", "see", nil, Key("desk-see-1"), agent)
	must("the agent's transition", err)
	if moved.CreatedBy != "" || moved.UpdatedBy != "helpdesk" || moved.StateEnteredBy != "helpdesk" {
		t.Errorf("the answer of the agent's own transition names %q, %q, %q", moved.CreatedBy, moved.UpdatedBy, moved.StateEnteredBy)
	}
	pv, err := s.Preview(ctx, "Case", "A-1", nil, "see", agent)
	must("Preview", err)
	if pv.Document == nil || pv.Document.CreatedBy != "helpdesk" {
		t.Errorf("a preview of the agent's own case: %+v", pv.Document)
	}
	versions, err := s.History(ctx, "Case", "Z-1", agent)
	must("History", err)
	if len(versions) != 3 || versions[0].ActorID != "" || versions[1].ActorID != "" || versions[2].ActorID != "helpdesk" || versions[0].CreatedBy != "" {
		t.Errorf("the history names to the agent: %+v", versions)
	}
	first, err := s.Version(ctx, "Case", "Z-1", 1, agent)
	must("Version", err)
	nobody("Version", &first.Document)
	if first.ActorID != "" {
		t.Errorf("a version names %q to the agent", first.ActorID)
	}
	waits, err := s.Waiting(ctx, WaitingAsk{}, agent)
	must("Waiting", err)
	if len(waits.Documents) != 1 || waits.Documents[0].ID != "A-1" || waits.Documents[0].CreatedBy != "helpdesk" {
		t.Errorf("what waits for the agent: %+v", waits.Documents)
	}

	// The events: who did it is left out, what they were stays, and the
	// comment is not told of. Its own are its own, with whom it acted for
	// while it acts for them.
	events, err := s.Events(ctx, "Case", "Z-1", agent)
	must("Events", err)
	if len(events) != 3 {
		t.Fatalf("the agent is told of %d events of Zofia's case, want created, set and its own transition", len(events))
	}
	for _, ev := range events[:2] {
		if ev.Kind == EventCommented || ev.ActorID != "" || ev.ActorFor != "" || ev.ActorKind != ActorPerson {
			t.Errorf("an event of Zofia's, to the agent: %+v", ev)
		}
	}
	// The key of a command is its sender's: Zofia's is left out, and the
	// agent reads its own.
	if events[1].CommandKey != "" || events[2].ActorID != "helpdesk" || events[2].CommandKey != "desk-see-1" {
		t.Errorf("the keys of the commands, to the agent: %+v and %+v", events[1], events[2])
	}
	mine, err := s.Events(ctx, "Case", "A-1", agentForJan)
	must("Events of its own", err)
	if len(mine) != 1 || mine[0].ActorID != "helpdesk" || mine[0].ActorFor != "C-1042" {
		t.Errorf("the agent's own event, read for Jan: %+v", mine)
	}
	if alone, err := s.Events(ctx, "Case", "A-1", agent); err != nil || len(alone) != 1 || alone[0].ActorID != "helpdesk" || alone[0].ActorFor != "" {
		t.Errorf("the agent's own event, read for nobody: %+v, %v", alone, err)
	}

	// The stream and the wait tell it the same.
	stream, err := s.Subscribe(ctx, ChangeFilter{Classes: []string{"Case"}, After: LogStart}, agent)
	must("Subscribe", err)
	defer stream.Close()
	// Four events: two of Zofia's, its own case and its own transition,
	// each given all the time a slow machine needs; then none, since the
	// comment is not told.
	for heard := 0; heard < 5; heard++ {
		limit := time.Minute
		if heard == 4 {
			limit = 300 * time.Millisecond
		}
		wait, cancel := context.WithTimeout(ctx, limit)
		ev, err := stream.Next(wait)
		cancel()
		if heard == 4 {
			if err == nil {
				t.Errorf("the stream told the agent of a fifth event: %+v", ev)
			}
			break
		}
		if err != nil {
			t.Fatalf("the stream told the agent of %d events, want 4: %v", heard, err)
		}
		if ev.Kind == EventCommented || (ev.ActorID != "" && ev.ActorID != "helpdesk") || ev.ActorFor != "" || ev.ActorKind == "" {
			t.Errorf("the stream tells the agent %+v", ev)
		}
	}
	waited, err := s.WaitForChanges(ctx, ChangeFilter{Classes: []string{"Case"}, After: LogStart}, Wait{}, agent)
	must("WaitForChanges", err)
	if len(waited.Events) != 4 {
		t.Errorf("the wait told the agent of %d events, want 4", len(waited.Events))
	}
	for _, ev := range waited.Events {
		if ev.Kind == EventCommented || (ev.ActorID != "" && ev.ActorID != "helpdesk") {
			t.Errorf("the wait tells the agent %+v", ev)
		}
	}

	// Zofia is answered as before.
	whole, err := s.Get(ctx, "Case", "Z-1", zofia)
	must("Zofia's Get", err)
	if whole.CreatedBy != "zofia" || whole.UpdatedBy != "helpdesk" {
		t.Errorf("Zofia reads %+v", whole)
	}
	all, err := s.Events(ctx, "Case", "Z-1", zofia)
	must("Zofia's Events", err)
	if len(all) != 4 || all[0].ActorID != "zofia" || all[1].CommandKey != "zofia-change-1" || all[2].Kind != EventCommented {
		t.Errorf("Zofia reads the events %+v", all)
	}
	if users, err := s.Users(ctx, UserFilter{}, zofia); err != nil || len(users) != 3 {
		t.Errorf("Zofia lists %d users, %v", len(users), err)
	}
	if notes, err := s.Comments(ctx, "Case", "Z-1", zofia); err != nil || len(notes) != 1 {
		t.Errorf("Zofia reads %d comments, %v", len(notes), err)
	}
	if rows, err := s.TableRows(ctx, model.SystemUsers, zofia); err != nil || len(rows) != 3 {
		t.Errorf("Zofia reads %d rows of SystemUsers, %v", len(rows), err)
	}
}
