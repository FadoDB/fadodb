package store

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The classes of the tests of a state an agent works (ADR-0143). An
// invoice is filed by whoever wrote it, coded by the accounts payable
// agent, matched by the same agent, and approved by finance. A person
// of finance may take it from the agent in either of its states.
const agInvoice = `{"name": "Invoice", "title": "number",
 "variables": {
   "number":      {"type": "text"},
   "cost_centre": {"type": "text"},
   "note":        {"type": "text"}
 },
 "states": {"initial": "draft", "list": ["draft", "coding", "matching", "by_hand", "approved"], "final": ["approved"],
   "agent": {
     "coding":   {"instruction": "Choose the cost centre and take coded."},
     "matching": {"instruction": "Find the order this invoice pays and take matched."}
   }},
 "transitions": [
   {"name": "file",      "from": "draft",    "to": "coding"},
   {"name": "coded",     "from": "coding",   "to": "matching", "guard": "NOT ISBLANK(cost_centre)"},
   {"name": "matched",   "from": "matching", "to": "approved"},
   {"name": "take_over", "from": ["coding", "matching"], "to": "by_hand"},
   {"name": "approve",   "from": "by_hand",  "to": "approved"}
 ],
 "access": {
   "read":   "TRUE",
   "create": "TRUE",
   "update": "CREATEDBY() = USER() OR USER() = \"ap-agent\"",
   "delete": "FALSE",
   "transition": {
     "file":      "CREATEDBY() = USER()",
     "coded":     "USER() = \"ap-agent\"",
     "matched":   "USER() = \"ap-agent\"",
     "take_over": "INGROUP(\"finance\")",
     "approve":   "INGROUP(\"finance\")"
   }
 },
 "rights": {
   "*":        {"*": {"write": "FALSE"}},
   "draft":    {"*": {"write": "CREATEDBY() = USER()"}},
   "coding":   {"cost_centre": {"write": "USER() = \"ap-agent\""}, "note": {"write": "USER() = \"ap-agent\""}}
 }}`

// A memo is a class with no state an agent works.
const agMemo = `{"name": "Memo", "title": "text", "variables": {"text": {"type": "text"}},
 "states": {"initial": "written", "list": ["written", "read"], "final": ["read"]},
 "transitions": [{"name": "mark_read", "from": "written", "to": "read"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "USER() = \"ap-agent\"", "delete": "FALSE", "transition": {"mark_read": "USER() = \"ap-agent\""}}}`

var (
	agDan   = Principal{ID: "dan", Kind: ActorPerson}
	agAnn   = Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}}
	agAgent = Principal{ID: "ap-agent", Kind: ActorAgent}
	agDay   = time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
)

