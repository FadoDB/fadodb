package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// Making a document and saving one are named transitions (ADR-0131).
// The class is the record's own, whole: a check of a bank account on the
// Ministry's list, with a stand-in for its call to the Ministry.

const (
	// whitelistAction stands in for the call to the Ministry.
	whitelistAction = `{"name": "whitelist.check", "params": {"nip": "text", "account": "text", "day": "date"},
 "returns": {"answer": "text", "request_id": "text", "asked_at": "text"}}`
	whitelistCheck = `{
  "name": "WhitelistCheck",
  "label": "Whitelist check",
  "plural": "Whitelist checks",
  "description": "One check of a bank account on the Polish Ministry of Finance's list of VAT payers, kept as the proof that it was made.",
  "title": "nip & \" · \" & TEXT(day)",
  "variables": {
    "nip":        {"type": "text", "required": true, "label": "NIP", "list": true,
                   "description": "The tax number, NIP, of the company to be paid."},
    "account":    {"type": "text", "required": true, "label": "Account", "list": true,
                   "description": "The bank account the payment goes to, 26 digits."},
    "day":        {"type": "date", "required": true, "label": "Day asked about", "list": true, "format": "d mmm yyyy",
                   "description": "The day the question is about: the day of the payment."},
    "answer":     {"type": "text", "label": "The Ministry's answer", "list": true,
                   "description": "TAK or NIE, as the Ministry gave it. Nobody types it."},
    "request_id": {"type": "text", "label": "Request id", "list": true,
                   "description": "The Ministry's own id of the request: the proof of the check."},
    "asked_at":   {"type": "text", "label": "Answered at",
                   "description": "When the Ministry answered, as it writes it."},
    "error":      {"type": "text", "label": "Why it failed",
                   "description": "The code the call ended with when no answer came."}
  },
  "states": {
    "list": ["draft", "asked", "on_the_list", "not_on_the_list", "failed"],
    "final": ["on_the_list", "not_on_the_list"],
    "labels": {"draft": "Draft", "asked": "Asked", "on_the_list": "On the list", "not_on_the_list": "Not on the list", "failed": "Failed"},
    "descriptions": {
      "draft":           "Finance writes the question, or corrects it. Nothing has been asked.",
      "asked":           "The Ministry is asked on the way in; the answer takes a few seconds.",
      "on_the_list":     "The Ministry answered TAK. The check changes no more.",
      "not_on_the_list": "The Ministry answered NIE. The check changes no more.",
      "failed":          "No answer came. Finance corrects the question, or asks again."
    }
  },
  "transitions": [
    {"name": "keep_draft", "label": "Keep as a draft", "from": "start", "to": "draft",
     "description": "Makes the check as a draft. Nothing is asked."},
    {"name": "ask", "label": "Ask the Ministry", "from": ["start", "draft"], "to": "asked",
     "description": "Makes the check, if it is new, and asks the Ministry."},
    {"name": "save", "label": "Save", "from": "draft",
     "description": "Stores what was typed. The check stays a draft."},
    {"name": "confirmed", "label": "Confirmed", "automatic": true, "from": "asked", "to": "on_the_list",
     "guard": "answer = \"TAK\"",
     "description": "Taken by the document itself when the Ministry answers TAK."},
    {"name": "denied", "label": "Denied", "automatic": true, "from": "asked", "to": "not_on_the_list",
     "guard": "answer = \"NIE\"",
     "description": "Taken by the document itself when the Ministry answers NIE."},
    {"name": "no_answer", "label": "No answer", "automatic": true, "from": "asked", "to": "failed",
     "guard": "NOT ISBLANK(error)",
     "description": "Taken by the document itself when the call failed."},
    {"name": "correct", "label": "Correct", "from": "failed", "to": "draft",
     "description": "Finance takes the check back to correct the question."},
    {"name": "ask_again", "label": "Ask again", "from": "failed", "to": "asked",
     "description": "Finance sends the same question once more."}
  ],
  "rules": [
    {"on": "enter", "state": "asked", "do": [
      {"action": "reset", "variables": ["answer", "request_id", "asked_at", "error"]},
      {"action": "whitelist.check", "args": {"nip": "nip", "account": "account", "day": "day"},
       "into": {"answer": "answer", "request_id": "request_id", "asked_at": "asked_at", "error": "ERROR"}}]}
  ],
  "access": {
    "read": "INGROUP(\"finance\")",
    "update": "FALSE",
    "delete": "INGROUP(\"finance\") AND STATE() = \"draft\"",
    "transition": {"keep_draft": "INGROUP(\"finance\")", "ask": "INGROUP(\"finance\")", "save": "INGROUP(\"finance\")",
                   "confirmed": "FALSE", "denied": "FALSE", "no_answer": "FALSE",
                   "correct": "INGROUP(\"finance\")", "ask_again": "INGROUP(\"finance\")"}
  },
  "rights": {
    "*":     {"*": {"write": "FALSE"}},
    "start": {"nip": {"write": ["finance"]}, "account": {"write": ["finance"]}, "day": {"write": ["finance"]}},
    "draft": {"nip": {"write": ["finance"]}, "account": {"write": ["finance"]}, "day": {"write": ["finance"]}}
  }
}`
)

var (
	financeAnn = Principal{ID: "ann", Groups: []string{"finance"}}
	salesBob   = Principal{ID: "bob", Groups: []string{"sales"}}
	salesCid   = Principal{ID: "cid", Groups: []string{"sales"}}
)

// ministry answers TAK for an account that ends in 0 and NIE for any
// other, with the id of its request.
func ministry() *recorder {
	n := 0
	return &recorder{do: func(_ context.Context, call *ActionCall) (Values, error) {
		n++
		answer := "NIE"
		if account, _ := call.Args["account"].(string); strings.HasSuffix(account, "0") {
			answer = "TAK"
		}
		return Values{"answer": answer, "request_id": fmt.Sprintf("req-%d", n), "asked_at": "2026-12-21 10:00:00"}, nil
	}}
}

// openWhitelist opens a store with the record's class and the stand-in
// for its action.
func openWhitelist(t *testing.T, o Options) (*Store, string, *recorder) {
	t.Helper()
	rec := ministry()
	o.Actions = map[string]ActionFunc{"whitelist.check": rec.fn}
	s, path := openStore(t, o)
	ctx := context.Background()
	if _, err := s.DefineAction(ctx, []byte(whitelistAction), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(whitelistCheck), asSetup); err != nil {
		t.Fatal(err)
	}
	return s, path, rec
}

func question(account string) Values {
	return Values{"nip": "525-000-81-98", "account": account, "day": "2026-12-21"}
}

