package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// An expense nobody approves who filed it (ADR-0137, item 23): to try it
// takes two people.
const acmeTrip = `{"name": "Trip", "title": "where", "variables": {"where": {"type": "text"}, "seen_as": {"type": "text"}},
 "states": {"initial": "filed", "list": ["filed", "approved"], "final": ["approved"]},
 "transitions": [{"name": "approve", "from": "filed", "to": "approved"}],
 "rules": [{"on": "transition", "name": "approve", "do": [{"action": "set", "values": {"seen_as": "USER() & \"/\" & USERKIND() & \"/\" & ACTINGFOR()"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"approve": "AND(INGROUP(\"managers\"), CREATEDBY() <> USER())"}}}`

// Dan's agent files a trip in the sandbox and approves it as Test Ann,
// who was made there. The step is Test Ann's, with her groups; and the
// log says who played her.
func TestAStepPlayedAsATestPerson(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 1)
	if _, err := s.MakeSandbox(ctx, DefaultSandbox, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	box, side := k.side(DefaultSandbox)
	if _, err := box.DefineClass(ctx, []byte(acmeTrip), As(sbDan)); err != nil {
		t.Fatal(err)
	}
	off := true
	for _, u := range []User{
		{ID: "test-ann", Kind: ActorPerson, Name: "Test Ann", Groups: []string{"managers"}},
		{ID: "test-bob", Kind: ActorPerson},
		{ID: "test-out", Kind: ActorPerson},
		{ID: "test-bank", Kind: ActorService},
		{ID: "test-robot", Kind: ActorAgent},
	} {
		if _, err := box.CreateUser(ctx, u, As(sbOlga)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := box.SetUser(ctx, "test-out", UserEdit{Disabled: &off}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	calls := func() Principal {
		t.Helper()
		p, err := side.Caller(ctx, SandboxCaller{ID: "dan~agent", Name: "The agent for Dan", For: "dan"})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	agent := calls()
	if !agent.HandedOn() {
		t.Error("a command of the server's is not known for one")
	}
	doc, err := box.Create(ctx, "Trip", Values{"where": "Lisbon"}, As(agent))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := box.Transition(ctx, "Trip", doc.ID, "approve", nil, As(agent)); code(err) != CodeForbidden {
		t.Errorf("the agent approves the trip it filed: %v", err)
	}
	tried := Tried{Command: "transition", Change: true, Name: "approve", Class: "Trip", ID: doc.ID}

	// Test Bob is in no group: the class refuses what is played as its own.
	bob, err := box.Play(ctx, calls(), "test-bob", tried)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := box.Transition(ctx, "Trip", doc.ID, "approve", nil, As(bob)); code(err) != CodeForbidden {
		t.Errorf("Test Bob approves: %v", err)
	}
	k.clock.now = k.clock.now.Add(time.Minute)
	ann, err := box.Play(ctx, calls(), "test-ann", tried)
	if err != nil {
		t.Fatal(err)
	}
	if ann.ID != "test-ann" || ann.Kind != ActorPerson || ann.For != "" || !reflect.DeepEqual(ann.Groups, []string{"managers"}) || len(ann.System) != 0 || ann.HandedOn() {
		t.Errorf("Test Ann is played as %+v", ann)
	}
	if doc, err = box.Transition(ctx, "Trip", doc.ID, "approve", nil, As(ann)); err != nil || doc.Values["seen_as"] != "test-ann/person/" {
		t.Fatalf("Test Ann approves: %+v, %v", doc, err)
	}

	// The events say who did each step, and who played them; so does
	// whoever follows the changes; and the next command is not played.
	if _, err := box.Create(ctx, "Trip", Values{"where": "Oslo"}, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	events, err := box.Events(ctx, "Trip", doc.ID, As(sbDan))
	if err != nil {
		t.Fatal(err)
	}
	by := func(events []*Event) string {
		var out []string
		for _, ev := range events {
			if ev.Class == "Trip" {
				out = append(out, ev.Kind+" "+ev.ActorID+"<"+ev.PlayedBy)
			}
		}
		return strings.Join(out, ", ")
	}
	if got, want := by(events), "created dan~agent<, transition test-ann<dan~agent"; got != want {
		t.Errorf("the events of the trip: %s, want %s", got, want)
	}
	entries, err := box.readLog(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var followed []*Event
	for _, e := range entries {
		followed = append(followed, &e.ev)
	}
	if got, want := by(followed), "created dan~agent<, transition test-ann<dan~agent, created dan<"; got != want {
		t.Errorf("the changes: %s, want %s", got, want)
	}

	page, err := box.Log(ctx, LogFilter{Logs: []string{LogPlayed}, Class: "Trip", ID: doc.ID}, As(sbOlga))
	if err != nil {
		t.Fatal(err)
	}
	at := k.clock.now.UTC()
	want := []LogEntry{
		{Log: LogPlayed, Seq: 2, At: at, By: "dan~agent", Kind: ActorAgent, For: "dan", As: "test-ann", What: "approve", On: "Trip/" + doc.ID, Outcome: OutcomeDone},
		{Log: LogPlayed, Seq: 1, At: at.Add(-time.Minute), By: "dan~agent", Kind: ActorAgent, For: "dan", As: "test-bob", What: "approve", On: "Trip/" + doc.ID, Outcome: OutcomeDone},
	}
	if !reflect.DeepEqual(page.Entries, want) {
		t.Errorf("the log of what was played:\n%+v\nwant\n%+v", page.Entries, want)
	}

	// Who is never played.
	for _, c := range []struct{ who, as, code, says string }{
		{"nobody", "test-eve", CodeUnknownUser, "the sandbox has no person test-eve"},
		{"Olga, who came from the server", "olga", CodeForbidden, "olga is a person of the server, and nobody plays one"},
		{"Dan himself", "dan", CodeForbidden, "dan is a person of the server"},
		{"somebody disabled", "test-out", CodeForbidden, "disabled"},
		{"a service", "test-bank", CodeForbidden, "only a person is played"},
		{"an agent", "test-robot", CodeForbidden, "only a person is played"},
		{"the agent itself", "dan~agent", CodeForbidden, "only a person is played"},
	} {
		p, err := box.Play(ctx, calls(), c.as, tried)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code || e.Path != "/as" || !strings.Contains(e.Message, c.says) || p.ID != "" {
			t.Errorf("%s: %+v, %v", c.who, p, err)
		}
	}
	if page, err := box.Log(ctx, LogFilter{Logs: []string{LogPlayed}}, As(sbOlga)); err != nil || len(page.Entries) != 2 {
		t.Errorf("the log of what was played, after seven that were not: %+v, %v", page, err)
	}

	// Dan plays her too, through the server and not at the sandbox's own
	// door; and nobody is played where there is no sandbox.
	dan, err := side.Caller(ctx, SandboxCaller{ID: "dan"})
	if err != nil || dan.ID != "dan" || !dan.HandedOn() {
		t.Errorf("Dan, through the server: %+v, %v", dan, err)
	}
	dan.handed = false
	if p, err := box.Play(ctx, dan, "test-ann", tried); code(err) != CodeForbidden || p.ID != "" {
		t.Errorf("Dan plays Test Ann at the sandbox's own door: %+v, %v", p, err)
	}
	if p, err := s.Play(ctx, calls(), "ann", tried); code(err) != CodeForbidden || p.ID != "" {
		t.Errorf("Ann is played on the server: %+v, %v", p, err)
	}

	// What cannot be written down is not played.
	db := behind(t, k.path(DefaultSandbox))
	defer db.Close()
	if _, err := db.Exec("ALTER TABLE fado_played RENAME TO fado_away"); err != nil {
		t.Fatal(err)
	}
	if p, err := box.Play(ctx, calls(), "test-ann", tried); code(err) != CodeStorage || p.ID != "" {
		t.Errorf("Test Ann is played with no entry: %+v, %v", p, err)
	}
}

// The server hands no command on that would be played as one of its own
// people, whether they are in its sandboxes or not.
func TestNobodyPlaysAPersonOfTheServer(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 1)
	if _, err := s.MakeSandbox(ctx, DefaultSandbox, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	// The sandbox has a person of Ann's id, who files expenses on the
	// server and is in no sandbox: there it is a person like any other.
	box, _ := k.side(DefaultSandbox)
	if _, err := box.CreateUser(ctx, User{ID: "ann", Kind: ActorPerson}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	for _, as := range []string{"ann", "olga", "dan", "bank-in"} {
		answer, err := s.InSandbox(ctx, DefaultSandbox, as, "whoami", []byte(`{}`), As(sbDan))
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeForbidden || e.Path != "/as" || !strings.Contains(e.Hint, `"test-`+as+`"`) || answer != nil {
			t.Errorf("%s is played: %s, %v", as, answer, err)
		}
	}
	if answer, err := s.InSandbox(ctx, DefaultSandbox, "test-ann", "whoami", []byte(`{"as":"test-ann"}`), As(sbDan)); err != nil || !strings.Contains(string(answer), `"object":"{\"as\":\"test-ann\"}"`) {
		t.Errorf("what the sandbox is told to play: %s, %v", answer, err)
	}
}

// As keeps the caller of a call in a function. Go copies a value of up to
// 128 bytes into one, and makes a place on the heap for a larger one: a
// principal that grows costs every call of the engine an allocation.
func TestACallerIsNoLargerThanACallKeeps(t *testing.T) {
	if size := reflect.TypeOf(Principal{}).Size(); size > 128 {
		t.Errorf("a principal is %d bytes, and what a call keeps without an allocation is 128", size)
	}
}