// agAcme defines the two classes and makes the documents of the case, an
// hour apart:
//
//	FV-1  in coding
//	FV-2  in matching
//	FV-3  in coding
//	FV-4  a draft of Dan's
//	M-1   a memo
func agAcme(t *testing.T, s *Store, clock *still) {
	t.Helper()
	ctx := context.Background()
	for _, def := range []string{agInvoice, agMemo} {
		if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	dan, agent := As(agDan), As(agAgent)
	step := func(what string, err error) {
		t.Helper()
		clock.add(time.Hour)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	file := func(id string) {
		t.Helper()
		_, err := s.Create(ctx, "Invoice", Values{"number": id}, dan, WithID(id))
		step("create "+id, err)
		_, err = s.Transition(ctx, "Invoice", id, "file", nil, dan)
		step("file "+id, err)
	}
	file("FV-1")
	file("FV-2")
	_, err := s.Transition(ctx, "Invoice", "FV-2", "coded", Values{"cost_centre": "410"}, agent)
	step("coded FV-2", err)
	file("FV-3")
	_, err = s.Create(ctx, "Invoice", Values{"number": "FV-4"}, dan, WithID("FV-4"))
	step("create FV-4", err)
	_, err = s.Create(ctx, "Memo", Values{"text": "hello"}, dan, WithID("M-1"))
	step("create M-1", err)
}

// agentOf writes what an answer tells an agent, as a test compares it:
// each class with the states it gives an instruction for.
func agentOf(w *Waiting) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, c := range w.Classes {
		if c.Agent == nil {
			continue
		}
		out[c.Class] = map[string]string{}
		for state, asked := range c.Agent {
			out[c.Class][state] = asked.Instruction
		}
	}
	return out
}

// Waiting answers what the class asks an agent to do in the states in
// which a document of the page waits (ADR-0143, item 7): once for a
// class and a state, to an agent and to a person the same, and nothing
// for a state that has none.
func TestAgentState_WaitingAnswersTheInstruction(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: agDay}
	s, path := openStore(t, Options{Now: clock.Now})
	agAcme(t, s, clock)

	const coding, matching = "Choose the cost centre and take coded.", "Find the order this invoice pays and take matched."
	check := func(s *Store) {
		t.Helper()
		for _, c := range []struct {
			name  string
			who   Principal
			ask   WaitingAsk
			docs  []string
			agent map[string]map[string]string
		}{
			// The agent has the two invoices in coding, the one in
			// matching and the memo. The class says what it is asked in
			// each state, once, though two invoices wait in coding; the
			// memo's class has no such state and says nothing.
			{"the agent", agAgent, WaitingAsk{},
				[]string{"FV-1 change coded?", "FV-2 matched", "FV-3 change coded?", "M-1 change mark_read"},
				map[string]map[string]string{"Invoice": {"coding": coding, "matching": matching}}},
			// A person of finance may take the three from the agent, and
			// is answered the same words: they are the class's.
			{"a person of finance", agAnn, WaitingAsk{},
				[]string{"FV-1 take_over", "FV-2 take_over", "FV-3 take_over"},
				map[string]map[string]string{"Invoice": {"coding": coding, "matching": matching}}},
			// Dan has his draft, a state that is nobody's agent's.
			{"the author of a draft", agDan, WaitingAsk{}, []string{"FV-4 change file"}, map[string]map[string]string{}},
			// A page gives the instruction of the states on it, and of no
			// other: FV-1 alone is in coding, FV-2 alone in matching.
			{"the first of the page", agAgent, WaitingAsk{Limit: 1}, []string{"FV-1 change coded?"},
				map[string]map[string]string{"Invoice": {"coding": coding}}},
			{"the second of the page", agAgent, WaitingAsk{Limit: 1, Offset: 1}, []string{"FV-2 matched"},
				map[string]map[string]string{"Invoice": {"matching": matching}}},
			{"one class alone", agAgent, WaitingAsk{Class: "Memo"}, []string{"M-1 change mark_read"}, map[string]map[string]string{}},
		} {
			w, err := s.Waiting(ctx, c.ask, As(c.who))
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if got := waitingOf(w); !reflect.DeepEqual(got, c.docs) {
				t.Errorf("%s: waits %v, want %v", c.name, got, c.docs)
			}
			if got := agentOf(w); !reflect.DeepEqual(got, c.agent) {
				t.Errorf("%s: is told %v, want %v", c.name, got, c.agent)
			}
		}
		// As it goes out: under each class, in the shape the class has it,
		// and no member where there is none.
		w, err := s.Waiting(ctx, WaitingAsk{}, As(agAgent))
		if err != nil {
			t.Fatal(err)
		}
		text, err := json.Marshal(w.Classes)
		if err != nil {
			t.Fatal(err)
		}
		want := `[{"class":"Invoice","count":3,"agent":{"coding":{"instruction":"` + coding + `"},"matching":{"instruction":"` + matching + `"}}},{"class":"Memo","count":1}]`
		if string(text) != want {
			t.Errorf("the classes of the answer:\n%s\nwant\n%s", text, want)
		}
	}
	check(s)

	// The same from a database opened again.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path, Options{Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	check(again)
}

