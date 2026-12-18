package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The complaint of ADR-0127's worked case: a desk agent and a phone
// agent, both of the service desk; only managers resolve.
const outsideComplaint = `{
  "name": "Complaint",
  "label": "Complaint",
  "description": "A customer's complaint, from its arrival to its close.",
  "variables": {
    "customer":   {"type": "text", "label": "Customer", "required": true},
    "subject":    {"type": "text", "label": "Subject", "required": true},
    "resolution": {"type": "text", "label": "Resolution"},
    "score":      {"type": "number", "label": "Score", "formula": "LEN(subject)"}
  },
  "states": {
    "initial": "received",
    "list": ["received", "escalated", "closed"],
    "final": ["closed"],
    "labels": {"received": "Received", "escalated": "Escalated", "closed": "Closed"}
  },
  "transitions": [
    {"name": "escalate", "from": "received", "to": "escalated", "label": "Escalate",
     "description": "Hands it to a senior handler."},
    {"name": "resolve", "from": "escalated", "to": "closed", "label": "Resolve",
     "description": "The senior handler closes it."},
    {"name": "withdraw", "from": "received", "to": "closed", "label": "Withdraw",
     "guard": "resolution <> \"\""}
  ],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"service_desk\")",
    "update": "INGROUP(\"service_desk\")",
    "delete": "FALSE",
    "transition": {
      "escalate": "INGROUP(\"service_desk\")",
      "resolve":  "INGROUP(\"managers\")",
      "withdraw": "INGROUP(\"service_desk\")"
    }
  },
  "rights": {
    "escalated": {"resolution": {"write": "INGROUP(\"managers\")"}}
  }
}`

