package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// sidedClaim has rules with both sides (ADR-0125): on file, who approves
// by the amount, and a count of the filings that stops at three; on back,
// a condition that errors until ratio is given.
const sidedClaim = `{"name": "Claim",
 "variables": {"amount": {"type": "number"}, "approver": {"type": "text"}, "filed": {"type": "int", "default": "0"},
               "stopped": {"type": "bool", "default": "FALSE"}, "ratio": {"type": "number"}, "side": {"type": "text"}},
 "states": {"initial": "draft", "list": ["draft", "filed"]},
 "transitions": [{"name": "file", "from": "draft", "to": "filed"}, {"name": "back", "from": "filed", "to": "draft"}],
 "rules": [
   {"on": "transition", "name": "file", "if": "amount > 5000",
    "do":        [{"action": "set", "values": {"approver": "\"board\""}}, {"action": "emit", "event": "claim.over"}],
    "otherwise": [{"action": "set", "values": {"approver": "\"manager\""}}]},
   {"on": "transition", "name": "file", "if": "filed < 3",
    "do":        [{"action": "set", "values": {"filed": "filed + 1"}}],
    "otherwise": [{"action": "set", "values": {"stopped": "TRUE"}}]},
   {"on": "transition", "name": "back", "if": "10 / ratio > 1",
    "do":        [{"action": "set", "values": {"side": "\"do\""}}],
    "otherwise": [{"action": "set", "values": {"side": "\"otherwise\""}}]}
 ]}`

// A preview says which side of a rule ran: ran for do, otherwise for the
// other, with that side's actions; and the code of a condition that
// errored, which is FALSE, so that otherwise ran (ADR-0125, items 2, 3, 7).
func TestOtherwise_PreviewSaysTheSide(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.defineOpen(ctx, []byte(sidedClaim), asSetup); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Create(ctx, "Claim", Values{"amount": 300})
	if err != nil {
		t.Fatal(err)
	}
	pv, err := s.Preview(ctx, "Claim", doc.ID, nil, "file")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pv.Rules)
	want := `[{"commit":0,"path":"/rules/0","ran":false,"actions":[{"action":"set","args":{"values":{"approver":"manager"}}}],"otherwise":true},` +
		`{"commit":0,"path":"/rules/1","ran":true,"actions":[{"action":"set","args":{"values":{"filed":"1"}}}]}]`
	if string(raw) != want {
		t.Errorf("rules of file\n got %s\nwant %s", raw, want)
	}
	if doc, err = s.Transition(ctx, "Claim", doc.ID, "file", nil); err != nil {
		t.Fatal(err)
	}
	if doc.Values["approver"] != "manager" || doc.Values["stopped"] != false {
		t.Errorf("after file: %s", dump(doc.Values))
	}
	// The condition of back divides by a ratio the claim does not have.
	pv, err = s.Preview(ctx, "Claim", doc.ID, nil, "back")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(pv.Rules)
	want = `[{"commit":0,"path":"/rules/2","ran":false,"code":"div_by_zero","actions":[{"action":"set","args":{"values":{"side":"otherwise"}}}],"otherwise":true}]`
	if string(raw) != want {
		t.Errorf("rules of back\n got %s\nwant %s", raw, want)
	}
	if len(pv.Errors) != 0 {
		t.Errorf("a condition that errors is no error of the preview: %s", dump(pv.Errors))
	}
	before, _ := s.Events(ctx, "Claim", doc.ID)
	if doc, err = s.Transition(ctx, "Claim", doc.ID, "back", nil); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Events(ctx, "Claim", doc.ID)
	if doc.Values["side"] != "otherwise" || len(after) != len(before)+1 {
		t.Errorf("after back: %s, %d events more", dump(doc.Values), len(after)-len(before))
	}
}