// TestMaking_TheRecordsClass takes the class of ADR-0131 through its
// life: made as a draft and made asked, saved in draft alone, and moved
// by the answer.
func TestMaking_TheRecordsClass(t *testing.T) {
	s, _, rec := openWhitelist(t, Options{})
	ctx := context.Background()

	// A create names the making it takes: the class has no create
	// (item 3).
	_, err := s.Create(ctx, "WhitelistCheck", question("10"), As(financeAnn))
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeRequired || e.Path != "/transition" || !strings.Contains(e.Hint, "keep_draft, ask") {
		t.Fatalf("a create that names no making: %v, %+v", err, e)
	}
	for _, name := range []string{"create", "save", "correct", "confirmed", "nothing"} {
		if _, err := s.Create(ctx, "WhitelistCheck", question("10"), As(financeAnn), Making(name)); code(err) != CodeUnknownTransition || !strings.Contains(err.Error(), name) {
			t.Errorf("a create by %s, which is no making: %v", name, err)
		}
	}
	if docs, _ := s.Query(ctx, Filter{Class: "WhitelistCheck"}, asSetup, Reason("the test counts")); len(docs) != 0 {
		t.Fatalf("a refused create stored %d documents", len(docs))
	}

	// keep_draft makes the check as a draft, and asks nothing (item 2).
	draft, err := s.Create(ctx, "WhitelistCheck", question("10"), As(financeAnn), Making("keep_draft"))
	if err != nil {
		t.Fatal(err)
	}
	if draft.State != "draft" || draft.Version != 1 || draft.CreatedBy != "ann" || draft.StateEnteredFrom != "" || len(rec.take()) != 0 {
		t.Fatalf("the draft: %s", dump(draft))
	}
	events, _ := s.Events(ctx, "WhitelistCheck", draft.ID, As(financeAnn))
	if len(events) != 1 || events[0].Kind != EventCreated || events[0].Name != "keep_draft" || events[0].ToState != "draft" || events[0].Origin != OriginCommand {
		t.Errorf("the event of the making says the making (item 13): %s", dump(events))
	}
	// Who may take it is its own line (item 4), and which values may be
	// given the row of start (item 7).
	if _, err := s.Create(ctx, "WhitelistCheck", question("10"), As(salesBob), Making("keep_draft")); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "nip" || strings.Contains(e.Message, "while the document is in") {
		t.Errorf("sales gives a value of a check: %v", err)
	}
	if _, err := s.Create(ctx, "WhitelistCheck", nil, As(salesBob), Making("keep_draft")); !errors.As(err, &e) || e.Code != CodeRequired {
		t.Errorf("sales makes a check of nothing: %v", err)
	}
	typed := question("10")
	typed["answer"] = "TAK"
	if _, err := s.Create(ctx, "WhitelistCheck", typed, As(financeAnn), Making("keep_draft")); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "answer" {
		t.Errorf("finance types the Ministry's answer at the making: %v", err)
	}
	if _, err := s.Create(ctx, "WhitelistCheck", Values{"account": "10", "day": "2026-12-21"}, As(financeAnn), Making("keep_draft")); !errors.As(err, &e) || e.Code != CodeRequired || e.Variable != "nip" {
		t.Errorf("a making without a required value: %v", err)
	}

	// The class's own save stays in draft (items 8 to 10): by its name,
	// and by set, which takes it.
	saved, err := s.Transition(ctx, "WhitelistCheck", draft.ID, "save", Values{"account": "20"}, As(financeAnn))
	if err != nil || saved.State != "draft" || saved.Version != 2 || saved.Values["account"] != "20" || saved.StateEnteredAt != draft.StateEnteredAt {
		t.Fatalf("the save: %v, %s", err, dump(saved))
	}
	saved, err = s.Set(ctx, "WhitelistCheck", draft.ID, Values{"account": "30"}, As(financeAnn))
	if err != nil || saved.State != "draft" || saved.Version != 3 || saved.Values["account"] != "30" {
		t.Fatalf("a set takes the save: %v, %s", err, dump(saved))
	}
	if got := kindsAs(t, s, "WhitelistCheck", draft.ID, financeAnn); got != "created:keep_draft set:save set:save" {
		t.Errorf("the events of the draft: %s", got)
	}
	// A set that gives no value is no save: it is the look it was.
	if same, err := s.Set(ctx, "WhitelistCheck", draft.ID, nil, As(financeAnn)); err != nil || same.Version != 3 {
		t.Errorf("a set of nothing: %v, %s", err, dump(same))
	}
	if _, err := s.Set(ctx, "WhitelistCheck", draft.ID, Values{"account": "40"}, As(salesBob)); code(err) != CodeUnknownDocument {
		t.Errorf("sales, who may not read the check, saves it: %v", err)
	}
	if _, err := s.Set(ctx, "WhitelistCheck", draft.ID, Values{"answer": "TAK"}, As(financeAnn)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "answer" {
		t.Errorf("the save carries a value the rights of draft close: %v", err)
	}

	// keep_draft only makes: no document that exists takes it.
	if _, err := s.Transition(ctx, "WhitelistCheck", draft.ID, "keep_draft", nil, As(financeAnn)); !errors.As(err, &e) || e.Code != CodeWrongState || !strings.Contains(e.Message, "makes a document") {
		t.Errorf("a making taken by a document that exists: %v", err)
	}
	// ask leaves draft as it leaves start: one name, both ways (item 2).
	asked, err := s.Transition(ctx, "WhitelistCheck", draft.ID, "ask", nil, As(financeAnn))
	if err != nil || asked.State != "asked" || asked.Version != 4 || asked.StateEnteredFrom != "draft" {
		t.Fatalf("asked from the draft: %v, %s", err, dump(asked))
	}
	// In asked the class has no save: neither by its name nor by set.
	if _, err := s.Transition(ctx, "WhitelistCheck", draft.ID, "save", Values{"account": "50"}, As(financeAnn)); code(err) != CodeWrongState {
		t.Errorf("the save where the class does not have it: %v", err)
	}
	if _, err := s.Set(ctx, "WhitelistCheck", draft.ID, Values{"account": "50"}, As(financeAnn)); code(err) != CodeWrongState {
		t.Errorf("a set where the class has no save: %v", err)
	}
	// The answer is the engine's write, which is no caller's save, and
	// the document moves itself by it.
	drain(t, s, 1)
	got, _ := s.Get(ctx, "WhitelistCheck", draft.ID, As(financeAnn))
	if got.State != "on_the_list" || got.Values["answer"] != "TAK" || got.Values["request_id"] != "req-1" {
		t.Fatalf("the check after the answer: %s", dump(got))
	}
	if got := kindsAs(t, s, "WhitelistCheck", draft.ID, financeAnn); got != "created:keep_draft set:save set:save transition:ask action_run:whitelist.check set transition:confirmed" {
		t.Errorf("the events of the check: %s", got)
	}

	// ask makes a check too, straight into asked: the actions of the
	// entry run at the making (item 4).
	made, err := s.Create(ctx, "WhitelistCheck", question("11"), As(financeAnn), Making("ASK"), WithID("check-2"))
	if err != nil || made.ID != "check-2" || made.State != "asked" || made.Version != 1 {
		t.Fatalf("made by ask: %v, %s", err, dump(made))
	}
	events, _ = s.Events(ctx, "WhitelistCheck", "check-2", As(financeAnn))
	if len(events) != 1 || events[0].Name != "ask" || events[0].ToState != "asked" {
		t.Errorf("the event of a making by ask: %s", dump(events))
	}
	drain(t, s, 1)
	if got, _ := s.Get(ctx, "WhitelistCheck", "check-2", As(financeAnn)); got.State != "not_on_the_list" || got.Values["answer"] != "NIE" {
		t.Errorf("the second check after the answer: %s", dump(got))
	}
	// A key names one making: sent again it makes no second document.
	first, err := s.Create(ctx, "WhitelistCheck", question("12"), As(financeAnn), Making("keep_draft"), Key("k-1"))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.Create(ctx, "WhitelistCheck", question("12"), As(financeAnn), Making("keep_draft"), Key("k-1")); err != nil || again.ID != first.ID {
		t.Errorf("the same making sent again: %v, %s", err, dump(again))
	}
	if _, err := s.Create(ctx, "WhitelistCheck", question("12"), As(financeAnn), Making("ask"), Key("k-1")); code(err) != CodeKeyReused {
		t.Errorf("the key of one making under another: %v", err)
	}

	// Several at once, by one making.
	many, err := s.CreateMany(ctx, "WhitelistCheck", []Values{question("13"), question("14")}, As(financeAnn), Making("keep_draft"))
	if err != nil || len(many) != 2 || many[0].State != "draft" || many[1].State != "draft" {
		t.Errorf("a batch by keep_draft: %v, %s", err, dump(many))
	}
	if _, err := s.CreateMany(ctx, "WhitelistCheck", []Values{question("13")}, As(financeAnn)); code(err) != CodeRequired {
		t.Errorf("a batch that names no making: %v", err)
	}
}

// kindsAs is kinds read as a principal who may see the document.
func kindsAs(t *testing.T, s *Store, class, id string, p Principal) string {
	t.Helper()
	events, err := s.Events(context.Background(), class, id, As(p))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		k := e.Kind
		if e.Name != "" {
			k += ":" + e.Name
		}
		out = append(out, k)
	}
	return strings.Join(out, " ")
}