// TestPlainRefusalsForOutsiders follows ADR-0127: the same commands, sent
// by a desk agent and by a phone agent that talks to customers, are
// refused alike, and only the phone agent's refusals lose the lines.
func TestPlainRefusalsForOutsiders(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "acme.fado")
	s := openUsers(t, path, clock)
	if _, err := s.CreateUser(ctx, User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}}, machine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(outsideComplaint), olgaDesigns); err != nil {
		t.Fatal(err)
	}

	// Item 1: the word on a user, and never with a system group.
	desk, err := s.CreateUser(ctx, User{ID: "desk-agent", Kind: ActorAgent, Groups: []string{"service_desk"}}, olga)
	if err != nil || desk.Outside {
		t.Fatalf("the desk agent is %+v, %v", desk, err)
	}
	phone, err := s.CreateUser(ctx, User{ID: "phone-agent", Kind: ActorAgent, Groups: []string{"service_desk"}, Outside: true}, olga)
	if err != nil || !phone.Outside {
		t.Fatalf("the phone agent is %+v, %v", phone, err)
	}
	_, err = s.CreateUser(ctx, User{ID: "odd", Kind: ActorAgent, System: []string{GroupDesigners}, Outside: true}, olga)
	if e := refusedWith(t, "an outside designer", err, CodeBadValue); e.Path != "/outside" {
		t.Errorf("the refusal of an outside designer is %+v", e)
	}
	yes := true
	_, err = s.SetUser(ctx, "olga", UserEdit{Outside: &yes}, olga)
	refusedWith(t, "an outside administrator", err, CodeBadValue)

	// The keys say it: the principal carries the user's word.
	deskKey, err := s.CreateKey(ctx, "desk-agent", "desk", "", olga)
	if err != nil {
		t.Fatal(err)
	}
	phoneKey, err := s.CreateKey(ctx, "phone-agent", "phone", "", olga)
	if err != nil {
		t.Fatal(err)
	}
	deskP, err := s.Authenticate(deskKey.Secret)
	if err != nil || deskP.Outside {
		t.Fatalf("the desk agent's key answers %+v, %v", deskP, err)
	}
	phoneP, err := s.Authenticate(phoneKey.Secret)
	if err != nil || !phoneP.Outside {
		t.Fatalf("the phone agent's key answers %+v, %v", phoneP, err)
	}

	// One escalated complaint for each, and one received.
	escalated := func(id string, as Principal) {
		t.Helper()
		if _, err := s.Create(ctx, "Complaint", Values{"customer": "Jan Nowak", "subject": "A cracked shade"}, As(as), WithID(id)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Transition(ctx, "Complaint", id, "escalate", nil, As(as)); err != nil {
			t.Fatal(err)
		}
	}
	escalated("C-1", deskP)
	escalated("C-2", phoneP)

	// Item 2 and 3: a transition the lines refuse.
	_, err = s.Transition(ctx, "Complaint", "C-1", "resolve", nil, As(deskP))
	inside := refusedWith(t, "resolve, inside", err, CodeForbidden)
	if inside.Message != "desk-agent may not take resolve from escalated" || inside.Hint != `the rule of resolve: INGROUP("managers")` || inside.Path != "/access/transition/resolve" {
		t.Errorf("the desk agent is answered %+v", inside)
	}
	_, err = s.Transition(ctx, "Complaint", "C-2", "resolve", nil, As(phoneP))
	plain := refusedWith(t, "resolve, outside", err, CodeForbidden)
	if want := "Resolve is not open to this caller while the Complaint is Escalated. The senior handler closes it."; plain.Message != want || plain.Hint != "" || plain.Path != "" {
		t.Errorf("the phone agent is answered %+v, want the message %q alone", plain, want)
	}

	// A variable the write right refuses.
	_, err = s.Set(ctx, "Complaint", "C-2", Values{"resolution": "a new lamp"}, As(phoneP))
	plain = refusedWith(t, "set, outside", err, CodeForbidden)
	if plain.Hint != "" || plain.Path != "" || strings.Contains(plain.Message, "INGROUP") || strings.Contains(plain.Message, "phone-agent") {
		t.Errorf("a refused write to the phone agent is %+v", plain)
	}
	if want := "Resolution cannot be changed by this caller while the Complaint is Escalated."; plain.Message != want || plain.Variable != "resolution" {
		t.Errorf("a refused write to the phone agent says %q about %q, want %q", plain.Message, plain.Variable, want)
	}

	// A document the create rule refuses: a phone agent out of the desk.
	if _, err := s.SetUser(ctx, "phone-agent", UserEdit{Groups: &[]string{}}, olga); err != nil {
		t.Fatal(err)
	}
	phoneP.Groups = nil
	_, err = s.Create(ctx, "Complaint", Values{"customer": "Jan Nowak", "subject": "Late"}, As(phoneP))
	plain = refusedWith(t, "create, outside", err, CodeForbidden)
	if plain.Message != "A Complaint cannot be made by this caller." || plain.Hint != "" || plain.Path != "" {
		t.Errorf("a refused create to the phone agent is %+v", plain)
	}
	if _, err := s.SetUser(ctx, "phone-agent", UserEdit{Groups: &[]string{"service_desk"}}, olga); err != nil {
		t.Fatal(err)
	}
	phoneP.Groups = []string{"service_desk"}

	// A guard that does not hold.
	if _, err := s.Create(ctx, "Complaint", Values{"customer": "Jan Nowak", "subject": "Wrong colour"}, As(phoneP), WithID("C-3")); err != nil {
		t.Fatal(err)
	}
	_, err = s.Transition(ctx, "Complaint", "C-3", "withdraw", nil, As(phoneP))
	plain = refusedWith(t, "a guard, outside", err, CodeGuardFalse)
	if plain.Message != "Withdraw cannot be taken now: its condition does not hold." || plain.Hint != "" {
		t.Errorf("a guard to the phone agent is %+v", plain)
	}
	_, err = s.Transition(ctx, "Complaint", "C-3", "withdraw", nil, As(deskP))
	if inside := refusedWith(t, "a guard, inside", err, CodeGuardFalse); inside.Hint != `the guard: resolution <> ""` {
		t.Errorf("a guard to the desk agent is %+v", inside)
	}

	// The list of transitions says the same words, and no line.
	steps, err := s.Transitions(ctx, "Complaint", "C-2", As(phoneP))
	if err != nil || len(steps) != 1 || steps[0].Code != CodeForbidden ||
		steps[0].Message != "Resolve is not open to this caller while the Complaint is Escalated. The senior handler closes it." {
		t.Errorf("the transitions to the phone agent are %+v, %v", steps, err)
	}
	steps, err = s.Transitions(ctx, "Complaint", "C-1", As(deskP))
	if err != nil || len(steps) != 1 || steps[0].Code != CodeForbidden || steps[0].Message != "" {
		t.Errorf("the transitions to the desk agent are %+v, %v", steps, err)
	}

	// Nobody else hears anything new: the desk agent's guard and write
	// refusals carry their lines as before.
	_, err = s.Set(ctx, "Complaint", "C-1", Values{"resolution": "a new lamp"}, As(deskP))
	if inside := refusedWith(t, "set, inside", err, CodeForbidden); !strings.Contains(inside.Hint, "INGROUP") {
		t.Errorf("a refused write to the desk agent lost its line: %+v", inside)
	}

	// The word is kept: across a reopening, and taken away again.
	s.Close()
	s = openUsers(t, path, clock)
	again, err := s.GetUser(ctx, "phone-agent", olga)
	if err != nil || !again.Outside {
		t.Fatalf("after a reopening the phone agent is %+v, %v", again, err)
	}
	if p, err := s.Authenticate(phoneKey.Secret); err != nil || !p.Outside {
		t.Fatalf("after a reopening the phone agent's key answers %+v, %v", p, err)
	}
	no := false
	if u, err := s.SetUser(ctx, "phone-agent", UserEdit{Outside: &no}, olga); err != nil || u.Outside {
		t.Fatalf("the word taken away: %+v, %v", u, err)
	}
	s.Close()
	s = openUsers(t, path, clock)
	if u, err := s.GetUser(ctx, "phone-agent", olga); err != nil || u.Outside {
		t.Fatalf("after the word was taken away and a reopening the phone agent is %+v, %v", u, err)
	}
	changes, err := s.UserChanges(ctx, "phone-agent", olga)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, c := range changes {
		if c.User != nil && c.User.Outside {
			seen++
		}
	}
	if seen == 0 {
		t.Errorf("no change of the phone agent says it talked to outsiders: %+v", changes)
	}
}

