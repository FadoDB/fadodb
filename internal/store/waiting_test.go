package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// waitExpense is written the way a designer writes a class in a screen
// of states: the update rule names the editors of each state, a
// transition without a rule of its own asks it, and the rights of
// submitted leave the approvers the note alone.
const waitExpense = `{
 "name": "Expense", "title": "what", "app": "Expenses",
 "variables": {"what": {"type": "text"}, "amount": {"type": "number"}, "note": {"type": "text"}},
 "states": {"initial": "draft", "list": ["draft", "submitted", "approved", "rejected"], "final": ["approved", "rejected"]},
 "transitions": [
   {"name": "submit", "from": "draft", "to": "submitted", "guard": "amount > 0"},
   {"name": "approve", "from": "submitted", "to": "approved"},
   {"name": "send_back", "from": "submitted", "to": "draft"}
 ],
 "access": {
   "read": "CREATEDBY() = USER() OR INGROUP(\"approvers\")",
   "create": "TRUE",
   "update": "(STATE() = \"draft\" AND CREATEDBY() = USER()) OR (STATE() = \"submitted\" AND INGROUP(\"approvers\"))",
   "delete": "FALSE"
 },
 "rights": {"submitted": {"*": {"write": "FALSE"}, "note": {"write": ["approvers"]}}}
}`

// waitRequest is written the way the guide writes one: the update rule
// names the owner, the rights close a request that was sent, and each
// transition says who may take it. Only a person approves or refuses,
// and whoever acts for the approver may read the request.
const waitRequest = `{
 "name": "Request", "title": "what", "app": "Buying",
 "variables": {"what": {"type": "text"}, "total": {"type": "number"}, "owner": {"type": "text"}, "approver": {"type": "text", "index": true}},
 "states": {"initial": "draft", "list": ["draft", "sent", "bought", "refused"], "final": ["bought", "refused"]},
 "transitions": [
   {"name": "send", "from": "draft", "to": "sent", "guard": "total > 0"},
   {"name": "approve", "from": "sent", "to": "bought"},
   {"name": "refuse", "from": "sent", "to": "refused"}
 ],
 "access": {
   "read": "owner = USER() OR approver = USER() OR approver = ACTINGFOR()",
   "create": "TRUE",
   "update": "owner = USER()",
   "delete": "FALSE",
   "transition": {
     "send": "owner = USER()",
     "approve": "approver = USER() AND USERKIND() = \"person\"",
     "refuse": "approver = USER() AND USERKIND() = \"person\""
   }
 },
 "rights": {"sent": {"*": {"write": "FALSE"}}}
}`

// waitLeave is decided by the approvers and changed by nobody: the
// guard of decide holds once a leave says its days, and a long one is
// read by HR alone.
const waitLeave = `{
 "name": "Leave", "title": "who",
 "variables": {"who": {"type": "text"}, "days": {"type": "number"}},
 "states": {"initial": "asked", "list": ["asked", "decided"], "final": ["decided"]},
 "transitions": [{"name": "decide", "from": "asked", "to": "decided", "guard": "days > 0"}],
 "access": {
   "read": "days <= 30 OR INGROUP(\"hr\")",
   "create": "TRUE",
   "update": "FALSE",
   "delete": "FALSE",
   "transition": {"decide": "INGROUP(\"approvers\")"}
 }
}`

// waitMemo has no states: it stores no documents, so none waits.
const waitMemo = `{"name": "Memo", "variables": {"text": {"type": "text"}},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`

// waitSetting belongs to the engine's own app, as the classes a
// designer's program keeps the server with do: anybody may change a
// setting, and it is no process of anybody's.
const waitSetting = `{"name": "Setting", "app": "System", "variables": {"choice": {"type": "text"}},
 "states": {"initial": "set", "list": ["set"]},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`

var (
	waitJan  = Principal{ID: "jan", Kind: ActorPerson, Groups: []string{"staff"}}
	waitOla  = Principal{ID: "ola", Kind: ActorPerson, Groups: []string{"staff"}}
	waitAnn  = Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"approvers"}}
	waitBob  = Principal{ID: "bob", Kind: ActorPerson, Groups: []string{"approvers"}}
	waitDay  = time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	waitApps = []string{`{"name": "Expenses"}`, `{"name": "Buying"}`}
)