// TestMaking_Preview is item 15: the preview of a class with no document
// answers its makings, and with a transition what that making would do.
func TestMaking_Preview(t *testing.T) {
	s, _, rec := openWhitelist(t, Options{})
	ctx := context.Background()
	listed := func(p *Preview) string {
		var out []string
		for _, m := range p.Makings {
			mark := "+"
			if !m.Enabled {
				mark = "-" + m.Code
			}
			out = append(out, m.Name+">"+m.To+mark)
		}
		return strings.Join(out, " ")
	}
	// The class before any making: the values as typed, no state, and
	// the makings that are open.
	p, err := s.Preview(ctx, "WhitelistCheck", "", question("10"), "", As(financeAnn))
	if err != nil {
		t.Fatal(err)
	}
	if p.Document.State != "" || p.Document.Values["nip"] != "525-000-81-98" || len(p.Errors) != 0 || len(p.Path) != 0 || len(p.Transitions) != 0 || len(p.Rules) != 0 {
		t.Errorf("the preview of the class before a making: %s", dump(p))
	}
	if got := listed(p); got != "keep_draft>draft+ ask>asked+" {
		t.Errorf("the makings finance is offered: %s", got)
	}
	if p, err = s.Preview(ctx, "WhitelistCheck", "", question("10"), "", As(salesBob)); err != nil || listed(p) != "keep_draft>draft-forbidden ask>asked-forbidden" {
		t.Errorf("the makings sales is offered: %v, %s", err, dump(p))
	}
	// A value that is missing is told, as a preview tells it.
	if p, err = s.Preview(ctx, "WhitelistCheck", "", Values{"account": "10"}, "", As(financeAnn)); err != nil || len(p.Errors) != 2 || p.Errors[0].Code != CodeRequired {
		t.Errorf("the preview of half a question: %v, %s", err, dump(p))
	}
	// With the making: what it would do, the actions of the entry among
	// it, and nothing stored or sent.
	p, err = s.Preview(ctx, "WhitelistCheck", "", question("10"), "ask", As(financeAnn))
	if err != nil {
		t.Fatal(err)
	}
	if p.Document.State != "asked" || strings.Join(p.Path, ">") != "asked" || len(p.Rules) != 1 || !p.Rules[0].Ran || len(p.Rules[0].Actions) != 2 || listed(p) != "keep_draft>draft+ ask>asked+" {
		t.Errorf("the preview of a making by ask: %s", dump(p))
	}
	if p, err = s.Preview(ctx, "WhitelistCheck", "", question("10"), "keep_draft", As(financeAnn)); err != nil || p.Document.State != "draft" || len(p.Rules) != 0 || states(p.Transitions) != "ask+ save+" {
		t.Errorf("the preview of a making by keep_draft: %v, %s", err, dump(p))
	}
	if _, err := s.Preview(ctx, "WhitelistCheck", "", question("10"), "correct", As(financeAnn)); code(err) != CodeUnknownTransition {
		t.Errorf("the preview of a making that is none: %v", err)
	}
	if docs, _ := s.Query(ctx, Filter{Class: "WhitelistCheck"}, asSetup, Reason("the test counts")); len(docs) != 0 || len(rec.take()) != 0 {
		t.Errorf("the previews stored %d documents", len(docs))
	}
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 0 {
		t.Errorf("the previews queued %d actions, %v", n, err)
	}
	// The preview of a move that stays answers the document where it is.
	draft, err := s.Create(ctx, "WhitelistCheck", question("10"), As(financeAnn), Making("keep_draft"))
	if err != nil {
		t.Fatal(err)
	}
	if p, err = s.Preview(ctx, "WhitelistCheck", draft.ID, Values{"account": "20"}, "save", As(financeAnn)); err != nil || p.Document.State != "draft" || p.Document.Version != 2 || strings.Join(p.Path, ">") != "draft" || len(p.Makings) != 0 {
		t.Errorf("the preview of a save: %v, %s", err, dump(p))
	}
	// A look at a document, a preview that gives no value, is no save
	// in any state.
	if _, err := s.Transition(ctx, "WhitelistCheck", draft.ID, "ask", nil, As(financeAnn)); err != nil {
		t.Fatal(err)
	}
	if p, err = s.Preview(ctx, "WhitelistCheck", draft.ID, nil, "", As(financeAnn)); err != nil || p.Document.State != "asked" || p.Document.Version != 2 {
		t.Errorf("a look at a document in a state without a save: %v, %s", err, dump(p))
	}
	// A draft of the class is previewed by its makings too.
	p, err = s.PreviewDraft(ctx, []byte(whitelistCheck), "", question("10"), "keep_draft", designing(financeAnn))
	if err != nil || p.Document.State != "draft" || listed(p) != "keep_draft>draft+ ask>asked+" {
		t.Errorf("the preview of a draft of the class: %v, %s", err, dump(p))
	}
}

