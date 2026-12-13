package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The classes of the tests of a step taken in person (ADR-0124). An
// expense is filed by its owner and approved by its approver, or by
// whoever validly acts for them: the lines let a substitute through.
// While it is filed it is changed in person, and so is its approval,
// which takes the state's word; sending it back says otherwise.
const ipExpense = `{"name": "Expense",
 "variables": {
   "item":     {"type": "text"},
   "approver": {"type": "text"}
 },
 "states": {"initial": "draft", "list": ["draft", "filed", "approved"], "final": ["approved"],
   "in_person": {"filed": true}},
 "transitions": [
   {"name": "file",      "from": "draft", "to": "filed"},
   {"name": "approve",   "from": "filed", "to": "approved"},
   {"name": "send_back", "from": "filed", "to": "draft", "in_person": false}
 ],
 "access": {
   "read":   "TRUE",
   "create": "TRUE",
   "update": "TRUE",
   "delete": "TRUE",
   "transition": {"approve": "approver = USER() OR approver = ACTINGFOR()"}
 }}`

// A contract is in person throughout, but for its draft, and for its
// withdrawal, which a substitute may take.
const ipContract = `{"name": "Contract",
 "in_person": true,
 "variables": {"party": {"type": "text"}},
 "states": {"initial": "draft", "list": ["draft", "signed", "withdrawn"], "final": ["signed", "withdrawn"],
   "in_person": {"draft": false}},
 "transitions": [
   {"name": "sign",     "from": "draft", "to": "signed",   "in_person": true},
   {"name": "withdraw", "from": "draft", "to": "withdrawn"}
 ],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`

var (
	ipAnn      = Principal{ID: "ann", Kind: ActorPerson}
	ipBobForAn = Principal{ID: "bob", Kind: ActorPerson, For: "ann"}
	ipAgent    = Principal{ID: "ann~claude.ai", Kind: ActorAgent, For: "ann"}
	ipReader   = Principal{ID: "mail-reader", Kind: ActorAgent}
)