// The condition is asked once: what do changes does not make otherwise
// run in the same commit, and two rules with opposite conditions, which
// is what a class could say before, do (ADR-0125, item 2 and Context).
func TestOtherwise_OneSideRuns(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	twoRules := strings.Replace(strings.Replace(sidedClaim, `"name": "Claim"`, `"name": "Twice"`, 1),
		`"if": "filed < 3",
    "do":        [{"action": "set", "values": {"filed": "filed + 1"}}],
    "otherwise": [{"action": "set", "values": {"stopped": "TRUE"}}]},`,
		`"if": "filed < 3", "do": [{"action": "set", "values": {"filed": "filed + 1"}}]},
   {"on": "transition", "name": "file", "if": "NOT(filed < 3)", "do": [{"action": "set", "values": {"stopped": "TRUE"}}]},`, 1)
	if twoRules == sidedClaim || !strings.Contains(twoRules, "NOT(filed < 3)") {
		t.Fatal("the class with two rules was not made")
	}
	for _, def := range []string{sidedClaim, twoRules} {
		if _, err := s.defineOpen(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		class string
		// stopped after the third filing and after the fourth
		third, fourth bool
	}{{"Claim", false, true}, {"Twice", true, true}} {
		doc, err := s.Create(ctx, tc.class, Values{"amount": 300, "ratio": 2})
		if err != nil {
			t.Fatal(err)
		}
		for filing := 1; filing <= 4; filing++ {
			if doc, err = s.Transition(ctx, tc.class, doc.ID, "file", nil); err != nil {
				t.Fatal(err)
			}
			wantFiled, wantStopped := itoa(min(filing, 3)), filing == 4 && tc.fourth || filing == 3 && tc.third
			if doc.Values["filed"] != wantFiled || doc.Values["stopped"] != wantStopped {
				t.Errorf("%s, filing %d: filed %v, stopped %v; want %s, %v", tc.class, filing, doc.Values["filed"], doc.Values["stopped"], wantFiled, wantStopped)
			}
			if doc, err = s.Transition(ctx, tc.class, doc.ID, "back", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A class that gains an otherwise is a new version of it, which a
// document takes at its next change; and the sides are the same after the
// database is closed and opened again.
func TestOtherwise_AChangedClassAndAReopening(t *testing.T) {
	s, path := openStore(t, Options{})
	ctx := context.Background()
	before := strings.Replace(sidedClaim, `,
    "otherwise": [{"action": "set", "values": {"approver": "\"manager\""}}]`, "", 1)
	if before == sidedClaim {
		t.Fatal("the class without the first otherwise was not made")
	}
	if _, err := s.defineOpen(ctx, []byte(before), asSetup); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Create(ctx, "Claim", Values{"amount": 300, "ratio": 2})
	if err != nil {
		t.Fatal(err)
	}
	if doc, err = s.Transition(ctx, "Claim", doc.ID, "file", nil); err != nil {
		t.Fatal(err)
	}
	if doc.Values["approver"] != nil {
		t.Errorf("without otherwise nothing is written: approver %v", doc.Values["approver"])
	}
	cls, err := s.defineOpen(ctx, []byte(sidedClaim), asSetup)
	if err != nil {
		t.Fatal(err)
	}
	if cls.Version != 2 {
		t.Fatalf("the class with otherwise is version %d, want 2", cls.Version)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if doc, err = again.Transition(ctx, "Claim", doc.ID, "back", nil); err != nil {
		t.Fatal(err)
	}
	if doc, err = again.Transition(ctx, "Claim", doc.ID, "file", nil); err != nil {
		t.Fatal(err)
	}
	if doc.Values["approver"] != "manager" || doc.Values["filed"] != "2" || doc.Values["side"] != "do" {
		t.Errorf("after the reopening, on the new version: %s", dump(doc.Values))
	}
	pv, err := again.Preview(ctx, "Claim", doc.ID, nil, "back")
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Rules) != 1 || !pv.Rules[0].Ran || pv.Rules[0].Otherwise {
		t.Errorf("a condition that holds after the reopening: %s", dump(pv.Rules))
	}
}

// A rule with an otherwise allocates nothing in a commit, on either side.
func TestOtherwise_AllocatesNothing(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.defineOpen(ctx, []byte(sidedClaim), asSetup); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Create(ctx, "Claim", Values{"amount": 300, "ratio": 2})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.class("Claim")
	row, err := c.scanRow(c.w.selectCurrent.QueryRowContext(ctx, doc.ID), false)
	if err != nil {
		t.Fatal(err)
	}
	run := benchRules(c, row)
	filed, stopped := c.byName["FILED"].leaf, c.byName["STOPPED"].leaf
	none, off := row.vals[filed], row.vals[stopped]
	for name, fire := range map[string]func() *Error{
		"the first rule's otherwise and the second rule's do": func() *Error {
			row.vals[filed], row.vals[stopped] = none, off
			return s.fireCommit(run, row, commitTransition, "draft", "file", nil)
		},
		"both rules' otherwise": func() *Error {
			return s.fireCommit(run, row, commitTransition, "draft", "file", nil)
		},
	} {
		if name == "both rules' otherwise" {
			// filed until the count stands at three
			for i := 0; i < 4; i++ {
				if err := s.fireCommit(run, row, commitTransition, "draft", "file", nil); err != nil {
					t.Fatal(err)
				}
			}
		}
		var failed *Error
		allocs := testing.AllocsPerRun(200, func() {
			if err := fire(); err != nil {
				failed = err
			}
		})
		if failed != nil {
			t.Fatalf("%s: %v", name, failed)
		}
		if allocs != 0 {
			t.Errorf("%s: %v allocations per run, want none", name, allocs)
		}
	}
}