// waitAcme defines the two apps and their classes, and makes the
// documents of the case, an hour apart, so that each entered its state
// at a moment of its own:
//
//	E-1  Jan's expense, a draft with no amount
//	E-2  Jan's expense, a draft
//	E-3  Jan's expense, submitted
//	E-4  Ola's expense, submitted
//	E-5  Ola's expense, approved
//	R-1  Jan's request for Ann, a draft
//	R-2  Jan's request for Ann, sent
//	R-3  Ola's request for Bob, sent
//	R-4  Ola's request for Bob, a draft with no total
//	L-1  Jan's leave of three days
//	L-2  Jan's leave that says no days yet
//	L-3  Jan's leave of sixty days
func waitAcme(t *testing.T, s *Store, clock *still, designer Option) {
	t.Helper()
	ctx := context.Background()
	for _, app := range waitApps {
		if _, err := s.DefineApp(ctx, []byte(app), designer); err != nil {
			t.Fatal(err)
		}
	}
	for _, def := range []string{waitExpense, waitRequest, waitLeave, waitMemo, waitSetting} {
		if _, err := s.DefineClass(ctx, []byte(def), designer); err != nil {
			t.Fatal(err)
		}
	}
	jan, ola, ann := As(waitJan), As(waitOla), As(waitAnn)
	make := func(class, id string, values Values, by Option) {
		t.Helper()
		clock.add(time.Hour)
		if _, err := s.Create(ctx, class, values, by, WithID(id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	move := func(class, id, name string, by Option) {
		t.Helper()
		clock.add(time.Hour)
		if _, err := s.Transition(ctx, class, id, name, nil, by); err != nil {
			t.Fatalf("%s of %s: %v", name, id, err)
		}
	}
	make("Expense", "E-1", Values{"what": "taxi"}, jan)
	make("Expense", "E-2", Values{"what": "hotel", "amount": 100}, jan)
	make("Expense", "E-3", Values{"what": "train", "amount": 50}, jan)
	move("Expense", "E-3", "submit", jan)
	make("Expense", "E-4", Values{"what": "lunch", "amount": 20}, ola)
	move("Expense", "E-4", "submit", ola)
	make("Expense", "E-5", Values{"what": "book", "amount": 30}, ola)
	move("Expense", "E-5", "submit", ola)
	move("Expense", "E-5", "approve", ann)
	make("Request", "R-1", Values{"what": "desk", "total": 10, "owner": "jan", "approver": "ann"}, jan)
	make("Request", "R-2", Values{"what": "chair", "total": 20, "owner": "jan", "approver": "ann"}, jan)
	move("Request", "R-2", "send", jan)
	make("Request", "R-3", Values{"what": "lamp", "total": 30, "owner": "ola", "approver": "bob"}, ola)
	move("Request", "R-3", "send", ola)
	make("Request", "R-4", Values{"what": "plant", "owner": "ola", "approver": "bob"}, ola)
	make("Leave", "L-1", Values{"who": "Jan", "days": 3}, jan)
	make("Leave", "L-2", Values{"who": "Jan"}, jan)
	make("Leave", "L-3", Values{"who": "Jan", "days": 60}, jan)
	make("Setting", "S-1", Values{"choice": "on"}, jan)
}

// waitingOf writes what waits as a test compares it: each document with
// whether it may be changed and its transitions, one whose guard does
// not hold now with a question mark, in the order of the answer.
func waitingOf(w *Waiting) []string {
	out := []string{}
	for _, d := range w.Documents {
		line := d.ID
		if d.Change {
			line += " change"
		}
		names := []string{}
		for _, t := range d.Transitions {
			name := t.Name
			if !t.Enabled {
				name += "?"
			}
			names = append(names, name)
		}
		if len(names) > 0 {
			line += " " + strings.Join(names, ",")
		}
		out = append(out, line)
	}
	return out
}

// counts writes the classes of an answer with how many wait in each.
func counts(w *Waiting) string {
	parts := []string{}
	for _, c := range w.Classes {
		part := fmt.Sprintf("%s/%s=%d", c.App, c.Class, c.Count)
		if c.AtLeast {
			part += "+"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " ")
}

// asTheVM answers what waits for a person as the VM says it, document
// by document, over every document of the classes: what a statement of
// Waiting must find and no more.
func asTheVM(t *testing.T, s *Store, person Principal, classes ...string) []string {
	t.Helper()
	ctx := context.Background()
	out := []string{}
	for _, name := range classes {
		c, e := s.class(name)
		if e != nil {
			t.Fatal(e)
		}
		rows, err := s.SQL(ctx, `SELECT id, state FROM "`+name+`"`, nil, asSetup)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows.Rows {
			id, in := fmt.Sprint(r[0]), fmt.Sprint(r[1])
			if c.cls.States.IsFinal(in) {
				continue
			}
			change, steps, err := s.waitsOne(ctx, c, id, in, person, s.now().Unix())
			if err != nil {
				t.Fatal(err)
			}
			if change || len(steps) > 0 {
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

func idsOf(w *Waiting) []string {
	out := []string{}
	for _, d := range w.Documents {
		out = append(out, d.ID)
	}
	sort.Strings(out)
	return out
}

// What waits for each person of the case, from the lines of the two
// classes alone: a draft for its author, a submitted expense for the
// approvers, a request that was sent for the one it names, and nothing
// that is finished, closed by the rights or of a class without states.
func TestWaiting_TheLinesOfEachClass(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: waitDay}
	o := Options{Now: clock.Now}
	s, path := openStore(t, o)
	waitAcme(t, s, clock, asSetup)

	check := func(s *Store) {
		t.Helper()
		for _, c := range []struct {
			who    Principal
			docs   []string
			counts string
		}{
			// Jan may change his drafts; E-1 has no amount yet, so the guard
			// of submit does not hold, which the answer says. His submitted
			// expense and his sent request wait for others.
			{waitJan, []string{"E-1 change submit?", "E-2 change submit", "R-1 change send"}, "Expenses/Expense=2 Buying/Request=1"},
			// Ola's request has no total: hers to fill in.
			{waitOla, []string{"R-4 change send?"}, "Buying/Request=1"},
			// The approvers have the submitted expenses, of which they may
			// change the note; Ann has the request that names her, which
			// she may not change and may decide.
			// A leave waits for them where they may read it: the long one
			// is HR's. The one that says no days waits too, with a guard
			// that does not hold yet: a guard never hides a document.
			{waitAnn, []string{"E-3 change approve,send_back", "E-4 change approve,send_back", "R-2 approve,refuse", "L-1 decide", "L-2 decide?"}, "Expenses/Expense=2 Buying/Request=1 /Leave=2"},
			{waitBob, []string{"E-3 change approve,send_back", "E-4 change approve,send_back", "R-3 approve,refuse", "L-1 decide", "L-2 decide?"}, "Expenses/Expense=2 Buying/Request=1 /Leave=2"},
			// A content administrator is asked the rules as anybody, and
			// they name nobody here.
			{root, []string{}, ""},
			{guest, []string{}, ""},
		} {
			w, err := s.Waiting(ctx, WaitingAsk{}, As(c.who))
			if err != nil {
				t.Fatalf("%s: %v", c.who.ID, err)
			}
			if got := waitingOf(w); !reflect.DeepEqual(got, c.docs) {
				t.Errorf("what waits for %s:\n got %q\nwant %q", c.who.ID, got, c.docs)
			}
			if got := counts(w); got != c.counts || w.Count != int64(len(c.docs)) || w.AtLeast || w.More || w.For != c.who.ID {
				t.Errorf("%s: classes %q, count %d, at least %v, more %v, for %q; want %q and %d", c.who.ID, got, w.Count, w.AtLeast, w.More, w.For, c.counts, len(c.docs))
			}
			if got, want := idsOf(w), asTheVM(t, s, c.who, "Expense", "Request", "Leave"); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: the statements find %q, the VM says %q", c.who.ID, got, want)
			}
		}
	}
	check(s)

	// Each document says since when it has been in its state, and its
	// title.
	w, err := s.Waiting(ctx, WaitingAsk{}, As(waitAnn))
	if err != nil {
		t.Fatal(err)
	}
	first := w.Documents[0]
	if first.Class != "Expense" || first.Title != "train" || first.State != "submitted" || first.Since != waitDay.Add(4*time.Hour).Unix() {
		t.Errorf("the first document of Ann: %+v", first)
	}
	// Its version and who made it are the document's own, so that a page
	// moves it on with no question more; its transitions are what
	// Transitions answers her for it.
	for _, d := range w.Documents {
		if doc, err := s.Get(ctx, d.Class, d.ID, As(waitAnn)); err != nil || d.Version != doc.Version || d.CreatedBy != doc.CreatedBy || d.CreatedBy == "" {
			t.Errorf("%s at version %d by %q; the document: %+v, %v", d.ID, d.Version, d.CreatedBy, doc, err)
		}
		listed, err := s.Transitions(ctx, d.Class, d.ID, As(waitAnn))
		if err != nil || !reflect.DeepEqual(d.Transitions, listed) {
			t.Errorf("the transitions of %s: %+v, and Transitions answers %+v, %v", d.ID, d.Transitions, listed, err)
		}
	}
	if last := w.Documents[len(w.Documents)-1]; last.ID != "L-2" || len(last.Transitions) != 1 || last.Transitions[0].Enabled || last.Transitions[0].Code != CodeGuardFalse || last.Transitions[0].To != "decided" {
		t.Errorf("the leave that says no days: %+v", last)
	}

	// A page of it, and what follows.
	w, err = s.Waiting(ctx, WaitingAsk{Limit: 2}, As(waitAnn))
	if err != nil || !reflect.DeepEqual(idsOf(w), []string{"E-3", "E-4"}) || !w.More || w.Count != 5 {
		t.Errorf("the first two of Ann: %v %q more %v count %d", err, idsOf(w), w.More, w.Count)
	}
	w, err = s.Waiting(ctx, WaitingAsk{Limit: 2, Offset: 2}, As(waitAnn))
	if err != nil || !reflect.DeepEqual(idsOf(w), []string{"L-1", "R-2"}) || !w.More || w.Count != 5 {
		t.Errorf("the next two of Ann: %v %q more %v count %d", err, idsOf(w), w.More, w.Count)
	}
	w, err = s.Waiting(ctx, WaitingAsk{Limit: 2, Offset: 4}, As(waitAnn))
	if err != nil || !reflect.DeepEqual(idsOf(w), []string{"L-2"}) || w.More || w.Count != 5 {
		t.Errorf("the rest of Ann: %v %q more %v count %d", err, idsOf(w), w.More, w.Count)
	}
	// A page shorter than what waits in one state: the store counts the
	// rest, which the page does not hold.
	w, err = s.Waiting(ctx, WaitingAsk{Limit: 1}, As(waitAnn))
	if err != nil || !reflect.DeepEqual(idsOf(w), []string{"E-3"}) || !w.More || w.Count != 5 || counts(w) != "Expenses/Expense=2 Buying/Request=1 /Leave=2" {
		t.Errorf("the first one of Ann: %v %q more %v count %d classes %q", err, idsOf(w), w.More, w.Count, counts(w))
	}
	// One class, and one app.
	w, err = s.Waiting(ctx, WaitingAsk{Class: "request"}, As(waitAnn))
	if err != nil || !reflect.DeepEqual(idsOf(w), []string{"R-2"}) || counts(w) != "Buying/Request=1" {
		t.Errorf("Ann's requests: %v %q %q", err, idsOf(w), counts(w))
	}
	w, err = s.Waiting(ctx, WaitingAsk{App: "Expenses"}, As(waitAnn))
	if err != nil || !reflect.DeepEqual(idsOf(w), []string{"E-3", "E-4"}) || w.Count != 2 {
		t.Errorf("Ann's expenses: %v %q", err, idsOf(w))
	}
	// The engine's own app is asked only by its name, or by a class of it.
	for _, ask := range []WaitingAsk{{App: model.SystemApp}, {Class: "Setting"}} {
		w, err = s.Waiting(ctx, ask, As(waitAnn))
		if err != nil || !reflect.DeepEqual(waitingOf(w), []string{"S-1 change"}) {
			t.Errorf("the settings, asked by name %+v: %v %q", ask, err, waitingOf(w))
		}
	}

	// What a call may not ask.
	_, err = s.Waiting(ctx, WaitingAsk{Class: "Memo"}, As(waitAnn))
	refusedWith(t, "a class without states", err, CodeStateless)
	_, err = s.Waiting(ctx, WaitingAsk{Class: "Nothing"}, As(waitAnn))
	refusedWith(t, "a class there is none of", err, CodeUnknownClass)
	_, err = s.Waiting(ctx, WaitingAsk{App: "Nothing"}, As(waitAnn))
	refusedWith(t, "an app there is none of", err, CodeUnknownApp)
	_, err = s.Waiting(ctx, WaitingAsk{Class: "Request", App: "Expenses"}, As(waitAnn))
	refusedWith(t, "a class of another app", err, CodeBadValue)
	_, err = s.Waiting(ctx, WaitingAsk{Limit: MaxDocuments + 1}, As(waitAnn))
	refusedWith(t, "a limit past the most", err, CodeBadValue)
	_, err = s.Waiting(ctx, WaitingAsk{Offset: -1}, As(waitAnn))
	refusedWith(t, "an offset below zero", err, CodeBadValue)

	// A document that moves between the statement that found it and the
	// VM that is asked about it is left out: it does not wait for the
	// person any more. The request names an approver nobody here is.
	clock.add(time.Hour)
	if _, err := s.Create(ctx, "Request", Values{"what": "rug", "total": 5, "owner": "jan", "approver": "zed"}, As(waitJan), WithID("R-9")); err != nil {
		t.Fatal(err)
	}
	if w, _ = s.Waiting(ctx, WaitingAsk{Class: "Request"}, As(waitJan)); !reflect.DeepEqual(waitingOf(w), []string{"R-1 change send", "R-9 change send"}) {
		t.Errorf("Jan's requests: %q", waitingOf(w))
	}
	func() {
		defer func() { waitListed = nil }()
		waitListed = func() {
			waitListed = nil
			if _, err := s.Transition(ctx, "Request", "R-9", "send", nil, As(waitJan)); err != nil {
				t.Error(err)
			}
		}
		w, err := s.Waiting(ctx, WaitingAsk{Class: "Request"}, As(waitJan))
		if err != nil || !reflect.DeepEqual(waitingOf(w), []string{"R-1 change send"}) {
			t.Errorf("Jan, whose request was sent while he asked: %v %q", err, waitingOf(w))
		}
	}()

	// The database opened again answers the same.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	o.Outbox.Manual = true
	again, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { again.Close() })
	check(again)

	// A document that moves leaves one person's list and joins another's.
	clock.add(time.Hour)
	if _, err := again.Transition(ctx, "Expense", "E-2", "submit", nil, As(waitJan)); err != nil {
		t.Fatal(err)
	}
	if w, _ = again.Waiting(ctx, WaitingAsk{}, As(waitJan)); !reflect.DeepEqual(idsOf(w), []string{"E-1", "R-1"}) {
		t.Errorf("Jan after he submitted E-2: %q", idsOf(w))
	}
	if w, _ = again.Waiting(ctx, WaitingAsk{}, As(waitBob)); !reflect.DeepEqual(waitingOf(w), []string{"E-3 change approve,send_back", "E-4 change approve,send_back", "R-3 approve,refuse", "L-1 decide", "L-2 decide?", "E-2 change approve,send_back"}) {
		t.Errorf("Bob after Jan submitted E-2: %q", waitingOf(w))
	}
	// Three expenses are submitted now, and a page of one: the store
	// counts what the page does not hold.
	if w, err = again.Waiting(ctx, WaitingAsk{Class: "Expense", Limit: 1}, As(waitBob)); err != nil || !reflect.DeepEqual(idsOf(w), []string{"E-3"}) || !w.More || w.Count != 3 || w.AtLeast {
		t.Errorf("the first of Bob's three expenses: %v %q more %v count %d", err, idsOf(w), w.More, w.Count)
	}
	if _, err := again.Transition(ctx, "Expense", "E-2", "send_back", nil, As(waitBob)); err != nil {
		t.Fatal(err)
	}

	// The class defined again, with other people in a state: what waits
	// follows the lines the class has now, for the documents an earlier
	// version made too.
	controllers := strings.ReplaceAll(waitExpense, "approvers", "controllers")
	if _, err := again.DefineClass(ctx, []byte(controllers), asSetup); err != nil {
		t.Fatal(err)
	}
	cora := Principal{ID: "cora", Kind: ActorPerson, Groups: []string{"controllers"}}
	for _, c := range []struct {
		who  Principal
		docs []string
	}{
		{waitAnn, []string{"R-2 approve,refuse", "L-1 decide", "L-2 decide?"}},
		{cora, []string{"E-3 change approve,send_back", "E-4 change approve,send_back"}},
		{waitJan, []string{"E-1 change submit?", "R-1 change send", "E-2 change submit"}},
	} {
		w, err := again.Waiting(ctx, WaitingAsk{}, As(c.who))
		if err != nil {
			t.Fatal(err)
		}
		if got := waitingOf(w); !reflect.DeepEqual(got, c.docs) {
			t.Errorf("after the class was defined again, %s:\n got %q\nwant %q", c.who.ID, got, c.docs)
		}
		if got, want := idsOf(w), asTheVM(t, again, c.who, "Expense", "Request", "Leave"); !reflect.DeepEqual(got, want) {
			t.Errorf("after the class was defined again, %s: the statements find %q, the VM says %q", c.who.ID, got, want)
		}
	}
}

// waitDesks says which clerk serves the purchases of which grade.
const waitDesks = `{
 "name": "Desks",
 "columns": {"clerk": "text", "grade": "text"},
 "key": ["clerk"],
 "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"treasury\")"}
}`

// waitPurchase is approved by the clerk whose desk serves its grade: a
// rule that looks into a table, which no statement over the class can
// say, so each purchase in review is asked by the VM. Its guard reads a
// limit that is brought before it is asked (ADR-0078, item 4).
const waitPurchase = `{
 "name": "Purchase", "title": "number",
 "variables": {
   "number": {"type": "text", "required": true},
   "amount": {"type": "decimal", "scale": 2, "required": true},
   "grade":  {"type": "text", "required": true},
   "limit":  {"type": "decimal", "scale": 2,
              "formula": "LOOKUP(Limits, limit, grade = THIS.grade)",
              "mode": "triggered", "on": ["before:approve", "refresh"]}
 },
 "states": {"initial": "draft", "list": ["draft", "review", "approved"], "final": ["approved"]},
 "transitions": [
   {"name": "file",    "from": "draft",  "to": "review"},
   {"name": "approve", "from": "review", "to": "approved", "guard": "NOT ISBLANK(limit) AND amount <= limit"}
 ],
 "access": {
   "read":   "INGROUP(\"everyone\")",
   "create": "INGROUP(\"everyone\")",
   "update": "STATE() = \"draft\" AND CREATEDBY() = USER()",
   "delete": "FALSE",
   "transition": {"file": "CREATEDBY() = USER()", "approve": "LOOKUP(Desks, grade, clerk = USER()) = grade"}
 }
}`

// waitPurchases defines the purchases and their two tables: Mona's
// desk serves grade A, whose limit is 100.00.
func waitPurchases(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	for _, table := range []string{sawLimits, waitDesks} {
		if _, err := s.DefineTable(ctx, []byte(table), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	treasury := As(Principal{ID: "tess", Groups: []string{"treasury"}})
	if _, err := s.ImportRows(ctx, "Limits", []Values{{"grade": "A", "limit": "100.00"}, {"grade": "B", "limit": "100.00"}}, treasury); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportRows(ctx, "Desks", []Values{{"clerk": "mona", "grade": "A"}}, treasury); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(waitPurchase), asSetup); err != nil {
		t.Fatal(err)
	}
}

// A rule no statement can say is asked document by document, and the
// engine stops counting past what it looks at.
func TestWaiting_OneByOne(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: waitDay}
	s, _ := openStore(t, Options{Now: clock.Now})
	waitPurchases(t, s)
	jan := As(waitJan)
	for i, p := range [][2]string{{"50.00", "A"}, {"60.00", "B"}, {"700.00", "A"}} {
		clock.add(time.Hour)
		id := fmt.Sprintf("P-%d", i+1)
		if _, err := s.Create(ctx, "Purchase", Values{"number": id, "amount": p[0], "grade": p[1]}, jan, WithID(id)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Transition(ctx, "Purchase", id, "file", nil, jan); err != nil {
			t.Fatal(err)
		}
	}
	mona := Principal{ID: "mona", Kind: ActorPerson}
	// The purchases of her grade wait for Mona; P-3 is above the limit,
	// which the VM brings as a move would before it asks the guard, and
	// says so.
	w, err := s.Waiting(ctx, WaitingAsk{}, As(mona))
	if err != nil {
		t.Fatal(err)
	}
	if got := waitingOf(w); !reflect.DeepEqual(got, []string{"P-1 approve", "P-3 approve?"}) || w.Count != 2 || w.AtLeast || counts(w) != "/Purchase=2" {
		t.Errorf("what waits for Mona: %q count %d at least %v classes %q", got, w.Count, w.AtLeast, counts(w))
	}
	if got, want := idsOf(w), asTheVM(t, s, mona, "Purchase"); !reflect.DeepEqual(got, want) {
		t.Errorf("Mona: Waiting finds %q, the VM says %q", got, want)
	}
	// Nothing in review waits for Jan, who has no desk: the VM says so of
	// each.
	if w, err = s.Waiting(ctx, WaitingAsk{}, jan); err != nil || len(w.Documents) != 0 || w.Count != 0 || w.AtLeast {
		t.Errorf("what waits for Jan: %v %q", err, waitingOf(w))
	}

	// The engine looks at so many documents of a state and no more.
	defer func(n int) { waitLook = n }(waitLook)
	waitLook = 2
	w, err = s.Waiting(ctx, WaitingAsk{}, As(mona))
	if err != nil {
		t.Fatal(err)
	}
	if got := waitingOf(w); !reflect.DeepEqual(got, []string{"P-1 approve"}) || w.Count != 1 || !w.AtLeast || counts(w) != "/Purchase=1+" {
		t.Errorf("Mona, the engine looking at two documents: %q count %d at least %v classes %q", got, w.Count, w.AtLeast, counts(w))
	}
	// Where nothing is found among those it looked at, the class is
	// named all the same, since there may be more.
	if w, err = s.Waiting(ctx, WaitingAsk{}, jan); err != nil || w.Count != 0 || !w.AtLeast || counts(w) != "/Purchase=0+" {
		t.Errorf("Jan, the engine looking at two documents: %v count %d at least %v classes %q", err, w.Count, w.AtLeast, counts(w))
	}

	// A caller that gives up is not kept waiting.
	if _, err := s.Waiting(&stopping{Context: ctx, after: 1}, WaitingAsk{}, As(mona)); err != context.Canceled {
		t.Errorf("a caller that gave up: %v", err)
	}
}

// waitSignature is read by the approvers and signed by a person among
// them: an agent that has their groups reads it and never signs.
const waitSignature = `{
 "name": "Signature", "title": "what",
 "variables": {"what": {"type": "text"}},
 "states": {"initial": "open", "list": ["open", "signed"], "final": ["signed"]},
 "transitions": [{"name": "sign", "from": "open", "to": "signed"}],
 "access": {
   "read": "INGROUP(\"approvers\") OR INGROUP(\"designers\")",
   "create": "INGROUP(\"designers\")",
   "update": "FALSE",
   "delete": "FALSE",
   "transition": {"sign": "INGROUP(\"approvers\") AND USERKIND() = \"person\""}
 }
}`

// A caller that acts for somebody is answered what waits for that one:
// an agent a person connected asks for the person, a substitute for the
// one they stand in for. The rules are asked as that person, and the
// caller is shown what it may read itself and no more.
func TestWaiting_ForSomebody(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: waitDay}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	oauthPeople(t, s)
	approvers := []string{"approvers"}
	if _, err := s.SetUser(ctx, "ann", UserEdit{Groups: &approvers}, olga); err != nil {
		t.Fatal(err)
	}
	for _, u := range []User{{ID: "jan", Kind: ActorPerson, Groups: []string{"staff"}}, {ID: "ola", Kind: ActorPerson, Groups: []string{"staff"}}, {ID: "bob", Kind: ActorPerson}} {
		if _, err := s.CreateUser(ctx, u, olga); err != nil {
			t.Fatal(err)
		}
	}
	dan := Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}
	waitAcme(t, s, clock, As(dan))
	if _, err := s.DefineClass(ctx, []byte(waitSignature), As(dan)); err != nil {
		t.Fatal(err)
	}
	clock.add(time.Hour)
	if _, err := s.Create(ctx, "Signature", Values{"what": "the contract"}, As(dan), WithID("G-1")); err != nil {
		t.Fatal(err)
	}
	ann := Principal{ID: "ann", Kind: ActorPerson, Groups: approvers}
	hers := []string{"E-3 change approve,send_back", "E-4 change approve,send_back", "R-2 approve,refuse", "L-1 decide", "L-2 decide?", "G-1 sign"}
	w, err := s.Waiting(ctx, WaitingAsk{}, As(ann))
	if err != nil || !reflect.DeepEqual(waitingOf(w), hers) || w.For != "ann" {
		t.Fatalf("what waits for Ann: %v %q for %q", err, waitingOf(w), w.For)
	}

	// Ann's Claude: an agent of its own, acting for Ann with her groups.
	passes := connect(t, s, claude, As(ann), 0)
	agent, err := s.PassCaller(ctx, passes.Pass, AddressAgents)
	if err != nil || agent.ID != "ann~claude.ai" || agent.For != "ann" {
		t.Fatalf("Ann's Claude: %v %+v", err, agent)
	}
	// The agent itself never signs, and decides no request: the classes
	// ask for a person.
	steps, err := s.Transitions(ctx, "Signature", "G-1", As(agent))
	if err != nil || len(steps) != 1 || steps[0].Enabled || steps[0].Code != CodeForbidden {
		t.Fatalf("the agent's own transitions of G-1: %v %+v", err, steps)
	}
	// Asked what waits, it answers for Ann: the same documents with the
	// same transitions, each of which the agent may read itself.
	w, err = s.Waiting(ctx, WaitingAsk{}, As(agent))
	if err != nil {
		t.Fatal(err)
	}
	if got := waitingOf(w); !reflect.DeepEqual(got, hers) || w.For != "ann" || w.Count != 6 || w.AtLeast {
		t.Errorf("what waits for Ann, asked by her agent: %q for %q count %d", got, w.For, w.Count)
	}

	// Bob stands in for Ann. He has no group of hers, so he is shown what
	// he may read himself: the request, whose class lets whoever acts for
	// her read it, and the leaves, which everybody reads; each with what
	// waits for her to do on it.
	sub := gives(t, s, "bob", "ann")
	bobForAnn := Principal{ID: "bob", Kind: ActorPerson, For: "ann"}
	w, err = s.Waiting(ctx, WaitingAsk{}, As(bobForAnn))
	if err != nil {
		t.Fatal(err)
	}
	if got := waitingOf(w); !reflect.DeepEqual(got, []string{"R-2 approve,refuse", "L-1 decide", "L-2 decide?"}) || w.For != "ann" || w.Count != 3 || counts(w) != "Buying/Request=1 /Leave=2" {
		t.Errorf("what waits for Ann, asked by Bob: %q for %q count %d classes %q", got, w.For, w.Count, counts(w))
	}
	// For himself Bob has the request that names him.
	if w, err = s.Waiting(ctx, WaitingAsk{}, As(Principal{ID: "bob", Kind: ActorPerson})); err != nil || !reflect.DeepEqual(waitingOf(w), []string{"R-3 approve,refuse"}) || w.For != "bob" {
		t.Errorf("what waits for Bob: %v %q", err, waitingOf(w))
	}
	// The engine looks at so many documents for somebody else, and says
	// so.
	func() {
		defer func(n int) { waitLook = n }(waitLook)
		waitLook = 1
		w, err := s.Waiting(ctx, WaitingAsk{Class: "Expense"}, As(agent))
		if err != nil || !reflect.DeepEqual(idsOf(w), []string{"E-3"}) || w.Count != 1 || !w.AtLeast {
			t.Errorf("the agent, the engine looking at one document: %v %q count %d at least %v", err, idsOf(w), w.Count, w.AtLeast)
		}
	}()

	// A substitution for some classes: the others are left out, and one
	// of them named is refused, as every call for somebody is.
	if _, err := s.Transition(ctx, model.SubstitutionClass, sub.ID, "withdraw", nil, As(ann)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, model.SubstitutionClass, Values{"by": "bob", "classes": []any{"Expense"}}, As(ann)); err != nil {
		t.Fatal(err)
	}
	if w, err = s.Waiting(ctx, WaitingAsk{}, As(bobForAnn)); err != nil || len(w.Documents) != 0 || w.Count != 0 {
		t.Errorf("Bob, who acts for Ann on expenses alone: %v %q", err, waitingOf(w))
	}
	_, err = s.Waiting(ctx, WaitingAsk{Class: "Request"}, As(bobForAnn))
	refusedWith(t, "a class the substitution does not cover", err, CodeForbidden)
	// Nobody asks for somebody they do not act for.
	_, err = s.Waiting(ctx, WaitingAsk{}, As(Principal{ID: "jan", Kind: ActorPerson, For: "ann"}))
	refusedWith(t, "a caller with no substitution", err, CodeForbidden)
}

// A database that keeps no users knows the groups of nobody but the
// caller: a call for somebody else is refused there, and says what to
// ask in its place.
func TestWaiting_ForSomebodyWhereNoUsersAreKept(t *testing.T) {
	ctx := context.Background()
	s, _ := openStore(t, Options{HostAnswersFor: true})
	if _, err := s.defineOpen(ctx, []byte(customerClass), asSetup); err != nil {
		t.Fatal(err)
	}
	_, err := s.Waiting(ctx, WaitingAsk{}, As(Principal{ID: "bob", For: "ann"}))
	if e := refusedWith(t, "a call for somebody", err, CodeNotSupported); !strings.Contains(e.Hint, "as ann") {
		t.Errorf("the hint: %q", e.Hint)
	}
	// Asked for oneself, with no option at all too.
	if _, err := s.Waiting(ctx, WaitingAsk{}, As(waitAnn)); err != nil {
		t.Error(err)
	}
	if w, err := s.Waiting(ctx, WaitingAsk{}); err != nil || w.For != "" {
		t.Errorf("a call of nobody: %v %+v", err, w)
	}
}

// waitPlanOf writes how Waiting reads a class for a person: each state in
// which something may wait for them, with a plus where the statement
// cannot say all of the condition and the VM is asked.
func waitPlanOf(t *testing.T, s *Store, class string, person Principal) string {
	t.Helper()
	c, e := s.class(class)
	if e != nil {
		t.Fatal(e)
	}
	parts := []string{}
	for _, st := range s.waitPlan(c, person) {
		part := st.name
		if st.cond.loose {
			part += "+"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " ")
}

// What is known before a document is read: a state in which the lines of
// the class let nothing wait for the person is not asked at all, and a
// condition a statement can say is not asked of the VM.
func TestWaiting_WhatAStatementSays(t *testing.T) {
	clock := &still{now: waitDay}
	s, _ := openStore(t, Options{Now: clock.Now})
	waitAcme(t, s, clock, asSetup)
	waitPurchases(t, s)
	mona := Principal{ID: "mona", Kind: ActorPerson}
	for _, c := range []struct {
		class string
		who   Principal
		want  string
	}{
		// The update rule of an expense names the people of each state:
		// an author is asked of the drafts, an approver of what was
		// submitted, and of that state every expense they may read waits.
		{"Expense", waitJan, "draft"},
		{"Expense", waitAnn, "draft submitted"},
		// A request is the owner's while it is a draft and the approver's
		// once it was sent, where the rights close every value.
		{"Request", waitJan, "draft sent"},
		// A purchase in review waits for the clerk whose desk serves its
		// grade, which a table says: the VM is asked, for anybody.
		{"Purchase", mona, "draft review+"},
		{"Purchase", waitJan, "draft review+"},
		// A leave is asked of the approvers alone.
		{"Leave", waitAnn, "asked"},
		{"Leave", waitJan, ""},
		// What cannot be known before a draft is read: who made it.
		{"Expense", Principal{}, "draft"},
	} {
		if got := waitPlanOf(t, s, c.class, c.who); got != c.want {
			t.Errorf("%s for %q: the states asked are %q, want %q", c.class, c.who.ID, got, c.want)
		}
	}
}