// TestMaking_AcrossAReopeningAndAChange holds the definition to what it
// was after the database is closed and opened, and to the class as it is
// defined again: a making the class no longer has is none.
func TestMaking_AcrossAReopeningAndAChange(t *testing.T) {
	s, path, rec := openWhitelist(t, Options{})
	ctx := context.Background()
	first, err := s.Create(ctx, "WhitelistCheck", question("10"), As(financeAnn), Making("keep_draft"))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path, Options{Outbox: OutboxOptions{Manual: true}, Actions: map[string]ActionFunc{"whitelist.check": rec.fn}, Now: (&clock{now: start}).Now})
	if err != nil {
		t.Fatal(err)
	}
	// The store open at the end is the one closed: it is opened once
	// more below.
	defer func() { s.Close() }()
	if doc, err := s.Transition(ctx, "WhitelistCheck", first.ID, "save", Values{"account": "20"}, As(financeAnn)); err != nil || doc.Version != 2 || doc.State != "draft" {
		t.Fatalf("a save after the database opened again: %v, %s", err, dump(doc))
	}
	if doc, err := s.Create(ctx, "WhitelistCheck", question("11"), As(financeAnn), Making("ask")); err != nil || doc.State != "asked" {
		t.Fatalf("a making after the database opened again: %v, %s", err, dump(doc))
	}
	// The class defined again: ask only leaves draft now, the save is
	// gone, and the class names an initial state.
	changed := strings.NewReplacer(`"from": ["start", "draft"], "to": "asked"`, `"from": "draft", "to": "asked"`,
		`    {"name": "save", "label": "Save", "from": "draft",
     "description": "Stores what was typed. The check stays a draft."},
`, ``, `"save": "INGROUP(\"finance\")",`, ``, `"states": {
    "list"`, `"states": {
    "initial": "draft", "list"`).Replace(whitelistCheck)
	if changed == whitelistCheck {
		t.Fatal("the class was not changed")
	}
	cls, err := s.DefineClass(ctx, []byte(changed), asSetup)
	if err != nil || cls.Version != 2 {
		t.Fatalf("the class defined again: %v", err)
	}
	if _, err := s.Create(ctx, "WhitelistCheck", question("12"), As(financeAnn), Making("ask")); code(err) != CodeUnknownTransition {
		t.Errorf("a making the class no longer has: %v", err)
	}
	// It has create now, with no line of its own: the create rule, which
	// it leaves out, lets nobody through.
	if _, err := s.Create(ctx, "WhitelistCheck", question("12"), As(financeAnn)); code(err) != CodeForbidden {
		t.Errorf("create by the create rule the class leaves out: %v", err)
	}
	// The save is the command set again, which the class closes.
	if _, err := s.Transition(ctx, "WhitelistCheck", first.ID, "save", Values{"account": "30"}, As(financeAnn)); code(err) != CodeUnknownTransition {
		t.Errorf("a save the class no longer writes: %v", err)
	}
	if _, err := s.Set(ctx, "WhitelistCheck", first.ID, Values{"account": "30"}, As(financeAnn)); code(err) != CodeForbidden {
		t.Errorf("a set the class closes: %v", err)
	}
	s.Close()
	again, err := Open(path, Options{Outbox: OutboxOptions{Manual: true}, Now: (&clock{now: start}).Now})
	if err != nil {
		t.Fatalf("the database with both versions of the class opens again: %v", err)
	}
	s = again
	if doc, err := s.Get(ctx, "WhitelistCheck", first.ID, As(financeAnn)); err != nil || doc.Values["account"] != "20" {
		t.Errorf("the draft made by the first version: %v, %s", err, dump(doc))
	}
}

// makingFlow has the making create written, with a caption and a guard,
// a making of its own into another state with a value brought before its
// guard, and the actions of each written into a trail: m for the
// making's own, c for those of every making, e for the entry.
const makingFlow = `{"name": "Order", "variables": {
  "a": {"type": "int", "default": "0"}, "trail": {"type": "text", "default": "\"\""},
  "seen": {"type": "int", "formula": "a * 2", "mode": "triggered", "on": ["before:send_now"]},
  "stamp": {"type": "int", "formula": "a + 100", "mode": "triggered", "on": ["transition:create"]}},
 "states": {"initial": "draft", "list": ["draft", "sent"]},
 "transitions": [
   {"name": "create", "label": "Add", "from": "start", "to": "draft", "guard": "a >= 0"},
   {"name": "send_now", "from": "start", "to": "sent", "guard": "seen > 5"},
   {"name": "send", "from": "draft", "to": "sent"}],
 "rules": [
   {"on": "enter", "state": "sent", "do": [{"action": "set", "values": {"trail": "trail & \"e\""}}]},
   {"on": "create", "do": [{"action": "set", "values": {"trail": "trail & \"c\""}}]},
   {"on": "transition", "name": "send_now", "do": [{"action": "set", "values": {"trail": "trail & \"m\""}}]},
   {"on": "transition", "name": "create", "do": [{"action": "set", "values": {"trail": "trail & \"M\""}}]}],
 "access": {"read": "TRUE", "create": "INGROUP(\"sales\")", "update": "TRUE", "delete": "TRUE", "transition": {"send_now": "INGROUP(\"finance\")"}},
 "rights": {"start": {"a": {"write": "TRUE"}, "*": {"write": "FALSE"}}, "draft": {"a": {"write": "FALSE"}}}}`