// The engine keeps the word and answers it, and does no more (ADR-0143,
// item 4): a state with an instruction refuses and lets through what the
// same class without the word does, and nothing runs or moves because of
// it.
func TestAgentState_TheWordChangesNoStep(t *testing.T) {
	ctx := context.Background()
	without := strings.Replace(agInvoice, `,
   "agent": {
     "coding":   {"instruction": "Choose the cost centre and take coded."},
     "matching": {"instruction": "Find the order this invoice pays and take matched."}
   }`, ``, 1)
	if without == agInvoice {
		t.Fatal("the class of the test does not hold the word where the test takes it out")
	}
	// What each caller is answered, in the order the test asks it.
	play := func(def string) []string {
		t.Helper()
		clock := &still{now: agDay}
		s, _ := openStore(t, Options{Now: clock.Now})
		if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
		dan, ann, agent := As(agDan), As(agAnn), As(agAgent)
		said := []string{}
		say := func(what string, doc *Document, err error) {
			line := what + ": "
			switch {
			case err != nil:
				line += codeOf(err)
			case doc != nil:
				line += doc.State
			}
			said = append(said, line)
		}
		doc, err := s.Create(ctx, "Invoice", Values{"number": "FV-1"}, dan, WithID("FV-1"))
		say("Dan creates", doc, err)
		doc, err = s.Transition(ctx, "Invoice", "FV-1", "file", nil, dan)
		say("Dan files", doc, err)
		// A person is not kept out of a state an agent works by the word:
		// only by the lines.
		doc, err = s.Transition(ctx, "Invoice", "FV-1", "coded", nil, dan)
		say("Dan takes coded", doc, err)
		doc, err = s.Set(ctx, "Invoice", "FV-1", Values{"cost_centre": "Dan's"}, dan)
		say("Dan writes the cost centre", doc, err)
		doc, err = s.Transition(ctx, "Invoice", "FV-1", "coded", nil, agent)
		say("the agent takes coded with nothing written", doc, err)
		doc, err = s.Set(ctx, "Invoice", "FV-1", Values{"number": "other"}, agent)
		say("the agent writes the number", doc, err)
		doc, err = s.Set(ctx, "Invoice", "FV-1", Values{"cost_centre": "410"}, agent)
		say("the agent writes the cost centre", doc, err)
		doc, err = s.Transition(ctx, "Invoice", "FV-1", "coded", nil, agent)
		say("the agent takes coded", doc, err)
		doc, err = s.Transition(ctx, "Invoice", "FV-1", "take_over", nil, ann)
		say("Ann takes over", doc, err)
		doc, err = s.Transition(ctx, "Invoice", "FV-1", "matched", nil, agent)
		say("the agent takes matched", doc, err)
		events, err := s.Events(ctx, "Invoice", "FV-1", asSetup)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			said = append(said, "event: "+e.Kind+" "+e.Name+" by "+e.ActorID)
		}
		return said
	}
	with, plain := play(agInvoice), play(without)
	if !reflect.DeepEqual(with, plain) {
		t.Errorf("the word changes a step:\nwith it    %v\nwithout it %v", with, plain)
	}
	want := []string{
		"Dan creates: draft", "Dan files: coding",
		"Dan takes coded: " + CodeForbidden, "Dan writes the cost centre: " + CodeForbidden,
		"the agent takes coded with nothing written: " + CodeGuardFalse, "the agent writes the number: " + CodeForbidden,
		"the agent writes the cost centre: coding", "the agent takes coded: matching",
		"Ann takes over: by_hand", "the agent takes matched: " + CodeWrongState,
	}
	if len(with) < len(want) || !reflect.DeepEqual(with[:len(want)], want) {
		t.Errorf("the steps of the case:\n%v\nwant\n%v", with, want)
	}
}

// Defining the word on a class that holds documents asks nothing of them
// (ADR-0143, item 5), and what waits is answered with the new words at
// once; taking it away takes them out of the answer.
func TestAgentState_GivenToAClassThatHoldsDocuments(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: agDay}
	s, _ := openStore(t, Options{Now: clock.Now})
	without := strings.Replace(agInvoice, `,
   "agent": {
     "coding":   {"instruction": "Choose the cost centre and take coded."},
     "matching": {"instruction": "Find the order this invoice pays and take matched."}
   }`, ``, 1)
	if _, err := s.DefineClass(ctx, []byte(without), asSetup); err != nil {
		t.Fatal(err)
	}
	dan := As(agDan)
	if _, err := s.Create(ctx, "Invoice", Values{"number": "FV-1"}, dan, WithID("FV-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Invoice", "FV-1", "file", nil, dan); err != nil {
		t.Fatal(err)
	}
	told := func() map[string]map[string]string {
		t.Helper()
		w, err := s.Waiting(ctx, WaitingAsk{}, As(agAgent))
		if err != nil {
			t.Fatal(err)
		}
		if got := idsOf(w); !reflect.DeepEqual(got, []string{"FV-1"}) {
			t.Fatalf("waits for the agent: %v", got)
		}
		return agentOf(w)
	}
	if got := told(); len(got) != 0 {
		t.Errorf("before the word: the agent is told %v", got)
	}
	if _, err := s.DefineClass(ctx, []byte(agInvoice), asSetup); err != nil {
		t.Fatalf("the word on a class that holds a document: %v", err)
	}
	if got, want := told(), map[string]map[string]string{"Invoice": {"coding": "Choose the cost centre and take coded."}}; !reflect.DeepEqual(got, want) {
		t.Errorf("with the word: the agent is told %v, want %v", got, want)
	}
	// The class as it is kept answers the word.
	cls, ok := s.Class("Invoice")
	if !ok {
		t.Fatal("no class Invoice")
	}
	if asked, ok := cls.AgentState("matching"); !ok || asked.Instruction != "Find the order this invoice pays and take matched." {
		t.Errorf("the class as it is kept: %+v, %v", asked, ok)
	}
	text, err := json.Marshal(cls.Def)
	if err != nil {
		t.Fatal(err)
	}
	var def model.Definition
	if err := json.Unmarshal(text, &def); err != nil || def.States == nil || len(def.States.Agent) != 2 {
		t.Errorf("the definition as it is answered: %v\n%s", err, text)
	}
	if _, err := s.DefineClass(ctx, []byte(without), asSetup); err != nil {
		t.Fatal(err)
	}
	if got := told(); len(got) != 0 {
		t.Errorf("after the word was taken away: the agent is told %v", got)
	}
}