// TestADefinitionAsAnOutsiderReadsIt: a class without its lines, guards,
// rules and formulas, and a refusal of anything else to the net.
func TestADefinitionAsAnOutsiderReadsIt(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	if _, err := s.CreateUser(ctx, User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}}, machine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(outsideComplaint), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	def, err := s.Definition(ctx, DefinitionClass, "Complaint", 0)
	if err != nil {
		t.Fatal(err)
	}
	read := OutsideDefinition(DefinitionClass, def)
	text := string(read.Definition)
	for _, gone := range []string{"access", "INGROUP", "guard", "rights", "formula", "LEN(", "rules"} {
		if strings.Contains(text, gone) {
			t.Errorf("an outsider reads %q in the class: %s", gone, text)
		}
	}
	if read.Defined != nil || read.Notes != nil || read.Design != nil {
		t.Errorf("an outsider reads who defined the class, or its notes: %+v", read)
	}
	var back struct {
		Variables   map[string]map[string]any `json:"variables"`
		States      map[string]any            `json:"states"`
		Transitions []map[string]any          `json:"transitions"`
	}
	if err := json.Unmarshal(read.Definition, &back); err != nil {
		t.Fatal(err)
	}
	if back.Variables["customer"]["label"] != "Customer" || back.Variables["customer"]["required"] != true || back.Variables["score"]["type"] != "number" {
		t.Errorf("the variables an outsider reads are %v", back.Variables)
	}
	if len(back.Transitions) != 3 || back.Transitions[1]["description"] != "The senior handler closes it." || back.States["labels"] == nil {
		t.Errorf("the states and transitions an outsider reads are %v, %v", back.States, back.Transitions)
	}

	// The net: any other forbidden loses its hint and its place.
	e := &Error{Code: CodeForbidden, Message: "m", Hint: "h", Path: "/p"}
	if got := ForOutside(e).(*Error); got.Hint != "" || got.Path != "" || got.Message != "m" || e.Hint != "h" {
		t.Errorf("the net answers %+v and leaves %+v", got, e)
	}
	other := &Error{Code: CodeUnknownVariable, Message: "m", Hint: "the variables are a, b"}
	if got := ForOutside(other).(*Error); got.Hint == "" {
		t.Errorf("the net took the hint of %+v", other)
	}
}