// TestMaking_ItsOrderAndItsRules is items 4, 5, 7 and 14 on a class that
// writes create and a making beside it.
func TestMaking_ItsOrderAndItsRules(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.DefineClass(ctx, []byte(makingFlow), asSetup); err != nil {
		t.Fatal(err)
	}
	// The create the class writes is the one a create takes that names
	// none (item 5): its guard, its own actions first, then those of
	// every making. It has no line of its own, and asks the create rule.
	doc, err := s.Create(ctx, "Order", Values{"a": 1}, As(salesBob))
	if err != nil || doc.State != "draft" || doc.Values["trail"] != "Mc" || doc.Values["stamp"] != "101" || doc.Values["seen"] != nil {
		t.Fatalf("made by the create the class writes: %v, %s", err, dump(doc))
	}
	if got := kinds(t, s, "Order", doc.ID); got != "created:create" {
		t.Errorf("its event: %s", got)
	}
	var e *Error
	if _, err := s.Create(ctx, "Order", Values{"a": -1}, As(salesBob), Making("create")); !errors.As(err, &e) || e.Code != CodeGuardFalse || !strings.Contains(e.Message, "the document it would make in draft") {
		t.Errorf("the guard of a making: %v", err)
	}
	if _, err := s.Create(ctx, "Order", Values{"a": 1}, As(financeAnn)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Path != "/access/create" {
		t.Errorf("a making without a line asks the create rule: %v", err)
	}
	// The row of start says what may be given at a making, and the row
	// of the state what may be changed after it (item 7).
	if _, err := s.Create(ctx, "Order", Values{"a": 1, "trail": "x"}, As(salesBob)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "trail" || strings.Contains(e.Message, "while the document is in") {
		t.Errorf("a value the row of start closes: %v", err)
	}
	if _, err := s.Set(ctx, "Order", doc.ID, Values{"a": 2}, As(salesBob)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "a" {
		t.Errorf("a value the row of draft closes: %v", err)
	}
	// send_now has its line and its guard, over a value brought before
	// the guard; its own actions, those of every making, the entry's.
	sent, err := s.Create(ctx, "Order", Values{"a": 3}, As(financeAnn), Making("send_now"))
	if err != nil || sent.State != "sent" || sent.Values["trail"] != "mce" || sent.Values["seen"] != "6" || sent.Values["stamp"] != nil || sent.Computed["seen"].Version != 1 {
		t.Fatalf("made by send_now: %v, %s", err, dump(sent))
	}
	if _, err := s.Create(ctx, "Order", Values{"a": 1}, As(financeAnn), Making("send_now")); !errors.As(err, &e) || e.Code != CodeGuardFalse || e.Brought == nil || (*e.Brought)["seen"] != "2" {
		t.Errorf("the guard of send_now over what was brought: %v, %+v", err, e)
	}
	if _, err := s.Create(ctx, "Order", Values{"a": 3}, As(salesBob), Making("send_now")); !errors.As(err, &e) || e.Code != CodeForbidden || e.Path != "/access/transition/send_now" || !strings.Contains(e.Message, "make a document of Order by send_now") {
		t.Errorf("sales takes the making of finance: %v", err)
	}
	// A content administrator gets past the line of a making with a
	// reason, as past any rule.
	if _, err := s.Create(ctx, "Order", Values{"a": 3}, As(root), Making("send_now")); code(err) != CodeReasonRequired {
		t.Errorf("a content administrator past the line without a reason: %v", err)
	}
	if doc, err := s.Create(ctx, "Order", Values{"a": 3}, As(root), Making("send_now"), Reason("the test")); err != nil || doc.State != "sent" {
		t.Errorf("a content administrator past the line: %v", err)
	} else if ev, _ := s.Events(ctx, "Order", doc.ID); len(ev) != 1 || ev[0].Override != "/access/transition/send_now" {
		t.Errorf("the override the event keeps: %s", dump(ev))
	}
	// The preview lists both, each over the document as it would be: the
	// guard of send_now reads a value brought for it alone.
	p, err := s.Preview(ctx, "Order", "", Values{"a": 3}, "", As(financeAnn))
	if err != nil || len(p.Makings) != 2 || p.Makings[0].Name != "create" || p.Makings[0].Code != CodeForbidden || !p.Makings[1].Enabled || p.Makings[1].To != "sent" {
		t.Errorf("the makings of the preview: %v, %s", err, dump(p))
	}
	if p, err = s.Preview(ctx, "Order", "", Values{"a": 1}, "", As(financeAnn)); err != nil || p.Makings[1].Code != CodeGuardFalse {
		t.Errorf("a making whose guard does not hold, in the preview: %v, %s", err, dump(p))
	}
}

// TestMaking_AClassOfToday holds a class that writes no making to what
// it did: create into its initial state, with no name on its event, by
// the create rule and the row of its state.
func TestMaking_AClassOfToday(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	const today = `{"name": "Note2", "variables": {"text": {"type": "text"}, "trail": {"type": "text", "default": "\"\""}},
 "states": {"initial": "kept", "list": ["kept", "filed"]}, "transitions": [{"name": "file", "from": "kept", "to": "filed"}],
 "rules": [{"on": "create", "do": [{"action": "set", "values": {"trail": "trail & \"c\""}}]}, {"on": "enter", "state": "kept", "do": [{"action": "set", "values": {"trail": "trail & \"e\""}}]}],
 "access": {"read": "TRUE", "create": "INGROUP(\"sales\")", "update": "INGROUP(\"sales\")", "delete": "TRUE"},
 "rights": {"kept": {"trail": {"write": "FALSE"}}}}`
	if _, err := s.DefineClass(ctx, []byte(today), asSetup); err != nil {
		t.Fatal(err)
	}
	for _, opts := range [][]Option{{As(salesBob)}, {As(salesBob), Making("create")}, {As(salesBob), Making("CREATE")}} {
		doc, err := s.Create(ctx, "Note2", Values{"text": "t"}, opts...)
		if err != nil || doc.State != "kept" || doc.Values["trail"] != "ce" {
			t.Fatalf("a create of a class of today: %v, %s", err, dump(doc))
		}
		if got := kinds(t, s, "Note2", doc.ID); got != "created" {
			t.Errorf("the event of create names no move, as before: %s", got)
		}
	}
	var e *Error
	if _, err := s.Create(ctx, "Note2", Values{"text": "t"}, As(salesBob), Making("file")); !errors.As(err, &e) || e.Code != CodeUnknownTransition || !strings.Contains(e.Hint, "the makings of Note2: create") {
		t.Errorf("a transition that makes nothing: %v", err)
	}
	if _, err := s.Create(ctx, "Note2", Values{"text": "t"}, As(financeAnn)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Path != "/access/create" {
		t.Errorf("who may create: %v", err)
	}
	// With no row for start, a making asks the row of its state.
	if _, err := s.Create(ctx, "Note2", Values{"trail": "x"}, As(salesBob)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "trail" || !strings.Contains(e.Message, "while the document is in kept") {
		t.Errorf("the row of the state at a making: %v", err)
	}
	// Its preview answers the one making it has, and the set it always
	// had saves it, with an event that names no move.
	p, err := s.Preview(ctx, "Note2", "", Values{"text": "t"}, "", As(salesBob))
	if err != nil || p.Document.State != "kept" || len(p.Makings) != 1 || p.Makings[0].Name != model.MoveCreate || p.Makings[0].To != "kept" || !p.Makings[0].Enabled {
		t.Errorf("the preview of a class of today: %v, %s", err, dump(p))
	}
	if p, err = s.Preview(ctx, "Note2", "", Values{"text": "t"}, "", As(financeAnn)); err != nil || p.Makings[0].Enabled || p.Makings[0].Code != CodeForbidden {
		t.Errorf("the preview for one who may not create: %v, %s", err, dump(p))
	}
	doc, _ := s.Create(ctx, "Note2", Values{"text": "t"}, As(salesBob))
	if _, err := s.Set(ctx, "Note2", doc.ID, Values{"text": "u"}, As(salesBob)); err != nil {
		t.Fatal(err)
	}
	if got := kinds(t, s, "Note2", doc.ID); got != "created set" {
		t.Errorf("the events of a create and a set of today: %s", got)
	}
	// The name save is no transition of the class, by the command
	// transition: set is how it is saved.
	if _, err := s.Transition(ctx, "Note2", doc.ID, "save", Values{"text": "v"}, As(salesBob)); code(err) != CodeUnknownTransition {
		t.Errorf("save by the command transition in a class that writes none: %v", err)
	}
}

// stayFlow has a move that stays in two states, beside a move from a
// state into itself, a timer of the state, an automatic transition, and
// the actions of each written into counters.
const stayFlow = `{"name": "Memo", "variables": {
  "text": {"type": "text"}, "amount": {"type": "int", "default": "0"},
  "entered": {"type": "int", "default": "0"}, "left": {"type": "int", "default": "0"}, "noted": {"type": "int", "default": "0"}, "changed": {"type": "int", "default": "0"},
  "last": {"type": "int", "formula": "amount + 1", "mode": "triggered", "on": ["transition:note"]},
  "editor": {"type": "text", "formula": "LASTEDITOR(\"draft\")", "mode": "triggered", "on": ["transition:note"]},
  "entries": {"type": "number", "formula": "ENTRIES(\"draft\")", "mode": "triggered", "on": ["transition:note"]}},
 "states": {"initial": "draft", "list": ["draft", "review", "old"]},
 "transitions": [
   {"name": "note", "label": "Note", "from": ["draft", "review"], "guard": "amount >= 0"},
   {"name": "bump", "from": "draft", "to": "draft"},
   {"name": "big", "automatic": true, "from": "draft", "to": "review", "guard": "amount > 100"},
   {"name": "age", "from": "draft", "to": "old", "after": "1h"}],
 "rules": [
   {"on": "enter", "state": "draft", "do": [{"action": "set", "values": {"entered": "entered + 1"}}]},
   {"on": "exit", "state": "draft", "do": [{"action": "set", "values": {"left": "left + 1"}}]},
   {"on": "transition", "name": "note", "do": [{"action": "set", "values": {"noted": "noted + 1"}}]},
   {"on": "values_change", "variables": ["text"], "do": [{"action": "set", "values": {"changed": "changed + 1"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "FALSE", "delete": "TRUE", "transition": {"note": "INGROUP(\"sales\")", "bump": "TRUE"}},
 "rights": {"*": {"text": {"write": ["sales"]}, "amount": {"write": ["sales"]}}, "review": {"amount": {"write": "FALSE"}}}}`

// TestStaying is items 8, 9, 11 and 13: a move that stays stores its
// values in a commit like any other, leaves no state and enters none,
// and the stay it was taken in goes on.
func TestStaying(t *testing.T) {
	cl := &still{now: dueDay}
	s, _ := openStore(t, Options{Now: cl.Now})
	ctx := context.Background()
	if _, err := s.DefineClass(ctx, []byte(stayFlow), asSetup); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Create(ctx, "Memo", Values{"text": "a"}, As(salesBob))
	if err != nil {
		t.Fatal(err)
	}
	same := func(what string, want ...string) {
		t.Helper()
		if got := wakes(t, s, "Memo", doc.ID, dueDay); strings.Join(got, "; ") != strings.Join(want, "; ") {
			t.Errorf("%s: the wake-ups are %q, want %q", what, got, want)
		}
	}
	same("after the create", "/transitions/3 pending bob +3600")

	// Ten minutes on, the note: a version, the move's own actions and
	// those of the value it changed, and no leaving or entering.
	cl.add(10 * time.Minute)
	noted, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"text": "b"}, As(salesCid))
	if err != nil {
		t.Fatal(err)
	}
	v := noted.Values
	if noted.State != "draft" || noted.Version != 2 || v["text"] != "b" || v["entered"] != "1" || v["left"] != "0" || v["noted"] != "1" || v["changed"] != "1" || v["last"] != "1" {
		t.Fatalf("the memo after a note: %s", dump(noted))
	}
	if noted.StateEnteredAt != dueDay.Unix() || noted.StateEnteredBy != "bob" || noted.UpdatedAt != dueDay.Unix()+600 || noted.UpdatedBy != "cid" {
		t.Errorf("the stay goes on, and the version is new: %s", dump(noted))
	}
	// A change and no entry, for the functions of a document's life
	// (item 13): Cid changed it in draft, and it entered draft once.
	if v["editor"] != "cid" || v["entries"] != float64(1) {
		t.Errorf("the life of the memo counts the note as a change and as no entry: %s", dump(noted))
	}
	same("after the note", "/transitions/3 pending bob +3600")
	events, _ := s.Events(ctx, "Memo", doc.ID)
	if got := kinds(t, s, "Memo", doc.ID); got != "created set:note" || events[1].FromState != "" || events[1].ToState != "" || events[1].Origin != "" || events[1].BeforeVersion != 1 || events[1].AfterVersion != 2 {
		t.Errorf("the event of a move that stays: %s, %s", got, dump(events[1]))
	}

	// Taken with nothing changed it is still a commit (item 8).
	again, err := s.Transition(ctx, "Memo", doc.ID, "note", nil, As(salesBob))
	if err != nil || again.Version != 3 || again.Values["noted"] != "2" || again.Values["changed"] != "1" {
		t.Fatalf("a note that changes nothing: %v, %s", err, dump(again))
	}
	// Sent again with its key it is one commit.
	keyed, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"text": "c"}, As(salesBob), Key("note-1"))
	if err != nil || keyed.Version != 4 {
		t.Fatal(err, dump(keyed))
	}
	if twice, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"text": "c"}, As(salesBob), Key("note-1")); err != nil || twice.Version != 4 {
		t.Errorf("the same note sent again: %v, %s", err, dump(twice))
	}

	// What refuses it: who may, its guard, the rights of the state, and
	// a version that moved on.
	var e *Error
	if _, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"text": "x"}, As(financeAnn)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Path != "/access/transition/note" {
		t.Errorf("finance takes the note of sales: %v", err)
	}
	if _, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"amount": -1}, As(salesBob)); code(err) != CodeGuardFalse {
		t.Errorf("a note its guard refuses: %v", err)
	}
	if _, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"text": "x"}, As(salesBob), Saw(2)); code(err) != CodeStaleVersion {
		t.Errorf("a note on a version that moved on: %v", err)
	}
	// The command set is closed, and the class writes no save: only the
	// moves it writes store anything (item 10).
	if _, err := s.Set(ctx, "Memo", doc.ID, Values{"text": "x"}, As(salesBob)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Path != "/access/update" {
		t.Errorf("a set the class closes: %v", err)
	}
	if got, _ := s.Get(ctx, "Memo", doc.ID); got.Version != 4 || got.Values["text"] != "c" {
		t.Fatalf("the refusals changed the memo: %s", dump(got))
	}

	// A move from the state into itself is no move that stays: it leaves
	// and enters, and its stay begins anew (ADR-0047).
	cl.add(10 * time.Minute)
	bumped, err := s.Transition(ctx, "Memo", doc.ID, "bump", nil, As(salesBob))
	if err != nil || bumped.Values["entered"] != "2" || bumped.Values["left"] != "1" || bumped.StateEnteredAt != dueDay.Unix()+1200 {
		t.Fatalf("a move into the same state: %v, %s", err, dump(bumped))
	}
	// The wake-up of the stay that ended waits for its moment still, and
	// does nothing then.
	same("after the bump", "/transitions/3 pending bob +3600", "/transitions/3 pending bob +4800")

	// A note in the middle of the new stay does not move its timer, which
	// fires an hour after the bump.
	cl.add(50 * time.Minute)
	if _, err := s.Transition(ctx, "Memo", doc.ID, "note", Values{"text": "d"}, As(salesBob)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, "Memo", doc.ID); got.State != "draft" {
		t.Fatalf("a note fired a timer that had not come: %s", dump(got))
	}
	cl.add(11 * time.Minute)
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 2 {
		t.Fatalf("the drain: %d, %v", n, err)
	}
	if got, _ := s.Get(ctx, "Memo", doc.ID); got.State != "old" {
		t.Errorf("the timer of the stay, counted from the bump and not from the note: %s", dump(got))
	}

	// After a move that stays the automatic transitions are looked at
	// (item 8), and the preview says the same.
	second, _ := s.Create(ctx, "Memo", Values{"text": "a"}, As(salesBob))
	p, err := s.Preview(ctx, "Memo", second.ID, Values{"amount": 500}, "note", As(salesBob))
	if err != nil || strings.Join(p.Path, ">") != "draft>review" || p.Document.State != "review" {
		t.Errorf("the preview of a note that an automatic transition follows: %v, %s", err, dump(p))
	}
	moved, err := s.Transition(ctx, "Memo", second.ID, "note", Values{"amount": 500}, As(salesBob))
	if err != nil || moved.State != "review" || moved.Version != 3 || moved.Values["left"] != "1" {
		t.Fatalf("a note that an automatic transition follows: %v, %s", err, dump(moved))
	}
	if got := kinds(t, s, "Memo", second.ID); got != "created set:note transition:big" {
		t.Errorf("its events: %s", got)
	}
	// The move stays in review too, by the rights of that state.
	if doc, err := s.Transition(ctx, "Memo", second.ID, "note", Values{"text": "r"}, As(salesBob)); err != nil || doc.State != "review" || doc.Values["text"] != "r" {
		t.Errorf("a note in review: %v, %s", err, dump(doc))
	}
	if _, err := s.Transition(ctx, "Memo", second.ID, "note", Values{"amount": 1}, As(salesBob)); !errors.As(err, &e) || e.Code != CodeForbidden || e.Variable != "amount" {
		t.Errorf("a note that carries a value the rights of review close: %v", err)
	}
	// The listing of a document's transitions shows the move, with no
	// state it leads to; a batch takes it for many documents.
	list, err := s.Transitions(ctx, "Memo", second.ID, As(salesBob))
	if err != nil || len(list) != 1 || list[0].Name != "note" || list[0].To != "" || !list[0].Enabled {
		t.Errorf("the transitions of a memo in review: %v, %s", err, dump(list))
	}
	third, _ := s.Create(ctx, "Memo", Values{"text": "a"}, As(salesBob))
	out, err := s.TransitionMany(ctx, "Memo", "note", []string{second.ID, third.ID}, Values{"text": "many"}, As(salesBob))
	if err != nil || len(out) != 2 || out[0].Refusal != nil || out[1].Refusal != nil || out[0].Document.State != "review" || out[1].Document.State != "draft" {
		t.Errorf("a batch of notes: %v, %s", err, dump(out))
	}
}