func ipStore(t *testing.T) (*Store, string) {
	t.Helper()
	s, path := openStore(t, Options{})
	for _, def := range []string{ipExpense, ipContract} {
		if _, err := s.DefineClass(context.Background(), []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	gives(t, s, "bob", "ann")
	gives(t, s, "ann~claude.ai", "ann")
	return s, path
}

// refusedInPerson fails unless the error is the refusal of a step kept in
// person, at the caller's "for", whose hint names the place in the class.
func refusedInPerson(t *testing.T, what string, err error, place string) {
	t.Helper()
	e, ok := err.(*Error)
	if !ok || e.Code != CodeForbidden || e.Path != "/principal/for" || !strings.Contains(e.Message, "in person") || !strings.Contains(e.Hint, place) {
		t.Errorf("%s: want forbidden at /principal/for naming %s, got %v", what, place, err)
	}
}

// Ann's approval is hers: her substitute and her own agent are refused,
// though the lines let both through; Ann takes it.
func TestInPerson_TheStepIsTheirs(t *testing.T) {
	s, _ := ipStore(t)
	ctx := context.Background()
	exp, err := s.Create(ctx, "Expense", Values{"item": "laptop", "approver": "ann"}, As(Principal{ID: "jan", Kind: ActorPerson}))
	if err != nil {
		t.Fatal(err)
	}
	// Filing is no step of Ann's kept in person: her substitute files
	// the draft of somebody else as anybody may.
	if _, err := s.Transition(ctx, "Expense", exp.ID, "file", nil, As(ipBobForAn)); err != nil {
		t.Fatalf("Bob, for Ann, files a draft: %v", err)
	}
	// The approval takes the word of the state it leaves.
	_, err = s.Transition(ctx, "Expense", exp.ID, "approve", nil, As(ipBobForAn))
	refusedInPerson(t, "Bob approves for Ann", err, "/states/in_person/filed")
	_, err = s.Transition(ctx, "Expense", exp.ID, "approve", nil, As(ipAgent))
	refusedInPerson(t, "Ann's agent approves for her", err, "/states/in_person/filed")
	// A preview answers the same, and writes nothing.
	_, err = s.Preview(ctx, "Expense", exp.ID, nil, "approve", As(ipBobForAn))
	refusedInPerson(t, "a preview of Bob's approval", err, "/states/in_person/filed")
	// A change of the filed expense is kept in person too; a preview
	// lists it among its errors.
	_, err = s.Set(ctx, "Expense", exp.ID, Values{"item": "two laptops"}, As(ipBobForAn))
	refusedInPerson(t, "Bob changes the filed expense", err, "/states/in_person/filed")
	if p, err := s.Preview(ctx, "Expense", exp.ID, Values{"item": "two laptops"}, "", As(ipBobForAn)); err != nil || len(p.Errors) == 0 {
		t.Errorf("a preview of Bob's change: %v %s", err, dump(p))
	} else {
		refusedInPerson(t, "the preview's error", p.Errors[0], "/states/in_person/filed")
	}
	err = s.Delete(ctx, "Expense", exp.ID, As(ipBobForAn))
	refusedInPerson(t, "Bob deletes the filed expense", err, "/states/in_person/filed")
	// An agent that acts as itself is no substitute: the lines decide
	// for it, and they name Ann.
	if _, err := s.Transition(ctx, "Expense", exp.ID, "approve", nil, As(ipReader)); code(err) != CodeForbidden || err.(*Error).Path != "/access/transition/approve" {
		t.Errorf("an agent acting as itself: %v", err)
	}
	// Sending back says otherwise: the transition's own word wins.
	back, err := s.Transition(ctx, "Expense", exp.ID, "send_back", nil, As(ipBobForAn))
	if err != nil || back.State != "draft" {
		t.Fatalf("Bob sends it back for Ann: %v", err)
	}
	// In the draft, the class's word: nothing is kept in person.
	if _, err := s.Set(ctx, "Expense", exp.ID, Values{"item": "a laptop"}, As(ipBobForAn)); err != nil {
		t.Errorf("Bob changes the draft: %v", err)
	}
	if _, err := s.Transition(ctx, "Expense", exp.ID, "file", nil, As(ipBobForAn)); err != nil {
		t.Fatal(err)
	}
	// Ann takes it herself, and the event names her alone.
	done, err := s.Transition(ctx, "Expense", exp.ID, "approve", nil, As(ipAnn))
	if err != nil || done.State != "approved" {
		t.Fatalf("Ann approves: %v", err)
	}
	ev, _ := s.Events(ctx, "Expense", exp.ID, As(ipAnn))
	if last := ev[len(ev)-1]; last.ActorID != "ann" || last.ActorFor != "" {
		t.Errorf("the event of the approval: %s", dump(last))
	}
}

// The class's word: a document is created in person, and a state and a
// transition may say otherwise (ADR-0124, items 1 to 3).
func TestInPerson_TheNearestWordSays(t *testing.T) {
	s, _ := ipStore(t)
	ctx := context.Background()
	_, err := s.Create(ctx, "Contract", Values{"party": "Globex"}, As(ipBobForAn))
	refusedInPerson(t, "Bob creates a contract for Ann", err, "/in_person")
	c, err := s.Create(ctx, "Contract", Values{"party": "Globex"}, As(ipAnn))
	if err != nil {
		t.Fatal(err)
	}
	// The draft says false: Bob changes it for Ann.
	if _, err := s.Set(ctx, "Contract", c.ID, Values{"party": "Globex Ltd"}, As(ipBobForAn)); err != nil {
		t.Errorf("Bob changes the draft for Ann: %v", err)
	}
	// Signing says true on itself, over the draft's false.
	_, err = s.Transition(ctx, "Contract", c.ID, "sign", nil, As(ipBobForAn))
	refusedInPerson(t, "Bob signs for Ann", err, "/transitions/0/in_person")
	// Withdrawing says nothing, and takes the draft's false.
	if _, err := s.Transition(ctx, "Contract", c.ID, "withdraw", nil, As(ipBobForAn)); err != nil {
		t.Errorf("Bob withdraws for Ann: %v", err)
	}
}

// The answers that list steps say which are kept in person (item 7).
func TestInPerson_TheListedSteps(t *testing.T) {
	s, _ := ipStore(t)
	ctx := context.Background()
	exp, _ := s.Create(ctx, "Expense", Values{"approver": "ann"}, As(ipAnn))
	if _, err := s.Transition(ctx, "Expense", exp.ID, "file", nil, As(ipAnn)); err != nil {
		t.Fatal(err)
	}
	steps, err := s.Transitions(ctx, "Expense", exp.ID, As(ipBobForAn))
	if err != nil || len(steps) != 2 {
		t.Fatalf("Bob's transitions: %v %s", err, dump(steps))
	}
	if a := steps[0]; a.Name != "approve" || a.Enabled || a.Code != CodeForbidden || !a.InPerson || !strings.Contains(a.Message, "in person") {
		t.Errorf("approve, for Bob: %s", dump(a))
	}
	if b := steps[1]; b.Name != "send_back" || !b.Enabled || b.InPerson {
		t.Errorf("send_back, for Bob: %s", dump(b))
	}
	// Ann herself is told nothing of it.
	mine, err := s.Transitions(ctx, "Expense", exp.ID, As(ipAnn))
	if err != nil || !mine[0].Enabled || mine[0].InPerson {
		t.Errorf("Ann's transitions: %v %s", err, dump(mine))
	}
}

// What waits for Ann, asked by her substitute, marks what is hers alone.
func TestInPerson_WhatWaits(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: waitDay}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	for _, u := range []User{{ID: "ann", Kind: ActorPerson}, {ID: "bob", Kind: ActorPerson}} {
		if _, err := s.CreateUser(ctx, u, olga); err != nil {
			t.Fatal(err)
		}
	}
	dan := As(Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}})
	only := strings.Replace(ipExpense, `"update": "TRUE"`, `"update": "approver = USER() OR approver = ACTINGFOR()"`, 1)
	if _, err := s.DefineClass(ctx, []byte(only), dan); err != nil {
		t.Fatal(err)
	}
	gives(t, s, "bob", "ann")
	if _, err := s.Create(ctx, "Expense", Values{"approver": "ann"}, dan, WithID("E-1")); err != nil {
		t.Fatal(err)
	}
	clock.add(time.Minute)
	if _, err := s.Transition(ctx, "Expense", "E-1", "file", nil, As(ipAnn)); err != nil {
		t.Fatal(err)
	}
	w, err := s.Waiting(ctx, WaitingAsk{}, As(ipBobForAn))
	if err != nil || len(w.Documents) != 1 {
		t.Fatalf("what waits for Ann, asked by Bob: %v %s", err, dump(w))
	}
	d := w.Documents[0]
	if !d.Change || !d.InPerson {
		t.Errorf("the change of E-1 is Ann's alone: %s", dump(d))
	}
	for _, step := range d.Transitions {
		if want := step.Name == "approve"; step.InPerson != want {
			t.Errorf("%s in person %v, want %v", step.Name, step.InPerson, want)
		}
	}
	// Asked by Ann, nothing is marked.
	w, err = s.Waiting(ctx, WaitingAsk{}, As(ipAnn))
	if err != nil || len(w.Documents) != 1 || w.Documents[0].InPerson || w.Documents[0].Transitions[0].InPerson {
		t.Errorf("what waits for Ann, asked by her: %v %s", err, dump(w))
	}
}