// payment makes a check of its account by itself, when it is large, and
// on the clock, three days after it is planned (ADR-0131, item 6): the
// words automatic and after stand on the moves of the document that
// exists, and an action on the state they lead to names the making.
const payment = `{"name": "Payment", "variables": {
  "nip": {"type": "text", "required": true}, "account": {"type": "text", "required": true},
  "amount": {"type": "money", "scale": 2, "required": true}, "pay_day": {"type": "date", "required": true}},
 "states": {"initial": "planned", "list": ["planned", "checking", "paid"], "final": ["paid"]},
 "transitions": [
   {"name": "large", "label": "Large payment", "automatic": true, "from": "planned", "to": "checking", "guard": "amount >= 15000"},
   {"name": "due", "label": "Due", "from": "planned", "to": "checking", "after": "3d"},
   {"name": "pay", "label": "Pay", "from": "checking", "to": "paid"}],
 "rules": [
   {"on": "enter", "state": "checking", "do": [
     {"action": "create", "class": "WhitelistCheck", "id": "\"check-of-\" & ID()", "transition": "ask",
      "values": {"nip": "nip", "account": "account", "day": "pay_day"}}]}],
 "access": {"read": "INGROUP(\"finance\")", "create": "INGROUP(\"finance\")", "update": "INGROUP(\"finance\")", "delete": "FALSE"}}`