// What a commit queued runs as the caller the commit had, and is not
// asked again (item 6): Bob, for Ann, files a request whose rule creates
// a note of a class kept in person.
func TestInPerson_WhatACommitQueued(t *testing.T) {
	s, _ := ipStore(t)
	ctx := context.Background()
	const note = `{"name": "Note", "in_person": true, "variables": {"about": {"type": "text"}},
 "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "TRUE", "create": "TRUE", "update": "FALSE", "delete": "FALSE"}}`
	const request = `{"name": "Request", "variables": {"t": {"type": "text"}}, "states": {"initial": "a", "list": ["a"]},
 "rules": [{"on": "enter", "state": "a", "do": [{"action": "create", "class": "Note", "values": {"about": "ID()"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`
	for _, def := range []string{note, request} {
		if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(ctx, "Request", Values{"t": "x"}, As(ipBobForAn)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 1 {
		t.Fatalf("drained %d: %v", n, err)
	}
	notes, err := s.Query(ctx, Filter{Class: "Note"})
	if err != nil || len(notes) != 1 {
		t.Fatalf("the note the action made: %v %s", err, dump(notes))
	}
	// Bob's own create of a note is asked, and refused.
	_, err = s.Create(ctx, "Note", Values{"about": "y"}, As(ipBobForAn))
	refusedInPerson(t, "Bob creates a note for Ann", err, "/in_person")
}

// The word is checked when the class is defined (item 9), and outlives a
// reopening of the database.
func TestInPerson_TheDefinition(t *testing.T) {
	s, path := ipStore(t)
	ctx := context.Background()
	bad := strings.Replace(ipExpense, `{"filed": true}`, `{"filed": true, "lost": true}`, 1)
	if _, err := s.DefineClass(ctx, []byte(bad), asSetup); err == nil || !strings.Contains(err.Error(), "/states/in_person/lost") || !strings.Contains(err.Error(), model.CodeUnknownState) {
		t.Errorf("an unknown state: %v", err)
	}
	notBool := strings.Replace(ipContract, `"in_person": true,`, `"in_person": "yes",`, 1)
	if _, err := s.DefineClass(ctx, []byte(notBool), asSetup); err == nil || !strings.Contains(err.Error(), model.CodeBadJSON) {
		t.Errorf("a word that is no boolean: %v", err)
	}
	got, ok := s.Class("Contract")
	if !ok || !got.InPerson || got.States.InPerson["draft"] || got.Transitions[0].InPerson == nil || !*got.Transitions[0].InPerson {
		t.Fatalf("the contract as compiled: %+v", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, Options{Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	exp, err := s.Create(ctx, "Expense", Values{"approver": "ann"}, As(ipAnn))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Expense", exp.ID, "file", nil, As(ipAnn)); err != nil {
		t.Fatal(err)
	}
	_, err = s.Transition(ctx, "Expense", exp.ID, "approve", nil, As(ipBobForAn))
	refusedInPerson(t, "after a reopening", err, "/states/in_person/filed")
}