// TestMaking_ByAnotherDocument is a document made by another one, by
// itself and on the clock, as the person whose move set it off.
func TestMaking_ByAnotherDocument(t *testing.T) {
	cl := &still{now: dueDay}
	s, _, _ := openWhitelist(t, Options{Now: cl.Now})
	ctx := context.Background()
	if _, err := s.DefineClass(ctx, []byte(payment), asSetup); err != nil {
		t.Fatal(err)
	}
	plan := func(id, amount, account string) {
		t.Helper()
		if _, err := s.Create(ctx, "Payment", Values{"nip": "525-000-81-98", "account": account, "amount": amount, "pay_day": "2026-12-24"}, As(financeAnn), WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	// A large payment moves itself, and the action on the state it
	// enters makes its check by ask.
	plan("big", "20000.00 PLN", "10")
	if got := kindsAs(t, s, "Payment", "big", financeAnn); got != "created transition:large" {
		t.Fatalf("the large payment: %s", got)
	}
	if _, err := s.Get(ctx, "WhitelistCheck", "check-of-big", As(financeAnn)); code(err) != CodeUnknownDocument {
		t.Fatalf("the check is made before the worker ran: %v", err)
	}
	// The drain runs the create, and the call the new check queued.
	drain(t, s, 2)
	check, err := s.Get(ctx, "WhitelistCheck", "check-of-big", As(financeAnn))
	if err != nil || check.State != "on_the_list" || check.CreatedBy != "ann" || check.Values["account"] != "10" {
		t.Fatalf("the check the large payment made: %v, %s", err, dump(check))
	}
	if got := kindsAs(t, s, "WhitelistCheck", "check-of-big", financeAnn); got != "created:ask action_run:whitelist.check set transition:confirmed" {
		t.Errorf("the events of the check: %s", got)
	}
	events, _ := s.Events(ctx, "WhitelistCheck", "check-of-big", As(financeAnn))
	if events[0].Kind != EventCreated || events[0].ToState != "asked" || events[0].Origin != OriginAction || events[0].ActorID != "ann" || events[0].AfterVersion != 1 {
		t.Errorf("the event of a making by an action: %s", dump(events[0]))
	}

	// A small one waits, and three days on the clock moves it, as Ann,
	// who planned it: the same action, the same making.
	plan("small", "500.00 PLN", "11")
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 0 {
		t.Fatalf("something was due before its time: %d, %v", n, err)
	}
	if _, err := s.Get(ctx, "WhitelistCheck", "check-of-small", As(financeAnn)); code(err) != CodeUnknownDocument {
		t.Fatalf("the small payment has a check before its time: %v", err)
	}
	cl.add(3*24*time.Hour + time.Minute)
	// The wake-up, the create it set off, and the call of the new check.
	drain(t, s, 3)
	if got := kindsAs(t, s, "Payment", "small", financeAnn); got != "created transition:due action_run:create" {
		t.Fatalf("the small payment: %s", got)
	}
	if events, _ := s.Events(ctx, "Payment", "small", As(financeAnn)); events[1].Origin != OriginTimer || events[1].ActorID != "ann" {
		t.Errorf("the move the clock made: %s", dump(events[1]))
	}
	check, err = s.Get(ctx, "WhitelistCheck", "check-of-small", As(financeAnn))
	if err != nil || check.State != "not_on_the_list" || check.CreatedBy != "ann" {
		t.Fatalf("the check the clock made: %v, %s", err, dump(check))
	}
	if got := kindsAs(t, s, "WhitelistCheck", "check-of-small", financeAnn); got != "created:ask action_run:whitelist.check set transition:denied" {
		t.Errorf("the events of the check the clock made: %s", got)
	}

	// An action that names no making, of a class that has no create, is
	// refused when its class is defined (item 12).
	unnamed := strings.Replace(strings.Replace(payment, `"transition": "ask",`, ``, 1), `"name": "Payment"`, `"name": "Payment2"`, 1)
	var diags model.Diagnostics
	if _, err := s.DefineClass(ctx, []byte(unnamed), asSetup); !errors.As(err, &diags) || !diags.Has(model.CodeMissing) || !strings.Contains(diags.Error(), "/rules/0/do/0/transition") {
		t.Errorf("a create that names no making: %v", err)
	}
	// The class of the check may not be defined again without the making
	// the payment's action names: a redefinition may not break a rule of
	// another class (ADR-0044).
	changed := strings.Replace(whitelistCheck, `"from": ["start", "draft"], "to": "asked"`, `"from": "draft", "to": "asked"`, 1)
	if _, err := s.DefineClass(ctx, []byte(changed), asSetup); !errors.As(err, &diags) || !diags.Has(model.CodeNotAllowed) || !strings.Contains(err.Error(), "Payment") || !strings.Contains(err.Error(), `no making "ask"`) {
		t.Errorf("the class of the check defined again without the making an action names: %v", err)
	}
}

// TestMaking_TheFlow is what the flow of a class shows of its makings
// and of its moves that stay, and that each of its numbers opens to its
// documents.
func TestMaking_TheFlow(t *testing.T) {
	s, _, _ := openWhitelist(t, Options{})
	ctx := context.Background()
	for i, making := range []string{"keep_draft", "keep_draft", "ask"} {
		if _, err := s.Create(ctx, "WhitelistCheck", question(fmt.Sprint(10+i)), As(financeAnn), Making(making), WithID(fmt.Sprintf("c-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Transition(ctx, "WhitelistCheck", "c-0", "save", Values{"account": "99"}, As(financeAnn)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "WhitelistCheck", "c-0", "ask", nil, As(financeAnn)); err != nil {
		t.Fatal(err)
	}
	f, err := s.Flow(ctx, "WhitelistCheck", FlowPeriod{}, As(financeAnn))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tr := range f.Transitions {
		got = append(got, fmt.Sprintf("%s %s>%s %d", tr.Name, tr.From, tr.To, tr.Moves))
	}
	// A making from start, a move that stays with no state it leads to
	// and no moves, and neither create nor save: the class has no
	// initial state, writes its save and closes set.
	want := "keep_draft start>draft 2; ask start>asked 1; ask draft>asked 1; save draft> 0; confirmed asked>on_the_list 0; denied asked>not_on_the_list 0; no_answer asked>failed 0; correct failed>draft 0; ask_again failed>asked 0"
	if strings.Join(got, "; ") != want {
		t.Errorf("the transitions of the flow:\n%s\nwant\n%s", strings.Join(got, "; "), want)
	}
	if f.Created != 3 {
		t.Errorf("the flow counts %d documents made", f.Created)
	}
	for _, st := range f.States {
		if st.Initial {
			t.Errorf("a class that names no initial state has %s marked as one", st.Name)
		}
	}
	for _, tr := range f.Transitions {
		d, err := s.FlowDocuments(ctx, "WhitelistCheck", FlowPeriod{}, DocumentsAsk{Transition: tr.Name, From: tr.From, To: tr.To}, As(financeAnn))
		if err != nil || d.Count != tr.Moves {
			t.Errorf("%s from %s opens to %v documents, %v; the number is %d", tr.Name, tr.From, d, err, tr.Moves)
		}
	}
	// The listing of a document in draft: the moves it may take, the one
	// that stays among them.
	list, err := s.Transitions(ctx, "WhitelistCheck", "c-1", As(financeAnn))
	if err != nil || states(list) != "ask+ save+" || list[1].To != "" {
		t.Errorf("the transitions of a draft: %v, %s", err, dump(list))
	}
}

// TestMaking_ByAnInlet is the way in for messages (ADR-0065) naming the
// making its create takes (ADR-0131, item 12): the message of a shop
// files an order at once, or keeps it as a draft, by the inlet it comes
// through.
func TestMaking_ByAnInlet(t *testing.T) {
	ctx := context.Background()
	s := bankDatabase(t, Options{Inbound: true, Secrets: func(_ context.Context, connection, name string) (string, error) {
		return "the token of the shop", nil
	}})
	if _, err := s.CreateUser(ctx, User{ID: "shop-in", Kind: ActorService, Groups: []string{"orders"}}, machine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(`{
  "name": "ShopOrder",
  "variables": {"item": {"type": "text", "required": true}, "count": {"type": "number"}},
  "states": {"list": ["draft", "filed"]},
  "transitions": [
    {"name": "keep_draft", "from": "start", "to": "draft"},
    {"name": "file", "from": ["start", "draft"], "to": "filed", "guard": "count > 0"}
  ],
  "access": {"read": "TRUE", "update": "FALSE", "delete": "FALSE",
             "transition": {"keep_draft": "INGROUP(\"orders\")", "file": "INGROUP(\"orders\")"}}
}`), olgaBoth); err != nil {
		t.Fatal(err)
	}
	inlet := func(name, transition string) string {
		return `{"name": "` + name + `", "as": "shop-in", "connection": {"name": "shop", "secrets": ["token"]},
 "proof": {"form": "shown", "header": "Authorization", "secret": "token", "prefix": "Bearer "},
 "command": "create", "object": {"class": "ShopOrder", "id": "JSONVALUE(BODY, \"number\")", ` + transition + `"values": {
   "item": "JSONVALUE(BODY, \"item\")", "count": "VALUE(JSONVALUE(BODY, \"count\"))"}}}`
	}
	// An inlet that names no making is refused when it is defined: the
	// class has no create. So is one that names a transition that makes
	// nothing.
	var diags model.Diagnostics
	if _, err := s.DefineInlet(ctx, []byte(inlet("shop.plain", ``)), olgaBoth); !errors.As(err, &diags) || !diags.Has(model.CodeMissing) || !strings.Contains(err.Error(), "keep_draft, file") {
		t.Errorf("an inlet whose create names no making: %v", err)
	}
	if _, err := s.DefineInlet(ctx, []byte(inlet("shop.wrong", `"transition": "nothing", `)), olgaBoth); !errors.As(err, &diags) || !diags.Has(model.CodeUnknownTransition) {
		t.Errorf("an inlet whose create names no making of the class: %v", err)
	}
	for name, making := range map[string]string{"shop.order": "file", "shop.draft": "keep_draft"} {
		if _, err := s.DefineInlet(ctx, []byte(inlet(name, `"transition": "`+making+`", `)), olgaBoth); err != nil {
			t.Fatal(err)
		}
	}
	message := func(body string) *Message {
		return &Message{Headers: map[string]string{"authorization": "Bearer the token of the shop"}, Body: []byte(body), Form: true}
	}
	receipt, err := s.Receive(ctx, "shop.order", message("number=ORD-1&item=a+lamp&count=3"))
	if err != nil || receipt.Document.State != "filed" || receipt.Document.CreatedBy != "shop-in" {
		t.Fatalf("an order filed by the message: %+v, %v", receipt, err)
	}
	if got := kinds(t, s, "ShopOrder", "ORD-1"); got != "created:file" {
		t.Errorf("the event of a making by an inlet: %s", got)
	}
	if receipt, err = s.Receive(ctx, "shop.draft", message("number=ORD-2&item=a+rug")); err != nil || receipt.Document.State != "draft" {
		t.Fatalf("an order kept as a draft by the message: %+v, %v", receipt, err)
	}
	// The guard of the making refuses the message, and the refusal is
	// kept with the making it named.
	if _, err := s.Receive(ctx, "shop.order", message("number=ORD-3&item=a+chair&count=0")); code(err) != CodeGuardFalse {
		t.Errorf("a message the guard of the making refuses: %v", err)
	}
	// What a trial of the inlet says it would send names the making.
	trial, err := s.TryInlet(ctx, "shop.order", nil, message("number=ORD-4&item=a+desk&count=1"), olgaBoth)
	if err != nil || trial.Command != model.InletCreate || trial.Object["transition"] != "file" {
		t.Errorf("the trial of the inlet: %+v, %v", trial, err)
	}
}
